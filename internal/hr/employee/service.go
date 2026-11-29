package employee

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/hr/org"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

// Event types emitted by the employee domain.
const (
	EventOnboardingSubmitted  = "com.aihr.employee.onboarding_case.submitted.v1"
	EventProbationSubmitted   = "com.aihr.employee.probation_review.submitted.v1"
	EventOffboardingSubmitted = "com.aihr.employee.offboarding_case.submitted.v1"
	EventEmploymentStarted    = "com.aihr.employee.employment.started.v1"
	EventEmploymentEnded      = "com.aihr.employee.employment.ended.v1"
)

// Workflow subject types bound to employee lifecycle cases.
const (
	SubjectOnboarding  = "onboarding_case"
	SubjectProbation   = "probation_review"
	SubjectOffboarding = "offboarding_case"
)

// OrgDirectory is the organization domain surface used by employee.
type OrgDirectory interface {
	Department(ctx context.Context, tenantID, id uint64) (org.Department, error)
	Position(ctx context.Context, tenantID, id uint64) (org.Position, error)
	JobLevel(ctx context.Context, tenantID, id uint64) (org.JobLevel, error)
	LegalEntity(ctx context.Context, tenantID, id uint64) (org.LegalEntity, error)
	ListLegalEntities(ctx context.Context) ([]org.LegalEntityView, error)
	ListLegalEntitiesForTenant(ctx context.Context, tenantID uint64) ([]org.LegalEntityView, error)
	DescendantDepartmentIDsForTenant(ctx context.Context, tenantID, rootID uint64) ([]uint64, error)
}

// Identity is the IAM surface used by employee.
type Identity interface {
	SelfEmployeeID(ctx context.Context) (uint64, bool)
	MemberByEmployee(ctx context.Context, employeeID uint64) (iam.TenantMembership, error)
	MembersWithPermission(ctx context.Context, permissionCode string) ([]iam.TenantMembership, error)
	MemberByEmployeeInTenant(ctx context.Context, tenantID, employeeID uint64) (iam.TenantMembership, error)
	MembersWithPermissionInTenant(ctx context.Context, tenantID uint64, permissionCode string) ([]iam.TenantMembership, error)
	DataScope(ctx context.Context, resource string) (permission.DataScope, error)
	PermissionCodes(ctx context.Context) ([]string, error)
}

// WorkflowGateway is the workflow surface used by employee lifecycle cases.
type WorkflowGateway interface {
	InstanceRef(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (workflow.Instance, bool)
	RetryStart(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (workflow.Instance, error)
}

// Options configures the employee service.
// OnboardingNotifier 在入职办理完成后发送欢迎短信。
// 由通知/短信通道实现;未注入时跳过发送,不影响入职流程。
type OnboardingNotifier interface {
	SendOnboardingNotice(ctx context.Context, phone, name, company string) error
}

// HireMembershipDirectory verifies the recorded offer membership in its tenant.
type HireMembershipDirectory interface {
	MembershipExists(ctx context.Context, tenantID, membershipID uint64) (bool, error)
}

type Options struct {
	Store           *Store
	Cipher          *secrets.Cipher
	Outbox          *outbox.Writer
	Audit           *audit.Store
	Org             OrgDirectory
	Identity        Identity
	Workflow        WorkflowGateway
	Onboarding      OnboardingNotifier
	HireIdempotency *idempotency.Store
	HireMemberships HireMembershipDirectory
	Log             *slog.Logger
}

// Service implements employee and lifecycle use cases.
type Service struct {
	store           *Store
	cipher          *secrets.Cipher
	outbox          *outbox.Writer
	audit           *audit.Store
	org             OrgDirectory
	identity        Identity
	workflow        WorkflowGateway
	onboarding      OnboardingNotifier
	hireIdempotency *idempotency.Store
	hireMemberships HireMembershipDirectory
	// attendanceSubjects maps attendance approval subjects to their employment so
	// the workflow assignee resolver can find approvers for those approvals.
	attendanceSubjects AttendanceSubjectDirectory
	log                *slog.Logger
	now                func() time.Time
}

// AttendanceSubjectDirectory resolves the employment of an attendance approval
// subject. The attendance domain implements it.
type AttendanceSubjectDirectory interface {
	EmploymentForWorkflowSubject(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (uint64, bool, error)
}

// SetAttendanceSubjects wires the attendance subject directory after both
// domains are constructed.
func (s *Service) SetAttendanceSubjects(directory AttendanceSubjectDirectory) {
	s.attendanceSubjects = directory
}

// NewService builds the employee service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("employee store is required")
	case options.Cipher == nil:
		return nil, errors.New("employee cipher is required")
	case options.Org == nil:
		return nil, errors.New("employee service requires the organization directory")
	case options.Identity == nil:
		return nil, errors.New("employee service requires the IAM identity surface")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:           options.Store,
		cipher:          options.Cipher,
		outbox:          options.Outbox,
		audit:           options.Audit,
		org:             options.Org,
		identity:        options.Identity,
		workflow:        options.Workflow,
		onboarding:      options.Onboarding,
		hireIdempotency: options.HireIdempotency,
		hireMemberships: options.HireMemberships,
		log:             logger,
		now:             time.Now,
	}, nil
}

// Store exposes the employee store.
func (s *Service) Store() *Store { return s.store }

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

func parseDate(value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

func datePtr(value *string) (*time.Time, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	parsed, err := parseDate(*value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func formatDate(value time.Time) string {
	return value.Format("2006-01-02")
}

func outboxEvent(aggregateType string, aggregateID, aggregateVersion uint64, eventType string, payload map[string]any) outbox.NewEvent {
	return outbox.NewEvent{
		AggregateType:    aggregateType,
		AggregateID:      aggregateID,
		AggregateVersion: aggregateVersion,
		Type:             eventType,
		Data:             payload,
	}
}

var _ = types.JSON{}

// SetOnboardingNotifier injects the SMS channel used for onboarding notices.
// 该通道在员工域之后构造(依赖 iam),因此提供后置注入点。
func (s *Service) SetOnboardingNotifier(notifier OnboardingNotifier) {
	s.onboarding = notifier
}

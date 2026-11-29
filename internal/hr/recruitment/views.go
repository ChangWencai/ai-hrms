package recruitment

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

// HireSink is the employee service also used to check employment document references.
type HireSink interface {
	CreateOnboardingFromHire(ctx context.Context, input employee.HireOnboardingInput) (employee.HireOnboardingResult, error)
}

// HireProvisioner owns the employee-side transaction. It must persist the
// SourceRef with the draft records and return the original result on replay.
// The source reference is a candidate ID scoped to the explicit tenant.
type HireProvisioner interface {
	ProvisionOnboardingFromHire(ctx context.Context, tenantID, recordedByMembershipID uint64, input employee.HireOnboardingInput) (employee.HireOnboardingResult, error)
}

// Identity validates membership references used by requisitions.
type Identity interface {
	MembershipExists(ctx context.Context, tenantID, membershipID uint64) (bool, error)
}

// OrgDirectory validates department and position references.
type OrgDirectory interface {
	DepartmentExists(ctx context.Context, tenantID, departmentID uint64) (bool, error)
	DepartmentName(ctx context.Context, tenantID, departmentID uint64) (string, bool)
	PositionExists(ctx context.Context, tenantID, positionID uint64) (bool, error)
}

// Options configures the recruitment service.
type Options struct {
	Store       *Store
	Cipher      *secrets.Cipher
	Audit       *audit.Store
	Identity    Identity
	Org         OrgDirectory
	Hire        HireSink
	Workflow    *workflow.Service
	Idempotency *idempotency.Store
	Files       FileObjectDirectory
	Log         *slog.Logger
}

// Service implements recruitment use cases.
type Service struct {
	store       *Store
	cipher      *secrets.Cipher
	audit       *audit.Store
	identity    Identity
	org         OrgDirectory
	hire        HireSink
	provisioner HireProvisioner
	workflow    *workflow.Service
	outbox      *outbox.Writer
	idempotency *idempotency.Store
	files       FileObjectDirectory
	log         *slog.Logger
	now         func() time.Time
}

// NewService builds the recruitment service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("recruitment store is required")
	case options.Cipher == nil:
		return nil, errors.New("recruitment cipher is required")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	writer, err := outbox.NewWriter(options.Store.NewID)
	if err != nil {
		return nil, err
	}
	provisioner, _ := options.Hire.(HireProvisioner)
	return &Service{store: options.Store, cipher: options.Cipher, audit: options.Audit, identity: options.Identity, org: options.Org, hire: options.Hire, provisioner: provisioner, workflow: options.Workflow, outbox: writer, idempotency: options.Idempotency, files: options.Files, log: logger, now: time.Now}, nil
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

func (s *Service) newID() (uint64, error) {
	id, err := s.store.NewID()
	if err != nil {
		return 0, apperr.Internal
	}
	return id, nil
}

// ---------------------------------------------------------------- views

// RequisitionView is the API projection of a requisition.
type RequisitionView struct {
	RequisitionID  string    `json:"requisitionId"`
	RequisitionNo  string    `json:"requisitionNo"`
	DepartmentID   string    `json:"departmentId"`
	DepartmentName string    `json:"departmentName"`
	PositionID     *string   `json:"positionId,omitempty"`
	Headcount      uint16    `json:"headcount"`
	TargetStartOn  *string   `json:"targetStartOn,omitempty"`
	SalaryRange    *string   `json:"salaryRange,omitempty"`
	Currency       string    `json:"currency"`
	Requirements   string    `json:"requirements,omitempty"`
	Status         string    `json:"status"`
	OpeningID      *string   `json:"openingId,omitempty"`
	AllowedActions []string  `json:"allowedActions"`
	CreatedAt      time.Time `json:"createdAt"`
}

// CandidateView is the API projection of a candidate.
type CandidateView struct {
	CandidateID    string    `json:"candidateId"`
	CandidateNo    string    `json:"candidateNo"`
	FullName       string    `json:"fullName"`
	Phone          *string   `json:"phone,omitempty"`
	Email          *string   `json:"email,omitempty"`
	CurrentCompany *string   `json:"currentCompany,omitempty"`
	CurrentTitle   *string   `json:"currentTitle,omitempty"`
	SourceCode     *string   `json:"sourceCode,omitempty"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
}

// ApplicationView is the API projection of an application.
type ApplicationView struct {
	ApplicationID  string    `json:"applicationId"`
	ApplicationNo  string    `json:"applicationNo"`
	CandidateID    string    `json:"candidateId"`
	CandidateName  string    `json:"candidateName"`
	RequisitionID  string    `json:"requisitionId"`
	OpeningID      string    `json:"openingId"`
	Stage          string    `json:"stage"`
	Status         string    `json:"status"`
	AppliedAt      time.Time `json:"appliedAt"`
	RejectReason   *string   `json:"rejectReason,omitempty"`
	AllowedActions []string  `json:"allowedActions"`
	CreatedAt      time.Time `json:"createdAt"`
}

// InterviewView is the API projection of an interview.
type InterviewView struct {
	InterviewID    string         `json:"interviewId"`
	ApplicationID  string         `json:"applicationId"`
	Round          uint16         `json:"round"`
	Type           string         `json:"type"`
	ScheduledStart time.Time      `json:"scheduledStart"`
	ScheduledEnd   time.Time      `json:"scheduledEnd"`
	Timezone       string         `json:"timezone"`
	Status         string         `json:"status"`
	Feedback       []FeedbackView `json:"feedback"`
	CreatedAt      time.Time      `json:"createdAt"`
}

// FeedbackView is the API projection of interview feedback.
type FeedbackView struct {
	InterviewerMembershipID string     `json:"interviewerMembershipId"`
	Recommendation          *string    `json:"recommendation,omitempty"`
	Feedback                string     `json:"feedback,omitempty"`
	SubmittedAt             *time.Time `json:"submittedAt,omitempty"`
}

// OfferView is the API projection of an offer.
type OfferView struct {
	OfferID            string     `json:"offerId"`
	OfferNo            string     `json:"offerNo"`
	WorkflowInstanceID string     `json:"workflowInstanceId,omitempty"`
	ApplicationID      string     `json:"applicationId"`
	Status             string     `json:"status"`
	Compensation       *string    `json:"compensation,omitempty"`
	Currency           string     `json:"currency"`
	IssuedAt           *time.Time `json:"issuedAt,omitempty"`
	ExpiresAt          *time.Time `json:"expiresAt,omitempty"`
	RespondedAt        *time.Time `json:"respondedAt,omitempty"`
	AllowedActions     []string   `json:"allowedActions"`
	CreatedAt          time.Time  `json:"createdAt"`
}

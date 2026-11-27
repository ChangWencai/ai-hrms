package attendance

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

// Event types emitted by the attendance domain.
const (
	EventLeaveSubmitted        = "com.aihr.attendance.leave_application.submitted.v1"
	EventOvertimeSubmitted     = "com.aihr.attendance.overtime_application.submitted.v1"
	EventBusinessTripSubmitted = "com.aihr.attendance.business_trip_application.submitted.v1"
	EventAdjustmentSubmitted   = "com.aihr.attendance.attendance_adjustment.submitted.v1"
	EventLeaveWithdrawn        = "com.aihr.attendance.leave_application.withdrawn.v1"
)

// SubjectLeaveApplication is the workflow subject type for leave approvals.
const SubjectLeaveApplication = "leave_application"

// Identity is the IAM surface used by attendance.
type Identity interface {
	SelfEmployeeID(ctx context.Context) (uint64, bool)
}

// EmploymentDirectory is the employee domain surface used by attendance.
type EmploymentDirectory interface {
	EmploymentSnapshot(ctx context.Context, employmentID uint64) (employee.EmploymentSnapshot, error)
	EmploymentSnapshotsByEmployees(ctx context.Context, employeeIDs []uint64) ([]employee.EmploymentSnapshot, error)
	ScopedEmployeeIDs(ctx context.Context) (map[uint64]struct{}, error)
}

// WorkflowGateway is the workflow surface used by leave applications.
type WorkflowGateway interface {
	InstanceRef(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (workflow.Instance, bool)
	RetryStart(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (workflow.Instance, error)
	Cancel(ctx context.Context, tenantID uint64, subjectType string, subjectID, actorMembershipID uint64) error
}

// Options configures the attendance service.
type Options struct {
	Store       *Store
	Cipher      *secrets.Cipher
	Outbox      *outbox.Writer
	Audit       *audit.Store
	Idempotency *idempotency.Store
	Employment  EmploymentDirectory
	Identity    Identity
	Workflow    WorkflowGateway
	Log         *slog.Logger
}

// Service implements attendance and leave use cases.
type Service struct {
	store       *Store
	cipher      *secrets.Cipher
	outbox      *outbox.Writer
	audit       *audit.Store
	idempotency *idempotency.Store
	employment  EmploymentDirectory
	identity    Identity
	workflow    WorkflowGateway
	log         *slog.Logger
	now         func() time.Time
}

// NewService builds the attendance service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("attendance store is required")
	case options.Cipher == nil:
		return nil, errors.New("attendance cipher is required")
	case options.Employment == nil:
		return nil, errors.New("attendance service requires the employment directory")
	case options.Identity == nil:
		return nil, errors.New("attendance service requires the IAM identity surface")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       options.Store,
		cipher:      options.Cipher,
		outbox:      options.Outbox,
		audit:       options.Audit,
		idempotency: options.Idempotency,
		employment:  options.Employment,
		identity:    options.Identity,
		workflow:    options.Workflow,
		log:         logger,
		now:         time.Now,
	}, nil
}

// Store exposes the attendance store.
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

// ---------------------------------------------------------------- provisioning

type builtinLeaveType struct {
	Code string
	Name string
	Paid bool
}

var builtinLeaveTypes = []builtinLeaveType{
	{Code: "annual", Name: "年假", Paid: true},
	{Code: "personal", Name: "事假", Paid: false},
	{Code: "sick", Name: "病假", Paid: true},
	{Code: "marriage", Name: "婚假", Paid: true},
	{Code: "maternity", Name: "产假", Paid: true},
	{Code: "bereavement", Name: "丧假", Paid: true},
	// 调休:加班选择调休补偿时,审批通过后按加班分钟数记入该假期账户。
	{Code: "comp_time", Name: "调休", Paid: true},
}

// ProvisionTenant creates the default leave types and the default attendance
// policy for a new tenant. Balances are granted by HR afterwards so no balance
// is fabricated at registration time.
func (s *Service) ProvisionTenant(ctx context.Context, tx *gorm.DB, bootstrap iam.TenantBootstrap) error {
	for _, item := range builtinLeaveTypes {
		typeID, err := s.store.NewID()
		if err != nil {
			return err
		}
		record := LeaveType{
			TenantID: bootstrap.TenantID,
			ID:       typeID,
			Code:     item.Code,
			Name:     item.Name,
			UnitCode: "minute",
			Paid:     item.Paid,
			Status:   "active",
		}
		if err := s.store.CreateLeaveType(tx, record); err != nil {
			return err
		}
	}

	policyID, err := s.store.NewID()
	if err != nil {
		return err
	}
	policy := AttendancePolicy{
		TenantID: bootstrap.TenantID,
		ID:       policyID,
		Code:     "default",
		Name:     "默认考勤规则",
		Status:   "active",
	}
	if err := s.store.CreatePolicy(tx, policy); err != nil {
		return err
	}
	rules := defaultPolicyRules(bootstrap.Timezone)
	payload, err := json.Marshal(rules)
	if err != nil {
		return errors.New("could not encode the default attendance policy")
	}
	versionID, err := s.store.NewID()
	if err != nil {
		return err
	}
	now := s.now().UTC()
	version := AttendancePolicyVersion{
		TenantID:              bootstrap.TenantID,
		ID:                    versionID,
		PolicyID:              policyID,
		VersionNo:             1,
		RulesJSON:             payload,
		EffectiveFrom:         time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		PublishedAt:           &now,
		CreatedByMembershipID: bootstrap.OwnerMembershipID,
	}
	return s.store.CreatePolicyVersion(tx, version)
}

// ---------------------------------------------------------------- leave types

// LeaveTypeView is the API projection of a leave type.
type LeaveTypeView struct {
	LeaveTypeID string    `json:"leaveTypeId"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	UnitCode    string    `json:"unitCode"`
	Paid        bool      `json:"paid"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func leaveTypeView(record LeaveType) LeaveTypeView {
	return LeaveTypeView{
		LeaveTypeID: ids.Encode(ids.LeaveType, record.ID),
		Code:        record.Code,
		Name:        record.Name,
		UnitCode:    record.UnitCode,
		Paid:        record.Paid,
		Status:      record.Status,
		CreatedAt:   record.CreatedAt,
		UpdatedAt:   record.UpdatedAt,
	}
}

var leaveTypeCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// CreateLeaveTypeInput is the HR leave type creation payload.
type CreateLeaveTypeInput struct {
	Code     string
	Name     string
	UnitCode string
	Paid     *bool
}

// ListLeaveTypes returns the tenant leave types.
func (s *Service) ListLeaveTypes(ctx context.Context, includeInactive bool) ([]LeaveTypeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.LeaveTypes(ctx, actor.TenantID, includeInactive)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]LeaveTypeView, 0, len(records))
	for _, record := range records {
		result = append(result, leaveTypeView(record))
	}
	return result, nil
}

// CreateLeaveType creates a leave type.
func (s *Service) CreateLeaveType(ctx context.Context, input CreateLeaveTypeInput) (LeaveTypeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveTypeView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if !leaveTypeCodePattern.MatchString(code) {
		return LeaveTypeView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "假种代码需为 2-32 位小写字母、数字、下划线或连字符。"})
	}
	if name == "" || len(name) > 128 {
		return LeaveTypeView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "假种名称不能为空且不超过 128 个字符。"})
	}
	unit := strings.TrimSpace(input.UnitCode)
	if unit == "" {
		unit = "minute"
	}
	if unit != "minute" && unit != "day" {
		return LeaveTypeView{}, apperr.Validation(apperr.FieldError{Field: "unitCode", Code: "INVALID_UNIT", Message: "计量单位仅支持 minute 或 day。"})
	}
	if _, err := s.store.LeaveTypeByCode(ctx, actor.TenantID, code); err == nil {
		return LeaveTypeView{}, apperr.New(409, "LEAVE_TYPE_CODE_EXISTS", "Leave type exists", "假种代码已存在。")
	}
	paid := true
	if input.Paid != nil {
		paid = *input.Paid
	}
	id, err := s.store.NewID()
	if err != nil {
		return LeaveTypeView{}, apperr.Internal
	}
	record := LeaveType{
		TenantID: actor.TenantID,
		ID:       id,
		Code:     code,
		Name:     name,
		UnitCode: unit,
		Paid:     paid,
		Status:   "active",
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateLeaveType(tx, record); createErr != nil {
			s.log.Warn("debug leave type create failed", "error", createErr.Error())
			return createErr
		}
		return s.recordAudit(ctx, tx, "attendance.leave_type.create", "leave_type", id)
	})
	if err != nil {
		return LeaveTypeView{}, apperr.From(err)
	}
	created, err := s.store.LeaveTypeByID(ctx, actor.TenantID, id)
	if err != nil {
		return LeaveTypeView{}, apperr.From(err)
	}
	return leaveTypeView(created), nil
}

// UpdateLeaveTypeInput is the HR leave type update payload.
type UpdateLeaveTypeInput struct {
	Name   *string
	Status *string
	Paid   *bool
}

// UpdateLeaveType updates a leave type.
func (s *Service) UpdateLeaveType(ctx context.Context, leaveTypeID uint64, input UpdateLeaveTypeInput) (LeaveTypeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveTypeView{}, err
	}
	record, err := s.store.LeaveTypeByID(ctx, actor.TenantID, leaveTypeID)
	if err != nil {
		return LeaveTypeView{}, apperr.From(err)
	}
	updates := map[string]any{}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || len(name) > 128 {
			return LeaveTypeView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "假种名称不能为空且不超过 128 个字符。"})
		}
		updates["name"] = name
	}
	if input.Status != nil {
		status := strings.TrimSpace(*input.Status)
		if status != "active" && status != "inactive" {
			return LeaveTypeView{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_STATUS", Message: "状态仅支持 active 或 inactive。"})
		}
		updates["status"] = status
	}
	if input.Paid != nil {
		updates["paid"] = *input.Paid
	}
	if len(updates) == 0 {
		return leaveTypeView(record), nil
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateLeaveType(tx, actor.TenantID, leaveTypeID, updates); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "attendance.leave_type.update", "leave_type", leaveTypeID)
	})
	if err != nil {
		return LeaveTypeView{}, apperr.From(err)
	}
	updated, err := s.store.LeaveTypeByID(ctx, actor.TenantID, leaveTypeID)
	if err != nil {
		return LeaveTypeView{}, apperr.From(err)
	}
	return leaveTypeView(updated), nil
}

// ---------------------------------------------------------------- policies

// PolicyVersionView is the API projection of one policy version.
type PolicyVersionView struct {
	VersionID     string      `json:"versionId"`
	VersionNo     uint32      `json:"versionNo"`
	Rules         PolicyRules `json:"rules"`
	EffectiveFrom string      `json:"effectiveFrom"`
	EffectiveTo   *string     `json:"effectiveTo,omitempty"`
	PublishedAt   *time.Time  `json:"publishedAt,omitempty"`
}

// PolicyView is the API projection of an attendance policy.
type PolicyView struct {
	PolicyID       string              `json:"policyId"`
	Code           string              `json:"code"`
	Name           string              `json:"name"`
	Status         string              `json:"status"`
	CurrentVersion *PolicyVersionView  `json:"currentVersion,omitempty"`
	Versions       []PolicyVersionView `json:"versions"`
}

func decodeRules(record AttendancePolicyVersion) (PolicyRules, error) {
	var rules PolicyRules
	if err := json.Unmarshal(record.RulesJSON, &rules); err != nil {
		return PolicyRules{}, errors.New("attendance policy rules are malformed")
	}
	return rules, nil
}

func policyVersionView(record AttendancePolicyVersion, rules PolicyRules) PolicyVersionView {
	view := PolicyVersionView{
		VersionID:     ids.Encode(ids.Reference, record.ID),
		VersionNo:     record.VersionNo,
		Rules:         rules,
		EffectiveFrom: record.EffectiveFrom.Format("2006-01-02"),
		PublishedAt:   record.PublishedAt,
	}
	if record.EffectiveTo != nil {
		formatted := record.EffectiveTo.Format("2006-01-02")
		view.EffectiveTo = &formatted
	}
	return view
}

// ListPolicies returns the tenant attendance policies with their versions.
func (s *Service) ListPolicies(ctx context.Context) ([]PolicyView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	policies, err := s.store.Policies(ctx, actor.TenantID)
	if err != nil {
		return nil, apperr.From(err)
	}
	today := s.now().UTC()
	result := make([]PolicyView, 0, len(policies))
	for _, policy := range policies {
		view := PolicyView{
			PolicyID: ids.Encode(ids.Reference, policy.ID),
			Code:     policy.Code,
			Name:     policy.Name,
			Status:   policy.Status,
			Versions: []PolicyVersionView{},
		}
		versions, versionErr := s.store.PolicyVersions(ctx, actor.TenantID, policy.ID)
		if versionErr != nil {
			return nil, apperr.From(versionErr)
		}
		for _, version := range versions {
			rules, decodeErr := decodeRules(version)
			if decodeErr != nil {
				return nil, apperr.Internal
			}
			view.Versions = append(view.Versions, policyVersionView(version, rules))
			if view.CurrentVersion == nil &&
				version.PublishedAt != nil &&
				!version.EffectiveFrom.After(today) &&
				(version.EffectiveTo == nil || !version.EffectiveTo.Before(today)) {
				current := policyVersionView(version, rules)
				view.CurrentVersion = &current
			}
		}
		result = append(result, view)
	}
	return result, nil
}

// PublishPolicyVersionInput publishes a new immutable policy version.
type PublishPolicyVersionInput struct {
	Rules         PolicyRules
	EffectiveFrom string
}

// PublishPolicyVersion publishes a new version of one policy.
func (s *Service) PublishPolicyVersion(ctx context.Context, policyID uint64, input PublishPolicyVersionInput) (PolicyView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PolicyView{}, err
	}
	policy, err := s.store.PolicyByID(ctx, actor.TenantID, policyID)
	if err != nil {
		return PolicyView{}, apperr.From(err)
	}
	rules := input.Rules
	if validateErr := rules.Validate(); validateErr != nil {
		return PolicyView{}, apperr.Validation(apperr.FieldError{Field: "rules", Code: "INVALID_RULES", Message: "考勤规则不合法：" + validateErr.Error()})
	}
	effectiveFrom, err := parseDate(strings.TrimSpace(input.EffectiveFrom))
	if err != nil {
		return PolicyView{}, apperr.Validation(apperr.FieldError{Field: "effectiveFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	existing, err := s.store.PolicyVersions(ctx, actor.TenantID, policyID)
	if err != nil {
		return PolicyView{}, apperr.From(err)
	}
	var nextVersion uint32 = 1
	for _, version := range existing {
		if version.VersionNo >= nextVersion {
			nextVersion = version.VersionNo + 1
		}
	}
	payload, err := json.Marshal(rules)
	if err != nil {
		return PolicyView{}, apperr.Internal
	}
	versionID, err := s.store.NewID()
	if err != nil {
		return PolicyView{}, apperr.Internal
	}
	now := s.now().UTC()
	record := AttendancePolicyVersion{
		TenantID:              actor.TenantID,
		ID:                    versionID,
		PolicyID:              policy.ID,
		VersionNo:             nextVersion,
		RulesJSON:             payload,
		EffectiveFrom:         effectiveFrom,
		PublishedAt:           &now,
		CreatedByMembershipID: actor.MembershipID,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreatePolicyVersion(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "attendance.policy.version.publish", "attendance_policy", policy.ID)
	})
	if err != nil {
		return PolicyView{}, apperr.From(err)
	}
	policies, err := s.ListPolicies(ctx)
	if err != nil {
		return PolicyView{}, err
	}
	for _, item := range policies {
		if item.Code == policy.Code {
			return item, nil
		}
	}
	return PolicyView{}, apperr.Internal
}

// ---------------------------------------------------------------- helpers

// effectivePolicy finds the attendance policy version effective on a date. When
// tx is set the reads join the caller's transaction.
func (s *Service) effectivePolicy(ctx context.Context, tx *gorm.DB, tenantID uint64, on time.Time) (AttendancePolicyVersion, PolicyRules, error) {
	var (
		policies []AttendancePolicy
		err      error
	)
	if tx != nil {
		policies, err = s.store.PoliciesTx(tx, tenantID)
	} else {
		policies, err = s.store.Policies(ctx, tenantID)
	}
	if err != nil {
		return AttendancePolicyVersion{}, PolicyRules{}, apperr.From(err)
	}
	for _, policy := range policies {
		if policy.Status != "active" {
			continue
		}
		var version AttendancePolicyVersion
		var versionErr error
		if tx != nil {
			version, versionErr = s.store.LatestPolicyVersionForTx(tx, tenantID, policy.ID, on)
		} else {
			version, versionErr = s.store.LatestPolicyVersionFor(ctx, tenantID, policy.ID, on)
		}
		if versionErr != nil {
			if apperr.Is(versionErr, "RESOURCE_NOT_FOUND") {
				continue
			}
			return AttendancePolicyVersion{}, PolicyRules{}, apperr.From(versionErr)
		}
		rules, decodeErr := decodeRules(version)
		if decodeErr != nil {
			return AttendancePolicyVersion{}, PolicyRules{}, apperr.Internal
		}
		return version, rules, nil
	}
	return AttendancePolicyVersion{}, PolicyRules{}, apperr.New(409, "ATTENDANCE_POLICY_MISSING", "Attendance policy missing", "当前没有生效的考勤规则，请联系管理员配置。")
}

// selfEmployment resolves the employment used by a self-service request.
func (s *Service) selfEmployment(ctx context.Context, requested uint64) (employee.EmploymentSnapshot, error) {
	employeeID, ok := s.identity.SelfEmployeeID(ctx)
	if !ok {
		return employee.EmploymentSnapshot{}, apperr.PermissionDenied.WithDetail("当前成员未关联员工档案，无法使用本人假勤服务。")
	}
	snapshots, err := s.employment.EmploymentSnapshotsByEmployees(ctx, []uint64{employeeID})
	if err != nil {
		return employee.EmploymentSnapshot{}, apperr.From(err)
	}
	eligible := make([]employee.EmploymentSnapshot, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.EligibleForLeave() {
			eligible = append(eligible, snapshot)
		}
	}
	if len(eligible) == 0 {
		return employee.EmploymentSnapshot{}, apperr.New(409, "NO_ELIGIBLE_EMPLOYMENT", "No eligible employment", "当前没有可用于请假的用工关系。")
	}
	if requested != 0 {
		for _, snapshot := range eligible {
			if snapshot.EmploymentID == requested {
				return snapshot, nil
			}
		}
		return employee.EmploymentSnapshot{}, apperr.NotFound
	}
	if len(eligible) > 1 {
		return employee.EmploymentSnapshot{}, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "EMPLOYMENT_REQUIRED", Message: "存在多个有效用工关系，请先选择用工关系。"})
	}
	return eligible[0], nil
}

func parseDate(value string) (time.Time, error) {
	return time.Parse("2006-01-02", value)
}

func parseTimestamp(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

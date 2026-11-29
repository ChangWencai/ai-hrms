package employee

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// EmploymentDetail is the employment view with assignments and history.
type EmploymentDetail struct {
	EmploymentID     string                `json:"employmentId"`
	EmployeeID       string                `json:"employeeId"`
	EmployeeName     string                `json:"employeeName"`
	EmploymentNumber string                `json:"employmentNumber"`
	LegalEntityID    string                `json:"legalEntityId"`
	LegalEntityName  string                `json:"legalEntityName"`
	EmploymentType   string                `json:"employmentType"`
	Status           string                `json:"status"`
	HiredOn          string                `json:"hiredOn"`
	ProbationEndsOn  *string               `json:"probationEndsOn,omitempty"`
	TerminatedOn     *string               `json:"terminatedOn,omitempty"`
	Assignments      []AssignmentView      `json:"assignments"`
	Events           []EmploymentEventView `json:"events"`
	Version          uint64                `json:"version"`
}

// EmploymentEventView is one lifecycle fact.
type EmploymentEventView struct {
	EventType   string    `json:"eventType"`
	EffectiveOn string    `json:"effectiveOn"`
	CreatedAt   time.Time `json:"createdAt"`
}

// CreateEmploymentInput creates a direct-hire employment.
type CreateEmploymentInput struct {
	EmployeeID          uint64
	LegalEntityID       uint64
	EmploymentNo        string
	EmploymentType      string
	HiredOn             string
	ProbationEndsOn     string
	DepartmentID        uint64
	PositionID          uint64
	JobLevelID          uint64
	ManagerEmploymentID uint64
}

func (s *Service) createEmploymentRecord(ctx context.Context, tx *gorm.DB, tenantID uint64, input CreateEmploymentInput, status string) (Employment, JobAssignment, error) {
	employee, err := s.store.EmployeeByIDTx(tx, tenantID, input.EmployeeID)
	if err != nil {
		return Employment{}, JobAssignment{}, err
	}
	return s.createEmploymentFor(ctx, tx, tenantID, employee, input, status)
}

func (s *Service) createEmploymentFor(ctx context.Context, tx *gorm.DB, tenantID uint64, employee Employee, input CreateEmploymentInput, status string) (Employment, JobAssignment, error) {
	if employee.Status == "archived" {
		return Employment{}, JobAssignment{}, apperr.InvalidState.WithDetail("员工档案已归档。")
	}
	if err := s.validateEmploymentOrg(ctx, tenantID, input); err != nil {
		return Employment{}, JobAssignment{}, err
	}
	return s.createEmploymentWithOrg(ctx, tx, tenantID, employee, input, status)
}

// validateEmploymentOrg checks the requested organization references before a
// worker opens its write transaction and needs a second database connection.
func (s *Service) validateEmploymentOrg(ctx context.Context, tenantID uint64, input CreateEmploymentInput) error {
	entity, err := s.org.LegalEntity(ctx, tenantID, input.LegalEntityID)
	if err != nil {
		return err
	}
	if entity.Status != "active" {
		return apperr.Validation(apperr.FieldError{Field: "legalEntityId", Code: "INACTIVE_ENTITY", Message: "法人主体已停用。"})
	}
	department, err := s.org.Department(ctx, tenantID, input.DepartmentID)
	if err != nil {
		return err
	}
	if department.Status != "active" {
		return apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INACTIVE_DEPARTMENT", Message: "部门已停用。"})
	}
	position, err := s.org.Position(ctx, tenantID, input.PositionID)
	if err != nil {
		return err
	}
	if position.Status != "active" {
		return apperr.Validation(apperr.FieldError{Field: "positionId", Code: "INACTIVE_POSITION", Message: "岗位已停用。"})
	}
	return nil
}

func (s *Service) createEmploymentWithOrg(ctx context.Context, tx *gorm.DB, tenantID uint64, employee Employee, input CreateEmploymentInput, status string) (Employment, JobAssignment, error) {
	hiredOn := s.now().UTC().Truncate(24 * time.Hour)
	if strings.TrimSpace(input.HiredOn) != "" {
		parsed, parseErr := parseDate(input.HiredOn)
		if parseErr != nil {
			return Employment{}, JobAssignment{}, apperr.Validation(apperr.FieldError{Field: "hiredOn", Code: "INVALID_DATE", Message: "入职日期需为 YYYY-MM-DD。"})
		}
		hiredOn = parsed
	}
	probationEndsOn, err := datePtr(nilIfEmpty(input.ProbationEndsOn))
	if err != nil {
		return Employment{}, JobAssignment{}, apperr.Validation(apperr.FieldError{Field: "probationEndsOn", Code: "INVALID_DATE", Message: "试用期结束日期需为 YYYY-MM-DD。"})
	}
	if probationEndsOn != nil && !probationEndsOn.After(hiredOn) {
		return Employment{}, JobAssignment{}, apperr.Validation(apperr.FieldError{Field: "probationEndsOn", Code: "MUST_BE_AFTER_HIRE", Message: "试用期结束日期必须晚于入职日期。"})
	}
	employmentType := strings.TrimSpace(input.EmploymentType)
	if employmentType == "" {
		employmentType = "full_time"
	}
	switch employmentType {
	case "full_time", "part_time", "intern", "contract", "dispatch":
	default:
		return Employment{}, JobAssignment{}, apperr.Validation(apperr.FieldError{Field: "employmentType", Code: "INVALID_TYPE", Message: "用工类型不受支持。"})
	}
	employmentID, err := s.store.NewID()
	if err != nil {
		return Employment{}, JobAssignment{}, apperr.Internal
	}
	employmentNo := strings.TrimSpace(input.EmploymentNo)
	if employmentNo == "" {
		employmentNo = "EMP-" + strings.ToUpper(strconvBase36(employmentID))
	}
	employment := Employment{
		TenantID:        tenantID,
		ID:              employmentID,
		EmployeeID:      employee.ID,
		LegalEntityID:   input.LegalEntityID,
		EmploymentNo:    employmentNo,
		EmploymentType:  employmentType,
		Status:          status,
		HiredOn:         hiredOn,
		ProbationEndsOn: probationEndsOn,
	}
	if err := s.store.CreateEmployment(tx, employment); err != nil {
		return Employment{}, JobAssignment{}, err
	}
	if input.JobLevelID != 0 {
		if _, levelErr := s.org.JobLevel(ctx, tenantID, input.JobLevelID); levelErr != nil {
			return Employment{}, JobAssignment{}, levelErr
		}
	}
	assignmentID, err := s.store.NewID()
	if err != nil {
		return Employment{}, JobAssignment{}, apperr.Internal
	}
	assignment := JobAssignment{
		TenantID:       tenantID,
		ID:             assignmentID,
		EmploymentID:   employment.ID,
		DepartmentID:   input.DepartmentID,
		PositionID:     input.PositionID,
		AssignmentType: AssignmentPrimary,
		IsPrimary:      true,
		ValidFrom:      hiredOn,
		Version:        1,
	}
	if input.JobLevelID != 0 {
		levelID := input.JobLevelID
		assignment.JobLevelID = &levelID
	}
	if input.ManagerEmploymentID != 0 {
		managerAssignment, managerErr := s.currentPrimaryAssignment(ctx, tenantID, input.ManagerEmploymentID, hiredOn)
		if managerErr != nil {
			return Employment{}, JobAssignment{}, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "MANAGER_NOT_ASSIGNED", Message: "直属上级暂无有效任职关系。"})
		}
		assignment.ManagerAssignmentID = &managerAssignment.ID
	}
	if err := s.store.CreateAssignment(tx, assignment); err != nil {
		return Employment{}, JobAssignment{}, err
	}
	return employment, assignment, nil
}

// CreateEmployment creates a direct-hire employment and its primary assignment.
func (s *Service) CreateEmployment(ctx context.Context, input CreateEmploymentInput) (EmploymentDetail, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EmploymentDetail{}, err
	}
	status := EmploymentActive
	if strings.TrimSpace(input.ProbationEndsOn) != "" {
		status = EmploymentProbation
	}
	employmentID := uint64(0)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		employment, _, createErr := s.createEmploymentRecord(ctx, tx, actor.TenantID, input, status)
		if createErr != nil {
			return createErr
		}
		employmentID = employment.ID
		eventID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		if eventErr := s.store.CreateEmploymentEvent(tx, EmploymentEvent{
			TenantID:          actor.TenantID,
			ID:                eventID,
			EmploymentID:      employment.ID,
			EventType:         "hired",
			EffectiveOn:       employment.HiredOn,
			ActorMembershipID: &actor.MembershipID,
		}); eventErr != nil {
			return eventErr
		}
		if err := s.recordAudit(ctx, tx, "employee.employment.create", "employment", employment.ID); err != nil {
			return err
		}
		return s.emitEmploymentStarted(tx, employment)
	})
	if err != nil {
		return EmploymentDetail{}, apperr.From(err)
	}
	return s.GetEmployment(ctx, employmentID)
}

func (s *Service) currentPrimaryAssignment(ctx context.Context, tenantID, employmentID uint64, on time.Time) (JobAssignment, error) {
	assignments, err := s.store.AssignmentsForEmployment(ctx, tenantID, employmentID)
	if err != nil {
		return JobAssignment{}, err
	}
	assignment := currentAssignment(assignments, on)
	if assignment == nil {
		return JobAssignment{}, apperr.NotFound
	}
	return *assignment, nil
}

// ListEmployments lists employments filtered by employee or status.
func (s *Service) ListEmployments(ctx context.Context, employeeID uint64, status string, offset, pageSize int) ([]EmploymentDetail, int, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := s.store.DB().WithContext(ctx).Where("tenant_id = ?", actor.TenantID)
	if employeeID != 0 {
		query = query.Where("employee_id = ?", employeeID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var employments []Employment
	if err := query.Order("hired_on DESC, id DESC").Find(&employments).Error; err != nil {
		return nil, 0, apperr.Internal.WithDetail("无法读取用工关系。")
	}
	total := len(employments)
	start := offset
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	items := make([]EmploymentDetail, 0, end-start)
	for _, employment := range employments[start:end] {
		detail, detailErr := s.employmentDetail(ctx, actor.TenantID, employment)
		if detailErr != nil {
			return nil, 0, detailErr
		}
		items = append(items, detail)
	}
	return items, total, nil
}

// GetEmployment returns one employment with assignments and events.
func (s *Service) GetEmployment(ctx context.Context, employmentID uint64) (EmploymentDetail, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EmploymentDetail{}, err
	}
	employment, err := s.store.EmploymentByID(ctx, actor.TenantID, employmentID)
	if err != nil {
		return EmploymentDetail{}, err
	}
	return s.employmentDetail(ctx, actor.TenantID, employment)
}

func (s *Service) employmentDetail(ctx context.Context, tenantID uint64, employment Employment) (EmploymentDetail, error) {
	employee, err := s.store.EmployeeByID(ctx, tenantID, employment.EmployeeID)
	if err != nil {
		return EmploymentDetail{}, err
	}
	entity, err := s.org.LegalEntity(ctx, tenantID, employment.LegalEntityID)
	if err != nil {
		return EmploymentDetail{}, err
	}
	assignments, err := s.store.AssignmentsForEmployment(ctx, tenantID, employment.ID)
	if err != nil {
		return EmploymentDetail{}, err
	}
	events, err := s.store.EmploymentEvents(ctx, tenantID, employment.ID)
	if err != nil {
		return EmploymentDetail{}, err
	}
	detail := EmploymentDetail{
		EmploymentID:     ids.Encode(ids.Employment, employment.ID),
		EmployeeID:       ids.Encode(ids.Employee, employment.EmployeeID),
		EmployeeName:     employee.DisplayName,
		EmploymentNumber: employment.EmploymentNo,
		LegalEntityID:    ids.Encode(ids.LegalEntity, employment.LegalEntityID),
		LegalEntityName:  entity.Name,
		EmploymentType:   employment.EmploymentType,
		Status:           employment.Status,
		HiredOn:          formatDate(employment.HiredOn),
		Assignments:      s.assignmentViews(ctx, tenantID, assignments),
		Events:           make([]EmploymentEventView, 0, len(events)),
		Version:          employment.ID,
	}
	if employment.ProbationEndsOn != nil {
		value := formatDate(*employment.ProbationEndsOn)
		detail.ProbationEndsOn = &value
	}
	if employment.TerminatedOn != nil {
		value := formatDate(*employment.TerminatedOn)
		detail.TerminatedOn = &value
	}
	for _, event := range events {
		detail.Events = append(detail.Events, EmploymentEventView{
			EventType:   event.EventType,
			EffectiveOn: formatDate(event.EffectiveOn),
			CreatedAt:   event.CreatedAt,
		})
	}
	return detail, nil
}

func (s *Service) emitEmploymentStarted(tx *gorm.DB, employment Employment) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, employment.TenantID, outboxEvent("employment", employment.ID, 1, EventEmploymentStarted, map[string]any{
		"employeeId":   ids.Encode(ids.Employee, employment.EmployeeID),
		"employmentId": ids.Encode(ids.Employment, employment.ID),
		"effectiveAt":  formatDate(employment.HiredOn),
	}))
	return err
}

func (s *Service) emitEmploymentEnded(tx *gorm.DB, employment Employment, effectiveOn time.Time) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, employment.TenantID, outboxEvent("employment", employment.ID, 2, EventEmploymentEnded, map[string]any{
		"employeeId":   ids.Encode(ids.Employee, employment.EmployeeID),
		"employmentId": ids.Encode(ids.Employment, employment.ID),
		"effectiveAt":  formatDate(effectiveOn),
	}))
	return err
}

// ValidateInvitableEmployee verifies an employee can be linked to an invitation.
func (s *Service) ValidateInvitableEmployee(ctx context.Context, tenantID, employeeID uint64, email string) error {
	employee, err := s.store.EmployeeByID(ctx, tenantID, employeeID)
	if err != nil {
		return err
	}
	if employee.Status == "archived" {
		return apperr.InvalidState.WithDetail("员工档案已归档，不能邀请。")
	}
	if strings.TrimSpace(email) != "" && len(employee.WorkEmailLookupHash) > 0 {
		if !equalBytes(employee.WorkEmailLookupHash, s.cipher.LookupHash(secretsNormalizeEmail(email))) {
			return apperr.Validation(apperr.FieldError{Field: "email", Code: "EMAIL_MISMATCH", Message: "邀请邮箱与员工档案工作邮箱不一致。"})
		}
	}
	return nil
}

func nilIfEmpty(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func strconvBase36(value uint64) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	if value == 0 {
		return "0"
	}
	buffer := make([]byte, 0, 13)
	for value > 0 {
		buffer = append(buffer, alphabet[value%36])
		value /= 36
	}
	for left, right := 0, len(buffer)-1; left < right; left, right = left+1, right-1 {
		buffer[left], buffer[right] = buffer[right], buffer[left]
	}
	return string(buffer)
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func secretsNormalizeEmail(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

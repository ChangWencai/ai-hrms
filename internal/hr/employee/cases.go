package employee

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// CaseChecklistItem is one onboarding or offboarding checklist entry.
type CaseChecklistItem struct {
	Code     string `json:"code"`
	Label    string `json:"label"`
	Done     bool   `json:"done"`
	Required bool   `json:"required"`
}

// SummaryField is a labelled value rendered in case summaries.
type SummaryField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// LifecycleCaseView is the public representation of a lifecycle case.
type LifecycleCaseView struct {
	CaseID                 string              `json:"caseId"`
	CaseType               string              `json:"caseType"`
	Status                 string              `json:"status"`
	EmploymentID           string              `json:"employmentId"`
	EmployeeID             string              `json:"employeeId"`
	EmployeeName           string              `json:"employeeName"`
	EffectiveOn            string              `json:"effectiveOn"`
	OwnerName              string              `json:"ownerName"`
	WorkflowInstanceID     *string             `json:"workflowInstanceId"`
	WorkflowStartStatus    string              `json:"workflowStartStatus"`
	WorkflowStartErrorCode string              `json:"workflowStartErrorCode,omitempty"`
	MissingItems           []string            `json:"missingItems"`
	Checklist              []CaseChecklistItem `json:"checklist"`
	SummaryFields          []SummaryField      `json:"summaryFields"`
	UpdatedAt              time.Time           `json:"updatedAt"`
	Version                uint64              `json:"version"`
	AllowedActions         []string            `json:"allowedActions"`
}

func workflowStartStatus(status string, instanceID *uint64) string {
	switch status {
	case CaseSubmitted:
		return "pending"
	case CaseBlocked:
		return "blocked"
	}
	if instanceID != nil {
		return "started"
	}
	return ""
}

func caseAllowedActions(status string) []string {
	switch status {
	case CaseDraft, CaseRejected:
		return []string{"update_case", "submit_workflow"}
	case CaseApproved:
		return []string{"complete_case"}
	case CaseBlocked:
		return []string{"retry_workflow_start"}
	default:
		return []string{}
	}
}

func (s *Service) caseEmployeeInfo(ctx context.Context, tenantID uint64, employmentID uint64) (string, string, string, []CaseChecklistItem, []string, error) {
	employment, err := s.store.EmploymentByID(ctx, tenantID, employmentID)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	employee, err := s.store.EmployeeByID(ctx, tenantID, employment.EmployeeID)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	assignments, err := s.store.AssignmentsForEmployment(ctx, tenantID, employmentID)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	current := currentAssignment(assignments, s.now().UTC())
	checklist := []CaseChecklistItem{
		{Code: "employee_profile", Label: "员工基础档案", Done: strings.TrimSpace(employee.DisplayName) != "", Required: true},
		{Code: "employment_record", Label: "用工关系与工号", Done: strings.TrimSpace(employment.EmploymentNo) != "", Required: true},
		{Code: "primary_assignment", Label: "部门与岗位", Done: current != nil, Required: true},
		{Code: "employment_contract", Label: "劳动合同归档", Done: false, Required: false},
		{Code: "account_provisioning", Label: "账号开通", Done: false, Required: false},
	}
	missing := []string{}
	for _, item := range checklist {
		if item.Required && !item.Done {
			missing = append(missing, item.Label)
		}
	}
	return employee.DisplayName, employee.DisplayName, employment.EmploymentNo, checklist, missing, nil
}

func encodeInstanceRef(instanceID *uint64) *string {
	if instanceID == nil {
		return nil
	}
	value := ids.Encode(ids.WorkflowInst, *instanceID)
	return &value
}

// ---------------------------------------------------------------- onboarding

// CreateOnboardingInput starts an onboarding draft.
type CreateOnboardingInput struct {
	EmployeeID          uint64
	NewEmployee         *CreateEmployeeInput
	LegalEntityID       uint64
	DepartmentID        uint64
	PositionID          uint64
	JobLevelID          uint64
	ManagerEmploymentID uint64
	EmploymentNo        string
	EmploymentType      string
	HiredOn             string
	ProbationEndsOn     string
	TargetStartOn       string
}

// CreateOnboardingCase creates the employee/employment draft and the case.
func (s *Service) CreateOnboardingCase(ctx context.Context, input CreateOnboardingInput) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	targetStartOn, err := s.onboardingDate(input)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	var caseID uint64
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		draft, err := s.createOnboardingDraft(ctx, tx, actor.TenantID, actor.MembershipID, input, targetStartOn, false)
		if err != nil {
			return err
		}
		caseID = draft.caseID
		return s.recordAudit(ctx, tx, "employee.onboarding.create", "onboarding_case", caseID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetOnboardingCase(ctx, caseID)
}

func (s *Service) onboardingDate(input CreateOnboardingInput) (time.Time, error) {
	if input.EmployeeID == 0 && input.NewEmployee == nil {
		return time.Time{}, apperr.Validation(apperr.FieldError{Field: "employee", Code: "REQUIRED", Message: "请选择已有员工或填写新员工资料。"})
	}
	if input.LegalEntityID == 0 || input.DepartmentID == 0 || input.PositionID == 0 {
		return time.Time{}, apperr.Validation(apperr.FieldError{Field: "employment", Code: "REQUIRED", Message: "法人主体、部门和岗位均为必填。"})
	}
	targetStartOn := s.now().UTC().Truncate(24 * time.Hour)
	if strings.TrimSpace(input.TargetStartOn) != "" {
		parsed, parseErr := parseDate(input.TargetStartOn)
		if parseErr != nil {
			return time.Time{}, apperr.Validation(apperr.FieldError{Field: "targetStartOn", Code: "INVALID_DATE", Message: "预计入职日期需为 YYYY-MM-DD。"})
		}
		targetStartOn = parsed
	}
	return targetStartOn, nil
}

type onboardingDraft struct {
	caseID, employeeID, employmentID uint64
}

func (s *Service) createOnboardingDraft(ctx context.Context, tx *gorm.DB, tenantID, membershipID uint64, input CreateOnboardingInput, targetStartOn time.Time, orgValidated bool) (onboardingDraft, error) {
	var employee Employee
	if input.EmployeeID == 0 {
		created, createErr := s.createEmployeeRecord(ctx, tx, tenantID, *input.NewEmployee)
		if createErr != nil {
			return onboardingDraft{}, createErr
		}
		employee = created
	} else {
		existing, readErr := s.store.EmployeeByIDTx(tx, tenantID, input.EmployeeID)
		if readErr != nil {
			return onboardingDraft{}, readErr
		}
		employee = existing
	}
	employmentInput := CreateEmploymentInput{
		EmployeeID:          employee.ID,
		LegalEntityID:       input.LegalEntityID,
		EmploymentNo:        input.EmploymentNo,
		EmploymentType:      input.EmploymentType,
		HiredOn:             formatDate(targetStartOn),
		ProbationEndsOn:     input.ProbationEndsOn,
		DepartmentID:        input.DepartmentID,
		PositionID:          input.PositionID,
		JobLevelID:          input.JobLevelID,
		ManagerEmploymentID: input.ManagerEmploymentID,
	}
	createEmployment := s.createEmploymentFor
	if orgValidated {
		createEmployment = s.createEmploymentWithOrg
	}
	employment, _, createErr := createEmployment(ctx, tx, tenantID, employee, employmentInput, EmploymentPending)
	if createErr != nil {
		return onboardingDraft{}, createErr
	}
	id, idErr := s.store.NewID()
	if idErr != nil {
		return onboardingDraft{}, idErr
	}
	checklist, _ := json.Marshal(map[string]any{"items": []string{"employee_profile", "employment_record", "primary_assignment", "employment_contract", "account_provisioning"}})
	caseRecord := OnboardingCase{
		TenantID:              tenantID,
		ID:                    id,
		EmploymentID:          employment.ID,
		TargetStartOn:         targetStartOn,
		Status:                CaseDraft,
		ChecklistSnapshotJSON: checklist,
	}
	if createErr := s.store.CreateOnboardingCase(tx, caseRecord); createErr != nil {
		return onboardingDraft{}, createErr
	}
	for _, task := range onboardingChecklistTasks() {
		taskID, idErr := s.store.NewID()
		if idErr != nil {
			return onboardingDraft{}, idErr
		}
		assignee := membershipID
		if createErr := s.store.CreateOnboardingTask(tx, OnboardingTask{
			TenantID:             tenantID,
			ID:                   taskID,
			OnboardingCaseID:     caseRecord.ID,
			TaskCode:             task.Code,
			Title:                task.Label,
			AssigneeMembershipID: &assignee,
			Status:               "pending",
		}); createErr != nil {
			return onboardingDraft{}, createErr
		}
	}
	return onboardingDraft{caseID: id, employeeID: employee.ID, employmentID: employment.ID}, nil
}

func onboardingChecklistTasks() []CaseChecklistItem {
	return []CaseChecklistItem{
		{Code: "employee_profile", Label: "核对员工基础档案", Required: true},
		{Code: "employment_record", Label: "确认用工关系与工号", Required: true},
		{Code: "primary_assignment", Label: "配置部门与岗位", Required: true},
		{Code: "employment_contract", Label: "归档劳动合同", Required: false},
		{Code: "account_provisioning", Label: "开通系统账号", Required: false},
	}
}

// GetOnboardingCase returns one onboarding case.
func (s *Service) GetOnboardingCase(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OnboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	return s.onboardingView(ctx, actor.TenantID, caseRecord)
}

func (s *Service) onboardingView(ctx context.Context, tenantID uint64, caseRecord OnboardingCase) (LifecycleCaseView, error) {
	employeeName, ownerName, _, checklist, missing, err := s.caseEmployeeInfo(ctx, tenantID, caseRecord.EmploymentID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	view := LifecycleCaseView{
		CaseID:              ids.Encode(ids.OnboardingCase, caseRecord.ID),
		CaseType:            "onboarding",
		Status:              caseRecord.Status,
		EmploymentID:        ids.Encode(ids.Employment, caseRecord.EmploymentID),
		EmployeeName:        employeeName,
		OwnerName:           ownerName,
		EffectiveOn:         formatDate(caseRecord.TargetStartOn),
		WorkflowInstanceID:  encodeInstanceRef(caseRecord.WorkflowInstanceID),
		WorkflowStartStatus: workflowStartStatus(caseRecord.Status, caseRecord.WorkflowInstanceID),
		MissingItems:        missing,
		Checklist:           checklist,
		SummaryFields: []SummaryField{
			{Label: "预计入职日", Value: formatDate(caseRecord.TargetStartOn)},
			{Label: "阻塞原因", Value: errorHint(caseRecord.WorkflowStartErrorCode)},
		},
		UpdatedAt:      caseRecord.UpdatedAt,
		Version:        caseRecord.ID,
		AllowedActions: caseAllowedActions(caseRecord.Status),
	}
	if caseRecord.WorkflowStartErrorCode != nil {
		view.WorkflowStartErrorCode = *caseRecord.WorkflowStartErrorCode
	}
	employment, employmentErr := s.store.EmploymentByID(ctx, tenantID, caseRecord.EmploymentID)
	if employmentErr == nil {
		view.EmployeeID = ids.Encode(ids.Employee, employment.EmployeeID)
	}
	return view, nil
}

func errorHint(code *string) string {
	if code == nil {
		return ""
	}
	return *code
}

// ListOnboardingCases lists onboarding cases.
func (s *Service) ListOnboardingCases(ctx context.Context, status string, limit int) ([]LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cases, err := s.store.OnboardingCases(ctx, actor.TenantID, status, limit)
	if err != nil {
		return nil, err
	}
	result := make([]LifecycleCaseView, 0, len(cases))
	for _, caseRecord := range cases {
		view, viewErr := s.onboardingView(ctx, actor.TenantID, caseRecord)
		if viewErr != nil {
			continue
		}
		result = append(result, view)
	}
	return result, nil
}

// UpdateOnboardingInput edits an onboarding draft.
type UpdateOnboardingInput struct {
	TargetStartOn       string
	EmploymentType      string
	ProbationEndsOn     *string
	DepartmentID        uint64
	PositionID          uint64
	JobLevelID          uint64
	ManagerEmploymentID uint64
	ExpectedVersion     uint64
}

// UpdateOnboardingCase edits a draft or rejected onboarding case.
func (s *Service) UpdateOnboardingCase(ctx context.Context, caseID uint64, input UpdateOnboardingInput) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OnboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseDraft && caseRecord.Status != CaseRejected {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("只有草稿或被退回的入职办理可以修改。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{}
		if strings.TrimSpace(input.TargetStartOn) != "" {
			parsed, parseErr := parseDate(input.TargetStartOn)
			if parseErr != nil {
				return apperr.Validation(apperr.FieldError{Field: "targetStartOn", Code: "INVALID_DATE", Message: "预计入职日期需为 YYYY-MM-DD。"})
			}
			updates["target_start_on"] = parsed
		}
		if len(updates) > 0 {
			if updateErr := s.store.UpdateOnboardingCase(tx, actor.TenantID, caseID, updates); updateErr != nil {
				return updateErr
			}
		}
		employmentUpdates := map[string]any{}
		if input.EmploymentType != "" {
			employmentUpdates["employment_type"] = input.EmploymentType
		}
		if input.ProbationEndsOn != nil {
			parsed, parseErr := datePtr(input.ProbationEndsOn)
			if parseErr != nil {
				return apperr.Validation(apperr.FieldError{Field: "probationEndsOn", Code: "INVALID_DATE", Message: "试用期结束日期需为 YYYY-MM-DD。"})
			}
			employmentUpdates["probation_ends_on"] = parsed
		}
		if len(employmentUpdates) > 0 {
			if updateErr := s.store.UpdateEmployment(tx, actor.TenantID, caseRecord.EmploymentID, employmentUpdates); updateErr != nil {
				return updateErr
			}
		}
		assignmentUpdates := map[string]any{}
		if input.DepartmentID != 0 {
			if _, departmentErr := s.org.Department(ctx, actor.TenantID, input.DepartmentID); departmentErr != nil {
				return departmentErr
			}
			assignmentUpdates["department_id"] = input.DepartmentID
		}
		if input.PositionID != 0 {
			if _, positionErr := s.org.Position(ctx, actor.TenantID, input.PositionID); positionErr != nil {
				return positionErr
			}
			assignmentUpdates["position_id"] = input.PositionID
		}
		if input.JobLevelID != 0 {
			if _, levelErr := s.org.JobLevel(ctx, actor.TenantID, input.JobLevelID); levelErr != nil {
				return levelErr
			}
			assignmentUpdates["job_level_id"] = input.JobLevelID
		}
		if input.ManagerEmploymentID != 0 {
			managerAssignment, managerErr := s.currentPrimaryAssignment(ctx, actor.TenantID, input.ManagerEmploymentID, s.now().UTC())
			if managerErr != nil {
				return apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "MANAGER_NOT_ASSIGNED", Message: "直属上级暂无有效任职关系。"})
			}
			assignmentUpdates["manager_assignment_id"] = managerAssignment.ID
		}
		if len(assignmentUpdates) > 0 {
			assignments, assignmentErr := s.store.AssignmentsForEmployment(ctx, actor.TenantID, caseRecord.EmploymentID)
			if assignmentErr != nil {
				return assignmentErr
			}
			current := currentAssignment(assignments, s.now().UTC())
			if current == nil {
				return apperr.InvalidState.WithDetail("该用工关系还没有任职记录。")
			}
			if updateErr := s.store.UpdateAssignmentFields(tx, actor.TenantID, current.ID, assignmentUpdates); updateErr != nil {
				return updateErr
			}
		}
		return s.recordAudit(ctx, tx, "employee.onboarding.update", "onboarding_case", caseID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetOnboardingCase(ctx, caseID)
}

// SubmitOnboardingCase submits a draft case for approval.
func (s *Service) SubmitOnboardingCase(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OnboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseDraft && caseRecord.Status != CaseRejected {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("当前离线状态不允许提交入职审批。")
	}
	_, _, _, _, missing, err := s.caseEmployeeInfo(ctx, actor.TenantID, caseRecord.EmploymentID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if len(missing) > 0 {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "checklist", Code: "CHECKLIST_INCOMPLETE", Message: "入职资料不完整：" + strings.Join(missing, "、") + "。"})
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateOnboardingCase(tx, actor.TenantID, caseID, map[string]any{
			"status":                    CaseSubmitted,
			"workflow_start_error_code": nil,
		}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.submitLifecycleEvent(ctx, tx, "onboarding_case", caseID, caseRecord.EmploymentID,
			map[string]any{"employmentId": ids.Encode(ids.Employment, caseRecord.EmploymentID)}, EventOnboardingSubmitted); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "employee.onboarding.submit", "onboarding_case", caseID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetOnboardingCase(ctx, caseID)
}

// CompleteOnboardingCase activates the employment after approval.
func (s *Service) CompleteOnboardingCase(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OnboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseApproved {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("入职审批通过后才能完成办理。")
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		employment, lockErr := s.store.LockEmployment(tx, actor.TenantID, caseRecord.EmploymentID)
		if lockErr != nil {
			return lockErr
		}
		status := EmploymentActive
		if employment.ProbationEndsOn != nil && employment.ProbationEndsOn.After(now) {
			status = EmploymentProbation
		}
		if updateErr := s.store.UpdateEmployment(tx, actor.TenantID, employment.ID, map[string]any{
			"status": status,
		}); updateErr != nil {
			return updateErr
		}
		eventID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		if eventErr := s.store.CreateEmploymentEvent(tx, EmploymentEvent{
			TenantID:          actor.TenantID,
			ID:                eventID,
			EmploymentID:      employment.ID,
			EventType:         "onboarded",
			EffectiveOn:       employment.HiredOn,
			ActorMembershipID: &actor.MembershipID,
		}); eventErr != nil {
			return eventErr
		}
		if updateErr := s.store.UpdateOnboardingCase(tx, actor.TenantID, caseID, map[string]any{
			"status":       CaseCompleted,
			"completed_at": now,
		}); updateErr != nil {
			return updateErr
		}
		employment.Status = status
		if eventErr := s.emitEmploymentStarted(tx, employment); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "employee.onboarding.complete", "onboarding_case", caseID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	// 入职办理完成后发送欢迎短信。短信属于通知增强,失败不回滚入职结果,
	// 只记录告警,避免因第三方通道故障导致业务操作回退。
	s.notifyOnboarded(ctx, actor.TenantID, caseRecord.EmploymentID)
	return s.GetOnboardingCase(ctx, caseID)
}

// notifyOnboarded sends the welcome SMS for a completed onboarding case.
func (s *Service) notifyOnboarded(ctx context.Context, tenantID, employmentID uint64) {
	if s.onboarding == nil {
		return
	}
	employment, err := s.store.EmploymentByID(ctx, tenantID, employmentID)
	if err != nil {
		return
	}
	profile, err := s.store.PrivateProfile(ctx, tenantID, employment.EmployeeID)
	if err != nil || len(profile.PhoneCiphertext) == 0 {
		return
	}
	phone, err := s.cipher.DecryptString(profile.PhoneCiphertext)
	if err != nil || phone == "" {
		return
	}
	name := ""
	if employee, empErr := s.store.EmployeeByID(ctx, tenantID, employment.EmployeeID); empErr == nil && employee.PreferredName != nil {
		name = *employee.PreferredName
	}
	if sendErr := s.onboarding.SendOnboardingNotice(ctx, phone, name, ""); sendErr != nil {
		s.log.WarnContext(ctx, "onboarding sms could not be sent", "error", sendErr.Error())
	}
}

// RetryOnboardingWorkflow retries a blocked workflow start.
func (s *Service) RetryOnboardingWorkflow(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if s.workflow == nil {
		return LifecycleCaseView{}, apperr.DependencyUnavailable
	}
	caseRecord, err := s.store.OnboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseBlocked {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("只有阻塞的流程可以重试启动。")
	}
	instance, retryErr := s.workflow.RetryStart(ctx, actor.TenantID, SubjectOnboarding, caseID)
	if retryErr != nil {
		return LifecycleCaseView{}, apperr.From(retryErr)
	}
	if updateErr := s.store.UpdateOnboardingCase(nil, actor.TenantID, caseID, map[string]any{
		"status":                    CasePendingApproval,
		"workflow_instance_id":      instance.ID,
		"workflow_start_error_code": nil,
	}); updateErr != nil {
		return LifecycleCaseView{}, apperr.From(updateErr)
	}
	return s.GetOnboardingCase(ctx, caseID)
}

func (s *Service) submitLifecycleEvent(ctx context.Context, tx *gorm.DB, subjectType string, subjectID, employmentID uint64, variables map[string]any, eventType string) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"subjectType":           subjectType,
		"subjectId":             ids.Encode(ids.Reference, subjectID),
		"requesterMembershipId": ids.Encode(ids.Membership, actor.MembershipID),
		"employmentId":          ids.Encode(ids.Employment, employmentID),
		"variables":             variables,
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outboxEvent(subjectType, subjectID, 1, eventType, payload))
	return err
}

// ---------------------------------------------------------------- probation

// CreateProbationInput starts a probation review.
type CreateProbationInput struct {
	EmploymentID         uint64
	ReviewerMembershipID uint64
	DueOn                string
	Evaluation           string
}

// CreateProbationReview creates a probation review draft.
func (s *Service) CreateProbationReview(ctx context.Context, input CreateProbationInput) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	employment, err := s.store.EmploymentByID(ctx, actor.TenantID, input.EmploymentID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if employment.Status != EmploymentProbation {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("该用工关系当前不在试用期。")
	}
	dueOn := s.now().UTC().Truncate(24 * time.Hour)
	if strings.TrimSpace(input.DueOn) != "" {
		parsed, parseErr := parseDate(input.DueOn)
		if parseErr != nil {
			return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "dueOn", Code: "INVALID_DATE", Message: "评价截止日期需为 YYYY-MM-DD。"})
		}
		dueOn = parsed
	}
	reviewer := input.ReviewerMembershipID
	if reviewer == 0 {
		reviewer = actor.MembershipID
	}
	reviewID, err := s.store.NewID()
	if err != nil {
		return LifecycleCaseView{}, apperr.Internal
	}
	review := ProbationReview{
		TenantID:             actor.TenantID,
		ID:                   reviewID,
		EmploymentID:         employment.ID,
		ReviewerMembershipID: reviewer,
		DueOn:                dueOn,
		Status:               CaseDraft,
	}
	if strings.TrimSpace(input.Evaluation) != "" {
		encrypted, encryptErr := s.cipher.EncryptString(input.Evaluation)
		if encryptErr != nil {
			return LifecycleCaseView{}, apperr.Internal
		}
		review.EvaluationCiphertext = encrypted
	}
	if createErr := s.store.CreateProbationReview(nil, review); createErr != nil {
		return LifecycleCaseView{}, apperr.From(createErr)
	}
	return s.GetProbationReview(ctx, reviewID)
}

// GetProbationReview returns one review.
func (s *Service) GetProbationReview(ctx context.Context, reviewID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	review, err := s.store.ProbationReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	return s.probationView(ctx, actor.TenantID, review)
}

func (s *Service) probationView(ctx context.Context, tenantID uint64, review ProbationReview) (LifecycleCaseView, error) {
	employment, err := s.store.EmploymentByID(ctx, tenantID, review.EmploymentID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	employee, err := s.store.EmployeeByID(ctx, tenantID, employment.EmployeeID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	checklist := []CaseChecklistItem{
		{Code: "probation_evaluation", Label: "试用期评价记录", Done: len(review.EvaluationCiphertext) > 0, Required: true},
		{Code: "approval", Label: "转正审批", Done: review.Status == CaseApproved || review.Status == CaseCompleted, Required: true},
	}
	missing := []string{}
	for _, item := range checklist {
		if item.Required && !item.Done {
			missing = append(missing, item.Label)
		}
	}
	view := LifecycleCaseView{
		CaseID:              ids.Encode(ids.Probation, review.ID),
		CaseType:            "probation",
		Status:              review.Status,
		EmploymentID:        ids.Encode(ids.Employment, employment.ID),
		EmployeeID:          ids.Encode(ids.Employee, employee.ID),
		EmployeeName:        employee.DisplayName,
		OwnerName:           employee.DisplayName,
		EffectiveOn:         formatDate(review.DueOn),
		WorkflowInstanceID:  encodeInstanceRef(review.WorkflowInstanceID),
		WorkflowStartStatus: workflowStartStatus(review.Status, review.WorkflowInstanceID),
		MissingItems:        missing,
		Checklist:           checklist,
		SummaryFields: []SummaryField{
			{Label: "评价截止日", Value: formatDate(review.DueOn)},
			{Label: "转正结果", Value: decisionLabel(review.DecisionCode)},
		},
		UpdatedAt:      review.UpdatedAt,
		Version:        review.ID,
		AllowedActions: caseAllowedActions(review.Status),
	}
	if review.WorkflowStartErrorCode != nil {
		view.WorkflowStartErrorCode = *review.WorkflowStartErrorCode
	}
	return view, nil
}

func decisionLabel(code *string) string {
	if code == nil {
		return "待决定"
	}
	switch *code {
	case "passed":
		return "通过转正"
	case "extended":
		return "延长试用期"
	case "failed":
		return "未通过"
	default:
		return *code
	}
}

// UpdateProbationReviewInput edits a probation review.
type UpdateProbationReviewInput struct {
	DueOn           string
	Evaluation      *string
	DecisionCode    *string
	ExpectedVersion uint64
}

// UpdateProbationReview edits a draft review.
func (s *Service) UpdateProbationReview(ctx context.Context, reviewID uint64, input UpdateProbationReviewInput) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	review, err := s.store.ProbationReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if review.Status != CaseDraft && review.Status != CaseRejected {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("只有草稿或被退回的转正评价可以修改。")
	}
	updates := map[string]any{}
	if strings.TrimSpace(input.DueOn) != "" {
		parsed, parseErr := parseDate(input.DueOn)
		if parseErr != nil {
			return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "dueOn", Code: "INVALID_DATE", Message: "评价截止日期需为 YYYY-MM-DD。"})
		}
		updates["due_on"] = parsed
	}
	if input.Evaluation != nil {
		encrypted, encryptErr := s.cipher.EncryptString(strings.TrimSpace(*input.Evaluation))
		if encryptErr != nil {
			return LifecycleCaseView{}, apperr.Internal
		}
		updates["evaluation_ciphertext"] = encrypted
	}
	if input.DecisionCode != nil {
		switch *input.DecisionCode {
		case "passed", "extended", "failed":
			updates["decision_code"] = *input.DecisionCode
		default:
			return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "decisionCode", Code: "INVALID_DECISION", Message: "转正结果仅支持 passed、extended 或 failed。"})
		}
	}
	if len(updates) == 0 {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "body", Code: "NO_CHANGES", Message: "没有可更新的字段。"})
	}
	if updateErr := s.store.UpdateProbationReview(nil, actor.TenantID, reviewID, updates); updateErr != nil {
		return LifecycleCaseView{}, apperr.From(updateErr)
	}
	return s.GetProbationReview(ctx, reviewID)
}

// SubmitProbationReview submits the review for approval.
func (s *Service) SubmitProbationReview(ctx context.Context, reviewID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	review, err := s.store.ProbationReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if review.Status != CaseDraft && review.Status != CaseRejected {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("当前状态不允许提交转正审批。")
	}
	if len(review.EvaluationCiphertext) == 0 {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "evaluation", Code: "REQUIRED", Message: "请先填写试用期评价。"})
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateProbationReview(tx, actor.TenantID, reviewID, map[string]any{
			"status":                    CaseSubmitted,
			"submitted_at":              now,
			"workflow_start_error_code": nil,
		}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.submitLifecycleEvent(ctx, tx, SubjectProbation, reviewID, review.EmploymentID, nil, EventProbationSubmitted); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "employee.probation.submit", "probation_review", reviewID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetProbationReview(ctx, reviewID)
}

// CompleteProbationReview applies the confirmation decision.
func (s *Service) CompleteProbationReview(ctx context.Context, reviewID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	review, err := s.store.ProbationReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if review.Status != CaseApproved {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("转正审批通过后才能完成办理。")
	}
	decision := "passed"
	if review.DecisionCode != nil {
		decision = *review.DecisionCode
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		employment, lockErr := s.store.LockEmployment(tx, actor.TenantID, review.EmploymentID)
		if lockErr != nil {
			return lockErr
		}
		if decision != "extended" {
			if updateErr := s.store.UpdateEmployment(tx, actor.TenantID, employment.ID, map[string]any{"status": EmploymentActive}); updateErr != nil {
				return updateErr
			}
		}
		eventID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		if eventErr := s.store.CreateEmploymentEvent(tx, EmploymentEvent{
			TenantID:          actor.TenantID,
			ID:                eventID,
			EmploymentID:      employment.ID,
			EventType:         "probation_" + decision,
			EffectiveOn:       now.Truncate(24 * time.Hour),
			ActorMembershipID: &actor.MembershipID,
		}); eventErr != nil {
			return eventErr
		}
		if updateErr := s.store.UpdateProbationReview(tx, actor.TenantID, reviewID, map[string]any{
			"status":        CaseCompleted,
			"decision_code": decision,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "employee.probation.complete", "probation_review", reviewID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetProbationReview(ctx, reviewID)
}

// ListProbationReviews lists reviews.
func (s *Service) ListProbationReviews(ctx context.Context, status string, limit int) ([]LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	reviews, err := s.store.ProbationReviews(ctx, actor.TenantID, status, limit)
	if err != nil {
		return nil, err
	}
	result := make([]LifecycleCaseView, 0, len(reviews))
	for _, review := range reviews {
		view, viewErr := s.probationView(ctx, actor.TenantID, review)
		if viewErr != nil {
			continue
		}
		result = append(result, view)
	}
	return result, nil
}

// ---------------------------------------------------------------- offboarding

// CreateOffboardingInput starts an exit case.
type CreateOffboardingInput struct {
	EmploymentID     uint64
	RequestedLastDay string
	ReasonCode       string
	Reason           string
}

// CreateOffboardingCase creates an exit draft.
func (s *Service) CreateOffboardingCase(ctx context.Context, input CreateOffboardingInput) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	employment, err := s.store.EmploymentByID(ctx, actor.TenantID, input.EmploymentID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if employment.Status == EmploymentTerminated {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("该用工关系已结束。")
	}
	if strings.TrimSpace(input.RequestedLastDay) == "" {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "requestedLastDay", Code: "REQUIRED", Message: "请填写申请离职日。"})
	}
	lastDay, err := parseDate(input.RequestedLastDay)
	if err != nil {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "requestedLastDay", Code: "INVALID_DATE", Message: "申请离职日需为 YYYY-MM-DD。"})
	}
	if lastDay.Before(employment.HiredOn) {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "requestedLastDay", Code: "MUST_BE_AFTER_HIRE", Message: "离职日不能早于入职日。"})
	}
	caseID, err := s.store.NewID()
	if err != nil {
		return LifecycleCaseView{}, apperr.Internal
	}
	checklistSnapshot, err := json.Marshal([]CaseChecklistItem{
		{Code: "handover", Label: "工作交接", Required: true},
		{Code: "assets_return", Label: "资产归还", Required: false},
		{Code: "account_disable", Label: "账号停用", Required: false},
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.Internal
	}
	caseRecord := OffboardingCase{
		TenantID:              actor.TenantID,
		ID:                    caseID,
		EmploymentID:          employment.ID,
		RequestedLastDay:      &lastDay,
		ChecklistSnapshotJSON: checklistSnapshot,
		Version:               1,
		Status:                CaseDraft,
	}
	if input.ReasonCode != "" {
		reasonCode := input.ReasonCode
		caseRecord.ReasonCode = &reasonCode
	}
	if strings.TrimSpace(input.Reason) != "" {
		encrypted, encryptErr := s.cipher.EncryptString(strings.TrimSpace(input.Reason))
		if encryptErr != nil {
			return LifecycleCaseView{}, apperr.Internal
		}
		caseRecord.ReasonCiphertext = encrypted
	}
	if createErr := s.store.CreateOffboardingCase(nil, caseRecord); createErr != nil {
		return LifecycleCaseView{}, apperr.From(createErr)
	}
	return s.GetOffboardingCase(ctx, caseID)
}

// UpdateOffboardingChecklist updates one checklist item with optimistic version checking.
func (s *Service) UpdateOffboardingChecklist(ctx context.Context, caseID uint64, code string, done bool, expectedVersion uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if code != "handover" && code != "assets_return" && code != "account_disable" {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_VALUE", Message: "清单项目不存在。"})
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		caseRecord, lockErr := s.store.LockOffboardingCase(tx, actor.TenantID, caseID)
		if lockErr != nil {
			return lockErr
		}
		if caseRecord.Version != expectedVersion {
			return apperr.VersionConflict
		}
		if caseRecord.Status != CaseApproved {
			return apperr.InvalidState.WithDetail("只有审批通过的离职办理可以更新清单。")
		}
		checklist := offboardingChecklist(caseRecord)
		for i := range checklist {
			if checklist[i].Code == code {
				checklist[i].Done = done
			}
		}
		snapshot, marshalErr := json.Marshal(checklist)
		if marshalErr != nil {
			return apperr.Internal
		}
		return s.store.UpdateOffboardingCase(tx, actor.TenantID, caseID, map[string]any{
			"checklist_snapshot_json": snapshot,
		})
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetOffboardingCase(ctx, caseID)
}

// GetOffboardingCase returns one exit case.
func (s *Service) GetOffboardingCase(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OffboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	return s.offboardingView(ctx, actor.TenantID, caseRecord)
}

func (s *Service) offboardingView(ctx context.Context, tenantID uint64, caseRecord OffboardingCase) (LifecycleCaseView, error) {
	employment, err := s.store.EmploymentByID(ctx, tenantID, caseRecord.EmploymentID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	employee, err := s.store.EmployeeByID(ctx, tenantID, employment.EmployeeID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	effectiveOn := ""
	if caseRecord.ConfirmedLastDay != nil {
		effectiveOn = formatDate(*caseRecord.ConfirmedLastDay)
	} else if caseRecord.RequestedLastDay != nil {
		effectiveOn = formatDate(*caseRecord.RequestedLastDay)
	}
	checklist := offboardingChecklist(caseRecord)
	missing := []string{}
	for _, item := range checklist {
		if item.Required && !item.Done {
			missing = append(missing, item.Label)
		}
	}
	view := LifecycleCaseView{
		CaseID:              ids.Encode(ids.Offboarding, caseRecord.ID),
		CaseType:            "offboarding",
		Status:              caseRecord.Status,
		EmploymentID:        ids.Encode(ids.Employment, employment.ID),
		EmployeeID:          ids.Encode(ids.Employee, employee.ID),
		EmployeeName:        employee.DisplayName,
		OwnerName:           employee.DisplayName,
		EffectiveOn:         effectiveOn,
		WorkflowInstanceID:  encodeInstanceRef(caseRecord.WorkflowInstanceID),
		WorkflowStartStatus: workflowStartStatus(caseRecord.Status, caseRecord.WorkflowInstanceID),
		MissingItems:        missing,
		Checklist:           checklist,
		SummaryFields: []SummaryField{
			{Label: "申请离职日", Value: effectiveOn},
			{Label: "离职原因", Value: reasonLabel(caseRecord.ReasonCode)},
		},
		UpdatedAt:      caseRecord.UpdatedAt,
		Version:        caseRecord.Version,
		AllowedActions: caseAllowedActions(caseRecord.Status),
	}
	if caseRecord.WorkflowStartErrorCode != nil {
		view.WorkflowStartErrorCode = *caseRecord.WorkflowStartErrorCode
	}
	return view, nil
}

func offboardingChecklist(caseRecord OffboardingCase) []CaseChecklistItem {
	checklist := []CaseChecklistItem{
		{Code: "handover", Label: "工作交接", Required: true},
		{Code: "assets_return", Label: "资产归还", Required: false},
		{Code: "account_disable", Label: "账号停用", Required: false},
	}
	if len(caseRecord.ChecklistSnapshotJSON) == 0 {
		if caseRecord.Status == CaseCompleted {
			for i := range checklist {
				checklist[i].Done = true
			}
		}
		return checklist
	}
	var saved []CaseChecklistItem
	if json.Unmarshal(caseRecord.ChecklistSnapshotJSON, &saved) != nil {
		return checklist
	}
	doneByCode := make(map[string]bool, len(saved))
	for _, item := range saved {
		doneByCode[item.Code] = item.Done
	}
	for i := range checklist {
		checklist[i].Done = doneByCode[checklist[i].Code]
	}
	return checklist
}

func reasonLabel(code *string) string {
	if code == nil {
		return ""
	}
	switch *code {
	case "voluntary":
		return "个人原因"
	case "contract_end":
		return "合同到期"
	case "involuntary":
		return "公司原因"
	default:
		return *code
	}
}

// UpdateOffboardingInput edits an exit draft.
type UpdateOffboardingInput struct {
	RequestedLastDay string
	ReasonCode       string
	Reason           *string
}

// UpdateOffboardingCase edits a draft exit case.
func (s *Service) UpdateOffboardingCase(ctx context.Context, caseID uint64, input UpdateOffboardingInput) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OffboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseDraft && caseRecord.Status != CaseRejected {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("只有草稿或被退回的离职办理可以修改。")
	}
	updates := map[string]any{}
	if strings.TrimSpace(input.RequestedLastDay) != "" {
		parsed, parseErr := parseDate(input.RequestedLastDay)
		if parseErr != nil {
			return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "requestedLastDay", Code: "INVALID_DATE", Message: "申请离职日需为 YYYY-MM-DD。"})
		}
		updates["requested_last_day"] = parsed
	}
	if input.ReasonCode != "" {
		updates["reason_code"] = input.ReasonCode
	}
	if input.Reason != nil {
		encrypted, encryptErr := s.cipher.EncryptString(strings.TrimSpace(*input.Reason))
		if encryptErr != nil {
			return LifecycleCaseView{}, apperr.Internal
		}
		updates["reason_ciphertext"] = encrypted
	}
	if len(updates) == 0 {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "body", Code: "NO_CHANGES", Message: "没有可更新的字段。"})
	}
	if updateErr := s.store.UpdateOffboardingCase(nil, actor.TenantID, caseID, updates); updateErr != nil {
		return LifecycleCaseView{}, apperr.From(updateErr)
	}
	return s.GetOffboardingCase(ctx, caseID)
}

// SubmitOffboardingCase submits the exit case for approval.
func (s *Service) SubmitOffboardingCase(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OffboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseDraft && caseRecord.Status != CaseRejected {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("当前状态不允许提交离职审批。")
	}
	if caseRecord.RequestedLastDay == nil {
		return LifecycleCaseView{}, apperr.Validation(apperr.FieldError{Field: "requestedLastDay", Code: "REQUIRED", Message: "请填写申请离职日。"})
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateOffboardingCase(tx, actor.TenantID, caseID, map[string]any{
			"status":                    CaseSubmitted,
			"workflow_start_error_code": nil,
		}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.submitLifecycleEvent(ctx, tx, SubjectOffboarding, caseID, caseRecord.EmploymentID, nil, EventOffboardingSubmitted); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "employee.offboarding.submit", "offboarding_case", caseID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetOffboardingCase(ctx, caseID)
}

// CompleteOffboardingCase terminates the employment.
func (s *Service) CompleteOffboardingCase(ctx context.Context, caseID uint64) (LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	caseRecord, err := s.store.OffboardingCaseByID(ctx, actor.TenantID, caseID)
	if err != nil {
		return LifecycleCaseView{}, err
	}
	if caseRecord.Status != CaseApproved {
		return LifecycleCaseView{}, apperr.InvalidState.WithDetail("离职审批通过后才能完成办理。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		caseRecord, lockErr := s.store.LockOffboardingCase(tx, actor.TenantID, caseID)
		if lockErr != nil {
			return lockErr
		}
		if caseRecord.Status != CaseApproved {
			return apperr.InvalidState.WithDetail("离职审批通过后才能完成办理。")
		}
		for _, item := range offboardingChecklist(caseRecord) {
			if item.Required && !item.Done {
				return apperr.InvalidState.WithDetail("请先完成必需的离职交接清单。")
			}
		}
		lastDay := s.now().UTC().Truncate(24 * time.Hour)
		if caseRecord.ConfirmedLastDay != nil {
			lastDay = *caseRecord.ConfirmedLastDay
		} else if caseRecord.RequestedLastDay != nil {
			lastDay = *caseRecord.RequestedLastDay
		}
		now := s.now().UTC()
		employment, lockErr := s.store.LockEmployment(tx, actor.TenantID, caseRecord.EmploymentID)
		if lockErr != nil {
			return lockErr
		}
		if updateErr := s.store.UpdateEmployment(tx, actor.TenantID, employment.ID, map[string]any{
			"status":                  EmploymentTerminated,
			"terminated_on":           lastDay,
			"termination_reason_code": caseRecord.ReasonCode,
		}); updateErr != nil {
			return updateErr
		}
		assignments, assignmentErr := s.store.AssignmentsForEmploymentTx(tx, actor.TenantID, employment.ID)
		if assignmentErr != nil {
			return assignmentErr
		}
		for _, assignment := range assignments {
			if assignment.ValidTo == nil || assignment.ValidTo.After(lastDay) {
				if closeErr := s.store.CloseAssignment(tx, actor.TenantID, assignment.ID, lastDay); closeErr != nil {
					return closeErr
				}
			}
		}
		eventID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		if eventErr := s.store.CreateEmploymentEvent(tx, EmploymentEvent{
			TenantID:          actor.TenantID,
			ID:                eventID,
			EmploymentID:      employment.ID,
			EventType:         "offboarded",
			EffectiveOn:       lastDay,
			ActorMembershipID: &actor.MembershipID,
		}); eventErr != nil {
			return eventErr
		}
		if updateErr := s.store.UpdateOffboardingCase(tx, actor.TenantID, caseID, map[string]any{
			"status":             CaseCompleted,
			"confirmed_last_day": lastDay,
			"completed_at":       now,
		}); updateErr != nil {
			return updateErr
		}
		employment.Status = EmploymentTerminated
		if eventErr := s.emitEmploymentEnded(tx, employment, lastDay); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "employee.offboarding.complete", "offboarding_case", caseID)
	})
	if err != nil {
		return LifecycleCaseView{}, apperr.From(err)
	}
	return s.GetOffboardingCase(ctx, caseID)
}

// ListOffboardingCases lists exit cases.
func (s *Service) ListOffboardingCases(ctx context.Context, status string, limit int) ([]LifecycleCaseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cases, err := s.store.OffboardingCases(ctx, actor.TenantID, status, limit)
	if err != nil {
		return nil, err
	}
	result := make([]LifecycleCaseView, 0, len(cases))
	for _, caseRecord := range cases {
		view, viewErr := s.offboardingView(ctx, actor.TenantID, caseRecord)
		if viewErr != nil {
			continue
		}
		result = append(result, view)
	}
	return result, nil
}

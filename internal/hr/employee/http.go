package employee

import (
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/paging"
)

// Handlers exposes employee and lifecycle use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds employee REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("employee service is required")
	}
	return &Handlers{service: service, authorizer: authorizer}, nil
}

// allows reports whether the caller holds a permission without writing a
// response, so handlers can accept one of several codes.
func (h *Handlers) allows(r *http.Request, code string) bool {
	return authz.Require(r.Context(), h.authorizer, code) == nil
}

func (h *Handlers) require(w http.ResponseWriter, r *http.Request, code string) bool {
	if err := authz.Require(r.Context(), h.authorizer, code); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	return true
}

func decodeBody[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var body T
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return body, false
	}
	return body, true
}

func pathID(w http.ResponseWriter, r *http.Request, param, prefix string) (uint64, bool) {
	value, err := ids.Decode(prefix, httpx.PathParam(r, param))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return 0, false
	}
	return value, true
}

func optionalID(raw, prefix string) (uint64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	return ids.Decode(prefix, raw)
}

func writePage(w http.ResponseWriter, items any, pageSize int, nextCursor string) {
	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"page":  map[string]any{"pageSize": pageSize, "nextCursor": next},
	})
}

// ---------------------------------------------------------------- directory and profiles

// ListEmployees handles GET /v1/tenants/{tenantId}/employees.
func (h *Handlers) ListEmployees(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.profile.read") {
		return
	}
	pageSize, cursor, err := paging.Parameters(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	offset, err := paging.Offset(cursor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	filter := DirectoryFilter{
		Keyword: r.URL.Query().Get("keyword"),
		Status:  r.URL.Query().Get("status"),
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("departmentId")); raw != "" {
		departmentID, decodeErr := ids.Decode(ids.Department, raw)
		if decodeErr != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("departmentId 格式不正确。"))
			return
		}
		filter.DepartmentID = departmentID
	}
	items, total, err := h.service.ListDirectory(r.Context(), filter, offset, pageSize)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writePage(w, items, pageSize, paging.NextCursor(offset, pageSize, total))
}

// SelfProfile handles GET /v1/tenants/{tenantId}/employees/self.
func (h *Handlers) SelfProfile(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.self.read") {
		return
	}
	view, err := h.service.SelfProfile(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// GetEmployee handles GET /v1/tenants/{tenantId}/employees/{employeeId}.
func (h *Handlers) GetEmployee(w http.ResponseWriter, r *http.Request) {
	employeeID, ok := pathID(w, r, "employeeId", ids.Employee)
	if !ok {
		return
	}
	selfID, isSelf := h.service.SelfEmployeeID(r.Context())
	permissionCode := "employee.profile.read"
	if isSelf && selfID == employeeID {
		permissionCode = "employee.self.read"
	}
	if !h.require(w, r, permissionCode) {
		return
	}
	var selectedEmploymentID uint64
	if raw := strings.TrimSpace(r.URL.Query().Get("employmentId")); raw != "" {
		decoded, err := ids.Decode(ids.Employment, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		selectedEmploymentID = decoded
	}
	view, err := h.service.GetProfile(r.Context(), employeeID, selectedEmploymentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

type createEmployeeRequest struct {
	DisplayName   string `json:"displayName"`
	PreferredName string `json:"preferredName"`
	WorkEmail     string `json:"workEmail"`
	Phone         string `json:"phone"`
	PersonalEmail string `json:"personalEmail"`
	NationalID    string `json:"nationalId"`
}

// CreateEmployee handles POST /v1/tenants/{tenantId}/employees.
func (h *Handlers) CreateEmployee(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.profile.write") {
		return
	}
	body, ok := decodeBody[createEmployeeRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateEmployee(r.Context(), CreateEmployeeInput{
		DisplayName: body.DisplayName, PreferredName: body.PreferredName, WorkEmail: body.WorkEmail,
		Phone: body.Phone, PersonalEmail: body.PersonalEmail, NationalID: body.NationalID,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updateEmployeeRequest struct {
	DisplayName   string  `json:"displayName"`
	PreferredName *string `json:"preferredName"`
	WorkEmail     *string `json:"workEmail"`
	Phone         *string `json:"phone"`
}

// UpdateEmployee handles PATCH /v1/tenants/{tenantId}/employees/{employeeId}.
func (h *Handlers) UpdateEmployee(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.profile.write") {
		return
	}
	employeeID, ok := pathID(w, r, "employeeId", ids.Employee)
	if !ok {
		return
	}
	version, present, err := httpx.IfMatch(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !present {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "If-Match", Code: "REQUIRED", Message: "更新员工档案必须携带 If-Match 版本。"}))
		return
	}
	body, ok := decodeBody[updateEmployeeRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateEmployee(r.Context(), employeeID, UpdateEmployeeInput{
		DisplayName: body.DisplayName, PreferredName: body.PreferredName,
		WorkEmail: body.WorkEmail, Phone: body.Phone, ExpectedVersion: version,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- employments

// ListEmployments handles GET /v1/tenants/{tenantId}/employments.
func (h *Handlers) ListEmployments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.profile.read") {
		return
	}
	pageSize, cursor, err := paging.Parameters(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	offset, err := paging.Offset(cursor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	employeeID, err := optionalID(r.URL.Query().Get("employeeId"), ids.Employee)
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employeeId 格式不正确。"))
		return
	}
	items, total, err := h.service.ListEmployments(r.Context(), employeeID, r.URL.Query().Get("status"), offset, pageSize)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writePage(w, items, pageSize, paging.NextCursor(offset, pageSize, total))
}

type createEmploymentRequest struct {
	EmployeeID          string `json:"employeeId"`
	LegalEntityID       string `json:"legalEntityId"`
	EmploymentNo        string `json:"employmentNo"`
	EmploymentType      string `json:"employmentType"`
	HiredOn             string `json:"hiredOn"`
	ProbationEndsOn     string `json:"probationEndsOn"`
	DepartmentID        string `json:"departmentId"`
	PositionID          string `json:"positionId"`
	JobLevelID          string `json:"jobLevelId"`
	ManagerEmploymentID string `json:"managerEmploymentId"`
}

// CreateEmployment handles POST /v1/tenants/{tenantId}/employments.
func (h *Handlers) CreateEmployment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	body, ok := decodeBody[createEmploymentRequest](w, r)
	if !ok {
		return
	}
	employeeID, err := ids.Decode(ids.Employee, body.EmployeeID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "employeeId", Code: "INVALID_ID", Message: "员工标识格式不正确。"}))
		return
	}
	entityID, err := ids.Decode(ids.LegalEntity, body.LegalEntityID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "legalEntityId", Code: "INVALID_ID", Message: "法人主体标识格式不正确。"}))
		return
	}
	departmentID, err := ids.Decode(ids.Department, body.DepartmentID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
		return
	}
	positionID, err := ids.Decode(ids.Position, body.PositionID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "positionId", Code: "INVALID_ID", Message: "岗位标识格式不正确。"}))
		return
	}
	jobLevelID, err := optionalID(body.JobLevelID, ids.JobLevel)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "jobLevelId", Code: "INVALID_ID", Message: "职级标识格式不正确。"}))
		return
	}
	managerEmploymentID, err := optionalID(body.ManagerEmploymentID, ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "INVALID_ID", Message: "上级用工关系标识格式不正确。"}))
		return
	}
	view, err := h.service.CreateEmployment(r.Context(), CreateEmploymentInput{
		EmployeeID: employeeID, LegalEntityID: entityID, EmploymentNo: body.EmploymentNo,
		EmploymentType: body.EmploymentType, HiredOn: body.HiredOn, ProbationEndsOn: body.ProbationEndsOn,
		DepartmentID: departmentID, PositionID: positionID, JobLevelID: jobLevelID,
		ManagerEmploymentID: managerEmploymentID,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetEmployment handles GET /v1/tenants/{tenantId}/employments/{employmentId}.
func (h *Handlers) GetEmployment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.profile.read") {
		return
	}
	employmentID, ok := pathID(w, r, "employmentId", ids.Employment)
	if !ok {
		return
	}
	view, err := h.service.GetEmployment(r.Context(), employmentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- onboarding

type createOnboardingRequest struct {
	EmployeeID          string                 `json:"employeeId"`
	NewEmployee         *createEmployeeRequest `json:"newEmployee"`
	LegalEntityID       string                 `json:"legalEntityId"`
	DepartmentID        string                 `json:"departmentId"`
	PositionID          string                 `json:"positionId"`
	JobLevelID          string                 `json:"jobLevelId"`
	ManagerEmploymentID string                 `json:"managerEmploymentId"`
	EmploymentNo        string                 `json:"employmentNo"`
	EmploymentType      string                 `json:"employmentType"`
	HiredOn             string                 `json:"hiredOn"`
	ProbationEndsOn     string                 `json:"probationEndsOn"`
	TargetStartOn       string                 `json:"targetStartOn"`
}

func decodeOrgRefs(w http.ResponseWriter, r *http.Request, entityRaw, departmentRaw, positionRaw string) (entityID, departmentID, positionID uint64, ok bool) {
	entityID, err := ids.Decode(ids.LegalEntity, entityRaw)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "legalEntityId", Code: "INVALID_ID", Message: "法人主体标识格式不正确。"}))
		return 0, 0, 0, false
	}
	departmentID, err = ids.Decode(ids.Department, departmentRaw)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
		return 0, 0, 0, false
	}
	positionID, err = ids.Decode(ids.Position, positionRaw)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "positionId", Code: "INVALID_ID", Message: "岗位标识格式不正确。"}))
		return 0, 0, 0, false
	}
	return entityID, departmentID, positionID, true
}

// ListOnboardingCases handles GET /v1/tenants/{tenantId}/onboarding-cases.
func (h *Handlers) ListOnboardingCases(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.read") {
		return
	}
	items, err := h.service.ListOnboardingCases(r.Context(), r.URL.Query().Get("status"), 200)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateOnboardingCase handles POST /v1/tenants/{tenantId}/onboarding-cases.
func (h *Handlers) CreateOnboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	body, ok := decodeBody[createOnboardingRequest](w, r)
	if !ok {
		return
	}
	entityID, departmentID, positionID, ok := decodeOrgRefs(w, r, body.LegalEntityID, body.DepartmentID, body.PositionID)
	if !ok {
		return
	}
	employeeID, err := optionalID(body.EmployeeID, ids.Employee)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "employeeId", Code: "INVALID_ID", Message: "员工标识格式不正确。"}))
		return
	}
	jobLevelID, err := optionalID(body.JobLevelID, ids.JobLevel)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "jobLevelId", Code: "INVALID_ID", Message: "职级标识格式不正确。"}))
		return
	}
	managerEmploymentID, err := optionalID(body.ManagerEmploymentID, ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "INVALID_ID", Message: "上级用工关系标识格式不正确。"}))
		return
	}
	input := CreateOnboardingInput{
		EmployeeID: employeeID, LegalEntityID: entityID, DepartmentID: departmentID, PositionID: positionID,
		JobLevelID: jobLevelID, ManagerEmploymentID: managerEmploymentID,
		EmploymentNo: body.EmploymentNo, EmploymentType: body.EmploymentType,
		HiredOn: body.HiredOn, ProbationEndsOn: body.ProbationEndsOn, TargetStartOn: body.TargetStartOn,
	}
	if body.NewEmployee != nil {
		input.NewEmployee = &CreateEmployeeInput{
			DisplayName: body.NewEmployee.DisplayName, PreferredName: body.NewEmployee.PreferredName,
			WorkEmail: body.NewEmployee.WorkEmail, Phone: body.NewEmployee.Phone,
			PersonalEmail: body.NewEmployee.PersonalEmail, NationalID: body.NewEmployee.NationalID,
		}
	}
	view, err := h.service.CreateOnboardingCase(r.Context(), input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetOnboardingCase handles GET /v1/tenants/{tenantId}/onboarding-cases/{caseId}.
func (h *Handlers) GetOnboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.read") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.OnboardingCase)
	if !ok {
		return
	}
	view, err := h.service.GetOnboardingCase(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateOnboardingRequest struct {
	TargetStartOn       string  `json:"targetStartOn"`
	EmploymentType      string  `json:"employmentType"`
	ProbationEndsOn     *string `json:"probationEndsOn"`
	DepartmentID        string  `json:"departmentId"`
	PositionID          string  `json:"positionId"`
	JobLevelID          string  `json:"jobLevelId"`
	ManagerEmploymentID string  `json:"managerEmploymentId"`
}

// UpdateOnboardingCase handles PATCH /v1/tenants/{tenantId}/onboarding-cases/{caseId}.
func (h *Handlers) UpdateOnboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.OnboardingCase)
	if !ok {
		return
	}
	body, ok := decodeBody[updateOnboardingRequest](w, r)
	if !ok {
		return
	}
	departmentID, err := optionalID(body.DepartmentID, ids.Department)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
		return
	}
	positionID, err := optionalID(body.PositionID, ids.Position)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "positionId", Code: "INVALID_ID", Message: "岗位标识格式不正确。"}))
		return
	}
	jobLevelID, err := optionalID(body.JobLevelID, ids.JobLevel)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "jobLevelId", Code: "INVALID_ID", Message: "职级标识格式不正确。"}))
		return
	}
	managerEmploymentID, err := optionalID(body.ManagerEmploymentID, ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "INVALID_ID", Message: "上级用工关系标识格式不正确。"}))
		return
	}
	view, err := h.service.UpdateOnboardingCase(r.Context(), caseID, UpdateOnboardingInput{
		TargetStartOn: body.TargetStartOn, EmploymentType: body.EmploymentType,
		ProbationEndsOn: body.ProbationEndsOn, DepartmentID: departmentID, PositionID: positionID,
		JobLevelID: jobLevelID, ManagerEmploymentID: managerEmploymentID,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// SubmitOnboardingCase handles POST .../onboarding-cases/{caseId}/actions/submit.
func (h *Handlers) SubmitOnboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.OnboardingCase)
	if !ok {
		return
	}
	view, err := h.service.SubmitOnboardingCase(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// CompleteOnboardingCase handles POST .../onboarding-cases/{caseId}/actions/complete.
func (h *Handlers) CompleteOnboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.OnboardingCase)
	if !ok {
		return
	}
	view, err := h.service.CompleteOnboardingCase(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// RetryOnboardingWorkflow handles POST .../onboarding-cases/{caseId}/actions/retry-workflow-start.
func (h *Handlers) RetryOnboardingWorkflow(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.start.recover") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.OnboardingCase)
	if !ok {
		return
	}
	view, err := h.service.RetryOnboardingWorkflow(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- probation

// ListProbationReviews handles GET /v1/tenants/{tenantId}/probation-reviews.
func (h *Handlers) ListProbationReviews(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.read") {
		return
	}
	items, err := h.service.ListProbationReviews(r.Context(), r.URL.Query().Get("status"), 200)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createProbationRequest struct {
	EmploymentID         string `json:"employmentId"`
	ReviewerMembershipID string `json:"reviewerMembershipId"`
	DueOn                string `json:"dueOn"`
	Evaluation           string `json:"evaluation"`
}

// CreateProbationReview handles POST /v1/tenants/{tenantId}/probation-reviews.
func (h *Handlers) CreateProbationReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	body, ok := decodeBody[createProbationRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, body.EmploymentID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "INVALID_ID", Message: "用工关系标识格式不正确。"}))
		return
	}
	reviewerID, err := optionalID(body.ReviewerMembershipID, ids.Membership)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "reviewerMembershipId", Code: "INVALID_ID", Message: "评价人标识格式不正确。"}))
		return
	}
	view, err := h.service.CreateProbationReview(r.Context(), CreateProbationInput{
		EmploymentID: employmentID, ReviewerMembershipID: reviewerID, DueOn: body.DueOn, Evaluation: body.Evaluation,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetProbationReview handles GET /v1/tenants/{tenantId}/probation-reviews/{reviewId}.
func (h *Handlers) GetProbationReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.read") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.Probation)
	if !ok {
		return
	}
	view, err := h.service.GetProbationReview(r.Context(), reviewID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateProbationRequest struct {
	DueOn        string  `json:"dueOn"`
	Evaluation   *string `json:"evaluation"`
	DecisionCode *string `json:"decisionCode"`
}

// UpdateProbationReview handles PATCH /v1/tenants/{tenantId}/probation-reviews/{reviewId}.
func (h *Handlers) UpdateProbationReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.Probation)
	if !ok {
		return
	}
	body, ok := decodeBody[updateProbationRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateProbationReview(r.Context(), reviewID, UpdateProbationReviewInput{
		DueOn: body.DueOn, Evaluation: body.Evaluation, DecisionCode: body.DecisionCode,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// SubmitProbationReview handles POST .../probation-reviews/{reviewId}/actions/submit.
func (h *Handlers) SubmitProbationReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.Probation)
	if !ok {
		return
	}
	view, err := h.service.SubmitProbationReview(r.Context(), reviewID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// CompleteProbationReview handles POST .../probation-reviews/{reviewId}/actions/complete.
func (h *Handlers) CompleteProbationReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.Probation)
	if !ok {
		return
	}
	view, err := h.service.CompleteProbationReview(r.Context(), reviewID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- offboarding

// ListOffboardingCases handles GET /v1/tenants/{tenantId}/offboarding-cases.
func (h *Handlers) ListOffboardingCases(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.read") {
		return
	}
	items, err := h.service.ListOffboardingCases(r.Context(), r.URL.Query().Get("status"), 200)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createOffboardingRequest struct {
	EmploymentID     string `json:"employmentId"`
	RequestedLastDay string `json:"requestedLastDay"`
	ReasonCode       string `json:"reasonCode"`
	Reason           string `json:"reason"`
}

// CreateOffboardingCase handles POST /v1/tenants/{tenantId}/offboarding-cases.
func (h *Handlers) CreateOffboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	body, ok := decodeBody[createOffboardingRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, body.EmploymentID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "INVALID_ID", Message: "用工关系标识格式不正确。"}))
		return
	}
	view, err := h.service.CreateOffboardingCase(r.Context(), CreateOffboardingInput{
		EmploymentID: employmentID, RequestedLastDay: body.RequestedLastDay,
		ReasonCode: body.ReasonCode, Reason: body.Reason,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetOffboardingCase handles GET /v1/tenants/{tenantId}/offboarding-cases/{caseId}.
func (h *Handlers) GetOffboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.read") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.Offboarding)
	if !ok {
		return
	}
	view, err := h.service.GetOffboardingCase(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateOffboardingChecklistRequest struct {
	Code string `json:"code"`
	Done bool   `json:"done"`
}

// UpdateOffboardingChecklist handles PATCH /v1/tenants/{tenantId}/offboarding-cases/{caseId}/checklist.
func (h *Handlers) UpdateOffboardingChecklist(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.Offboarding)
	if !ok {
		return
	}
	version, present, err := httpx.IfMatch(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !present {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "If-Match", Code: "REQUIRED", Message: "更新离职清单必须携带 If-Match 版本。"}))
		return
	}
	body, ok := decodeBody[updateOffboardingChecklistRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateOffboardingChecklist(r.Context(), caseID, body.Code, body.Done, version)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateOffboardingRequest struct {
	RequestedLastDay string  `json:"requestedLastDay"`
	ReasonCode       string  `json:"reasonCode"`
	Reason           *string `json:"reason"`
}

// UpdateOffboardingCase handles PATCH /v1/tenants/{tenantId}/offboarding-cases/{caseId}.
func (h *Handlers) UpdateOffboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.Offboarding)
	if !ok {
		return
	}
	body, ok := decodeBody[updateOffboardingRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateOffboardingCase(r.Context(), caseID, UpdateOffboardingInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// SubmitOffboardingCase handles POST .../offboarding-cases/{caseId}/actions/submit.
func (h *Handlers) SubmitOffboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.Offboarding)
	if !ok {
		return
	}
	view, err := h.service.SubmitOffboardingCase(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// CompleteOffboardingCase handles POST .../offboarding-cases/{caseId}/actions/complete.
func (h *Handlers) CompleteOffboardingCase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	caseID, ok := pathID(w, r, "caseId", ids.Offboarding)
	if !ok {
		return
	}
	view, err := h.service.CompleteOffboardingCase(r.Context(), caseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type requestCertificateRequest struct {
	EmploymentID    string `json:"employmentId"`
	CertificateType string `json:"certificateType"`
	Purpose         string `json:"purpose"`
}

// RequestCertificate handles POST /v1/tenants/{tenantId}/certificate-requests.
func (h *Handlers) RequestCertificate(w http.ResponseWriter, r *http.Request) {
	// Employees submit for themselves (employee.self.read); operators submitting
	// on behalf of an employee need the document permission. Probe without writing
	// a response so a held second permission is not masked by a failed first one.
	if !h.allows(r, "employee.self.read") && !h.allows(r, "employee.document.read") {
		h.require(w, r, "employee.self.read")
		return
	}
	body, ok := decodeBody[requestCertificateRequest](w, r)
	if !ok {
		return
	}
	employmentID := uint64(0)
	if trimmed := strings.TrimSpace(body.EmploymentID); trimmed != "" {
		decoded, err := ids.Decode(ids.Employment, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		employmentID = decoded
	}
	view, err := h.service.RequestCertificate(r.Context(), RequestCertificateInput{
		EmploymentID: employmentID, CertificateType: body.CertificateType, Purpose: body.Purpose,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListCertificates handles GET /v1/tenants/{tenantId}/certificate-requests.
func (h *Handlers) ListCertificates(w http.ResponseWriter, r *http.Request) {
	if !h.allows(r, "employee.self.read") && !h.allows(r, "employee.document.read") {
		h.require(w, r, "employee.self.read")
		return
	}
	// Operators with employee.document.read see every request in scope; others see
	// only their own submissions.
	allVisible := authz.Require(r.Context(), h.authorizer, "employee.document.read") == nil
	items, err := h.service.ListCertificates(r.Context(), r.URL.Query().Get("status"), allVisible)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type issueCertificateRequest struct {
	ValidFrom string `json:"validFrom"`
	ValidTo   string `json:"validTo"`
}

// IssueCertificate handles
// POST /v1/tenants/{tenantId}/certificate-requests/{requestId}/actions/issue.
func (h *Handlers) IssueCertificate(w http.ResponseWriter, r *http.Request) {
	// Issuing a certificate is a write operation on employee records; viewing
	// documents must not imply the ability to issue them.
	if !h.require(w, r, "employee.document.write") {
		return
	}
	requestID, ok := pathID(w, r, "requestId", ids.CertificateRequest)
	if !ok {
		return
	}
	body, ok := decodeBody[issueCertificateRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.IssueCertificate(r.Context(), requestID, IssueCertificateInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type rejectCertificateRequest struct {
	Reason string `json:"reason"`
}

// RejectCertificate handles
// POST /v1/tenants/{tenantId}/certificate-requests/{requestId}/actions/reject.
func (h *Handlers) RejectCertificate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.document.write") {
		return
	}
	requestID, ok := pathID(w, r, "requestId", ids.CertificateRequest)
	if !ok {
		return
	}
	body, ok := decodeBody[rejectCertificateRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.RejectCertificate(r.Context(), requestID, body.Reason)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ExportEmployees handles GET /v1/tenants/{tenantId}/employees/export.
// The response is a UTF-8 CSV attachment; the service audits the extraction so
// bulk reads of personal data can be reviewed afterwards.
func (h *Handlers) ExportEmployees(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.profile.read") {
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"employees.csv\"")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := h.service.ExportEmployees(r.Context(), w); err != nil {
		// The body has started streaming, so the failure cannot be reported.
		return
	}
}

// ---------------------------------------------------------------- assignment

type changeAssignmentRequest struct {
	DepartmentID        string `json:"departmentId"`
	PositionID          string `json:"positionId"`
	JobLevelID          string `json:"jobLevelId"`
	ManagerEmploymentID string `json:"managerEmploymentId"`
	EffectiveFrom       string `json:"effectiveFrom"`
	ChangeReasonCode    string `json:"changeReasonCode"`
	Reason              string `json:"reason"`
}

// ChangeAssignment handles POST /v1/tenants/{tenantId}/employments/{employmentId}/assignments.
func (h *Handlers) ChangeAssignment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.lifecycle.manage") {
		return
	}
	employmentID, ok := pathID(w, r, "employmentId", ids.Employment)
	if !ok {
		return
	}
	body, ok := decodeBody[changeAssignmentRequest](w, r)
	if !ok {
		return
	}
	input := AssignmentChangeInput{
		EffectiveFrom:    strings.TrimSpace(body.EffectiveFrom),
		ChangeReasonCode: strings.TrimSpace(body.ChangeReasonCode),
		Reason:           strings.TrimSpace(body.Reason),
	}
	if raw := strings.TrimSpace(body.DepartmentID); raw != "" {
		decoded, decodeErr := ids.Decode(ids.Department, raw)
		if decodeErr != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
			return
		}
		input.DepartmentID = decoded
	}
	if raw := strings.TrimSpace(body.PositionID); raw != "" {
		decoded, decodeErr := ids.Decode(ids.Position, raw)
		if decodeErr != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "positionId", Code: "INVALID_ID", Message: "岗位标识格式不正确。"}))
			return
		}
		input.PositionID = decoded
	}
	if raw := strings.TrimSpace(body.JobLevelID); raw != "" {
		decoded, decodeErr := ids.Decode(ids.JobLevel, raw)
		if decodeErr != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "jobLevelId", Code: "INVALID_ID", Message: "职级标识格式不正确。"}))
			return
		}
		input.JobLevelID = decoded
	}
	if raw := strings.TrimSpace(body.ManagerEmploymentID); raw != "" {
		decoded, decodeErr := ids.Decode(ids.Employment, raw)
		if decodeErr != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "INVALID_ID", Message: "上级用工关系标识格式不正确。"}))
			return
		}
		input.ManagerEmploymentID = decoded
	}
	view, err := h.service.ChangeAssignment(r.Context(), employmentID, input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

package attendance

import (
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes attendance use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds attendance REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("attendance service is required")
	}
	return &Handlers{service: service, authorizer: authorizer}, nil
}

func (h *Handlers) require(w http.ResponseWriter, r *http.Request, code string) bool {
	if err := authz.Require(r.Context(), h.authorizer, code); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	return true
}

func (h *Handlers) allows(r *http.Request, code string) bool {
	return authz.Require(r.Context(), h.authorizer, code) == nil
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

// requestMeta reads the idempotency key and If-Match precondition.
func requestMeta(r *http.Request) (RequestMeta, error) {
	meta := RequestMeta{IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key"))}
	version, present, err := httpx.IfMatch(r)
	if err != nil {
		return meta, err
	}
	if present {
		meta.IfMatch = version
	}
	return meta, nil
}

// ---------------------------------------------------------------- leave types

// ListLeaveTypes handles GET /v1/tenants/{tenantId}/leave-types.
func (h *Handlers) ListLeaveTypes(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.leave_type.read") {
		return
	}
	includeInactive := r.URL.Query().Get("includeInactive") == "true"
	items, err := h.service.ListLeaveTypes(r.Context(), includeInactive)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createLeaveTypeRequest struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	UnitCode string `json:"unitCode"`
	Paid     *bool  `json:"paid"`
}

// CreateLeaveType handles POST /v1/tenants/{tenantId}/leave-types.
func (h *Handlers) CreateLeaveType(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.leave_type.write") {
		return
	}
	body, ok := decodeBody[createLeaveTypeRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateLeaveType(r.Context(), CreateLeaveTypeInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updateLeaveTypeRequest struct {
	Name   *string `json:"name"`
	Status *string `json:"status"`
	Paid   *bool   `json:"paid"`
}

// UpdateLeaveType handles PATCH /v1/tenants/{tenantId}/leave-types/{leaveTypeId}.
func (h *Handlers) UpdateLeaveType(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.leave_type.write") {
		return
	}
	leaveTypeID, ok := pathID(w, r, "leaveTypeId", ids.LeaveType)
	if !ok {
		return
	}
	body, ok := decodeBody[updateLeaveTypeRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateLeaveType(r.Context(), leaveTypeID, UpdateLeaveTypeInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- policies

// ListPolicies handles GET /v1/tenants/{tenantId}/attendance/policies.
func (h *Handlers) ListPolicies(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.policy.read") {
		return
	}
	items, err := h.service.ListPolicies(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type publishPolicyVersionRequest struct {
	Rules         PolicyRules `json:"rules"`
	EffectiveFrom string      `json:"effectiveFrom"`
}

// PublishPolicyVersion handles
// POST /v1/tenants/{tenantId}/attendance/policies/{policyId}/versions.
func (h *Handlers) PublishPolicyVersion(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.policy.write") {
		return
	}
	policyID, ok := pathID(w, r, "policyId", ids.Reference)
	if !ok {
		return
	}
	body, ok := decodeBody[publishPolicyVersionRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.PublishPolicyVersion(r.Context(), policyID, PublishPolicyVersionInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ---------------------------------------------------------------- accounts

// ListAccounts handles GET /v1/tenants/{tenantId}/leave-accounts.
func (h *Handlers) ListAccounts(w http.ResponseWriter, r *http.Request) {
	canReadAll := h.allows(r, "attendance.leave.read")
	if !canReadAll {
		if !h.require(w, r, "attendance.leave.read_self") {
			return
		}
	}
	employmentID, err := optionalID(r.URL.Query().Get("employmentId"), ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	items, listErr := h.service.ListAccounts(r.Context(), employmentID, canReadAll)
	if listErr != nil {
		httpx.WriteError(w, r, listErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type grantLeaveRequest struct {
	EmploymentID   string `json:"employmentId"`
	LeaveTypeCode  string `json:"leaveTypeCode"`
	GrantedMinutes int64  `json:"grantedMinutes"`
	PeriodStart    string `json:"periodStart"`
	PeriodEnd      string `json:"periodEnd"`
}

// GrantLeave handles POST /v1/tenants/{tenantId}/leave-accounts.
func (h *Handlers) GrantLeave(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.leave.balance.manage") {
		return
	}
	body, ok := decodeBody[grantLeaveRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.EmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, grantErr := h.service.GrantLeave(r.Context(), GrantLeaveInput{
		EmploymentID:   employmentID,
		LeaveTypeCode:  body.LeaveTypeCode,
		GrantedMinutes: body.GrantedMinutes,
		PeriodStart:    body.PeriodStart,
		PeriodEnd:      body.PeriodEnd,
	})
	if grantErr != nil {
		httpx.WriteError(w, r, grantErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// Ledger handles GET /v1/tenants/{tenantId}/leave-accounts/{accountId}/ledger.
func (h *Handlers) Ledger(w http.ResponseWriter, r *http.Request) {
	canReadAll := h.allows(r, "attendance.leave.read")
	if !canReadAll {
		if !h.require(w, r, "attendance.leave.read_self") {
			return
		}
	}
	accountID, ok := pathID(w, r, "accountId", ids.LeaveAccount)
	if !ok {
		return
	}
	items, err := h.service.Ledger(r.Context(), accountID, canReadAll)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---------------------------------------------------------------- applications

type previewLeaveRequest struct {
	EmploymentID  string `json:"employmentId"`
	LeaveTypeCode string `json:"leaveTypeCode"`
	StartAt       string `json:"startAt"`
	EndAt         string `json:"endAt"`
}

// Preview handles POST /v1/tenants/{tenantId}/leave-applications:preview.
func (h *Handlers) Preview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.leave.create_self") {
		return
	}
	body, ok := decodeBody[previewLeaveRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := optionalID(body.EmploymentID, ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, previewErr := h.service.PreviewLeave(r.Context(), LeavePreviewInput{
		EmploymentID:  employmentID,
		LeaveTypeCode: body.LeaveTypeCode,
		StartsAt:      body.StartAt,
		EndsAt:        body.EndAt,
	})
	if previewErr != nil {
		httpx.WriteError(w, r, previewErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type submitLeaveRequest struct {
	EmploymentID           string `json:"employmentId"`
	LeaveTypeCode          string `json:"leaveTypeCode"`
	StartAt                string `json:"startAt"`
	EndAt                  string `json:"endAt"`
	Reason                 string `json:"reason"`
	ExpectedBalanceVersion string `json:"expectedBalanceVersion"`
	ExpectedPolicyVersion  string `json:"expectedPolicyVersion"`
}

// Submit handles POST /v1/tenants/{tenantId}/leave-applications.
func (h *Handlers) Submit(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.leave.create_self") {
		return
	}
	meta, metaErr := requestMeta(r)
	if metaErr != nil {
		httpx.WriteError(w, r, metaErr)
		return
	}
	body, ok := decodeBody[submitLeaveRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := optionalID(body.EmploymentID, ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, submitErr := h.service.SubmitLeave(r.Context(), SubmitLeaveInput{
		EmploymentID:           employmentID,
		LeaveTypeCode:          body.LeaveTypeCode,
		StartsAt:               body.StartAt,
		EndsAt:                 body.EndAt,
		Reason:                 body.Reason,
		ExpectedBalanceVersion: body.ExpectedBalanceVersion,
		ExpectedPolicyVersion:  body.ExpectedPolicyVersion,
	}, meta)
	if submitErr != nil {
		httpx.WriteError(w, r, submitErr)
		return
	}
	w.Header().Set("Location", "/v1/tenants/"+httpx.PathParam(r, "tenantId")+"/leave-applications/"+view.ApplicationID)
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetApplication handles GET
// /v1/tenants/{tenantId}/leave-applications/{applicationId}.
func (h *Handlers) GetApplication(w http.ResponseWriter, r *http.Request) {
	canReadAll := h.allows(r, "attendance.leave.read")
	if !canReadAll {
		if !h.require(w, r, "attendance.leave.read_self") {
			return
		}
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.LeaveApp)
	if !ok {
		return
	}
	view, err := h.service.GetApplication(r.Context(), applicationID, canReadAll)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListApplications handles GET /v1/tenants/{tenantId}/leave-applications.
func (h *Handlers) ListApplications(w http.ResponseWriter, r *http.Request) {
	canReadAll := h.allows(r, "attendance.leave.read")
	if !canReadAll {
		if !h.require(w, r, "attendance.leave.read_self") {
			return
		}
	}
	employmentID, err := optionalID(r.URL.Query().Get("employmentId"), ids.Employment)
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	items, listErr := h.service.ListApplications(
		r.Context(),
		r.URL.Query().Get("status"),
		employmentID,
		r.URL.Query().Get("from"),
		r.URL.Query().Get("to"),
		50,
		canReadAll,
	)
	if listErr != nil {
		httpx.WriteError(w, r, listErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Withdraw handles POST
// /v1/tenants/{tenantId}/leave-applications/{applicationId}/actions/withdraw.
func (h *Handlers) Withdraw(w http.ResponseWriter, r *http.Request) {
	applicationID, ok := pathID(w, r, "applicationId", ids.LeaveApp)
	if !ok {
		return
	}
	meta, metaErr := requestMeta(r)
	if metaErr != nil {
		httpx.WriteError(w, r, metaErr)
		return
	}
	view, err := h.service.WithdrawLeave(r.Context(), applicationID, meta)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// RetryWorkflow handles POST
// /v1/tenants/{tenantId}/leave-applications/{applicationId}/actions/retry-workflow-start.
func (h *Handlers) RetryWorkflow(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.start.recover") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.LeaveApp)
	if !ok {
		return
	}
	view, err := h.service.RetryLeaveWorkflow(r.Context(), applicationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListRecords handles GET /v1/tenants/{tenantId}/attendance/records.
func (h *Handlers) ListRecords(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.record.read") {
		return
	}
	query := r.URL.Query()
	employmentID := uint64(0)
	if raw := strings.TrimSpace(query.Get("employmentId")); raw != "" {
		decoded, err := ids.Decode(ids.Employment, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		employmentID = decoded
	}
	limit, limitErr := httpx.QueryLimit(r, 50)
	if limitErr != nil {
		httpx.WriteError(w, r, limitErr)
		return
	}
	items, err := h.service.ListPunches(r.Context(), employmentID, query.Get("from"), query.Get("to"), limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type submitOvertimeRequest struct {
	EmploymentID     string `json:"employmentId"`
	StartsAt         string `json:"startsAt"`
	EndsAt           string `json:"endsAt"`
	CompensationType string `json:"compensationType"`
	Reason           string `json:"reason"`
}

// SubmitOvertime handles POST /v1/tenants/{tenantId}/overtime-applications.
func (h *Handlers) SubmitOvertime(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.overtime.create_self") {
		return
	}
	body, ok := decodeBody[submitOvertimeRequest](w, r)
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
	meta := RequestMeta{IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key"))}
	view, err := h.service.SubmitOvertime(r.Context(), SubmitOvertimeInput{
		EmploymentID: employmentID, StartsAt: body.StartsAt, EndsAt: body.EndsAt,
		CompensationType: body.CompensationType, Reason: body.Reason,
	}, meta)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListOvertime handles GET /v1/tenants/{tenantId}/overtime-applications.
func (h *Handlers) ListOvertime(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.overtime.read") {
		return
	}
	items, err := h.service.ListOvertime(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetOvertime handles GET /v1/tenants/{tenantId}/overtime-applications/{applicationId}.
func (h *Handlers) GetOvertime(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.overtime.read") {
		return
	}
	applicationID, err := ids.Decode(ids.Overtime, httpx.PathParam(r, "applicationId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	view, err := h.service.GetOvertime(r.Context(), applicationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type submitBusinessTripRequest struct {
	EmploymentID string `json:"employmentId"`
	Destination  string `json:"destination"`
	StartsAt     string `json:"startsAt"`
	EndsAt       string `json:"endsAt"`
	Purpose      string `json:"purpose"`
}

// SubmitBusinessTrip handles POST /v1/tenants/{tenantId}/business-trip-applications.
func (h *Handlers) SubmitBusinessTrip(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.trip.create_self") {
		return
	}
	body, ok := decodeBody[submitBusinessTripRequest](w, r)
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
	meta := RequestMeta{IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key"))}
	view, err := h.service.SubmitBusinessTrip(r.Context(), SubmitBusinessTripInput{
		EmploymentID: employmentID, Destination: body.Destination,
		StartsAt: body.StartsAt, EndsAt: body.EndsAt, Purpose: body.Purpose,
	}, meta)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListBusinessTrips handles GET /v1/tenants/{tenantId}/business-trip-applications.
func (h *Handlers) ListBusinessTrips(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.trip.read") {
		return
	}
	items, err := h.service.ListBusinessTrips(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetBusinessTrip handles GET /v1/tenants/{tenantId}/business-trip-applications/{applicationId}.
func (h *Handlers) GetBusinessTrip(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.trip.read") {
		return
	}
	applicationID, err := ids.Decode(ids.BusinessTrip, httpx.PathParam(r, "applicationId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	view, err := h.service.GetBusinessTrip(r.Context(), applicationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type submitAdjustmentRequest struct {
	EmploymentID    string `json:"employmentId"`
	OriginalPunchID string `json:"originalPunchId"`
	PunchType       string `json:"punchType"`
	PunchAt         string `json:"punchAt"`
	Reason          string `json:"reason"`
}

// SubmitAdjustment handles POST /v1/tenants/{tenantId}/attendance-adjustments.
func (h *Handlers) SubmitAdjustment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.adjustment.create_self") {
		return
	}
	body, ok := decodeBody[submitAdjustmentRequest](w, r)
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
	originalPunchID := uint64(0)
	if trimmed := strings.TrimSpace(body.OriginalPunchID); trimmed != "" {
		decoded, err := ids.Decode(ids.AttendancePunch, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("originalPunchId 格式不正确。"))
			return
		}
		originalPunchID = decoded
	}
	meta := RequestMeta{IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key"))}
	view, err := h.service.SubmitAdjustment(r.Context(), SubmitAdjustmentInput{
		EmploymentID: employmentID, OriginalPunchID: originalPunchID,
		PunchType: body.PunchType, PunchAt: body.PunchAt, Reason: body.Reason,
	}, meta)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListAdjustments handles GET /v1/tenants/{tenantId}/attendance-adjustments.
func (h *Handlers) ListAdjustments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.adjustment.read") {
		return
	}
	items, err := h.service.ListAdjustments(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetAdjustment handles GET /v1/tenants/{tenantId}/attendance-adjustments/{adjustmentId}.
func (h *Handlers) GetAdjustment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.adjustment.read") {
		return
	}
	adjustmentID, err := ids.Decode(ids.Adjustment, httpx.PathParam(r, "adjustmentId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	view, err := h.service.GetAdjustment(r.Context(), adjustmentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type createShiftRequest struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	StartLocalTime string `json:"startLocalTime"`
	EndLocalTime   string `json:"endLocalTime"`
	BreakMinutes   uint16 `json:"breakMinutes"`
	Timezone       string `json:"timezone"`
}

// CreateShift handles POST /v1/tenants/{tenantId}/shifts.
func (h *Handlers) CreateShift(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.shift.write") {
		return
	}
	body, ok := decodeBody[createShiftRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateShift(r.Context(), CreateShiftInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListShifts handles GET /v1/tenants/{tenantId}/shifts.
func (h *Handlers) ListShifts(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.shift.read") {
		return
	}
	items, err := h.service.ListShifts(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type assignSchedulesRequest struct {
	ShiftID       string   `json:"shiftId"`
	EmploymentIDs []string `json:"employmentIds"`
	FromDate      string   `json:"fromDate"`
	ToDate        string   `json:"toDate"`
}

// AssignSchedules handles POST /v1/tenants/{tenantId}/shift-schedules.
func (h *Handlers) AssignSchedules(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.schedule.write") {
		return
	}
	body, ok := decodeBody[assignSchedulesRequest](w, r)
	if !ok {
		return
	}
	shiftID, err := ids.Decode(ids.Shift, strings.TrimSpace(body.ShiftID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("shiftId 格式不正确。"))
		return
	}
	employmentIDs := make([]uint64, 0, len(body.EmploymentIDs))
	for _, encoded := range body.EmploymentIDs {
		decoded, decodeErr := ids.Decode(ids.Employment, strings.TrimSpace(encoded))
		if decodeErr != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentIds 含格式不正确的标识。"))
			return
		}
		employmentIDs = append(employmentIDs, decoded)
	}
	views, err := h.service.AssignSchedules(r.Context(), AssignSchedulesInput{
		ShiftID: shiftID, EmploymentIDs: employmentIDs, FromDate: body.FromDate, ToDate: body.ToDate,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"items": views})
}

// ListSchedules handles GET /v1/tenants/{tenantId}/shift-schedules.
func (h *Handlers) ListSchedules(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.schedule.read") {
		return
	}
	employmentID := uint64(0)
	if trimmed := strings.TrimSpace(r.URL.Query().Get("employmentId")); trimmed != "" {
		decoded, err := ids.Decode(ids.Employment, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		employmentID = decoded
	}
	items, err := h.service.ListSchedules(r.Context(), employmentID, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type calculateDailyRequest struct {
	EmploymentID string `json:"employmentId"`
	WorkDate     string `json:"workDate"`
}

// CalculateDaily handles POST /v1/tenants/{tenantId}/attendance/daily-results:calculate.
func (h *Handlers) CalculateDaily(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.record.read") {
		return
	}
	body, ok := decodeBody[calculateDailyRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.EmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, err := h.service.CalculateDaily(r.Context(), CalculateDailyInput{EmploymentID: employmentID, WorkDate: body.WorkDate})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListDailyResults handles GET /v1/tenants/{tenantId}/attendance/daily-results.
func (h *Handlers) ListDailyResults(w http.ResponseWriter, r *http.Request) {
	canReadAll := h.allows(r, "attendance.record.read")
	if !canReadAll && !h.allows(r, "attendance.record.read_self") {
		// 两者都没有:走统一拒绝路径,保证错误码稳定。
		h.require(w, r, "attendance.record.read")
		return
	}
	employmentID := uint64(0)
	if trimmed := strings.TrimSpace(r.URL.Query().Get("employmentId")); trimmed != "" {
		decoded, err := ids.Decode(ids.Employment, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		employmentID = decoded
	}
	if !canReadAll {
		// 仅有本人权限:强制收敛到调用者本人的用工关系,避免越权读取同事考勤。
		selfID, err := h.service.ResolveSelfEmployment(r.Context(), employmentID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		employmentID = selfID
	}
	items, err := h.service.ListDailyResults(r.Context(), employmentID, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type calculateMonthlyRequest struct {
	Year  int `json:"year"`
	Month int `json:"month"`
}

// CalculateMonthly handles POST /v1/tenants/{tenantId}/attendance/monthly-summaries:calculate.
func (h *Handlers) CalculateMonthly(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.record.read") {
		return
	}
	body, ok := decodeBody[calculateMonthlyRequest](w, r)
	if !ok {
		return
	}
	items, err := h.service.CalculateMonthly(r.Context(), CalculateMonthlyInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"items": items})
}

// ListMonthlySummaries handles GET /v1/tenants/{tenantId}/attendance/monthly-summaries.
func (h *Handlers) ListMonthlySummaries(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.record.read") {
		return
	}
	year, yearErr := strconv.Atoi(r.URL.Query().Get("year"))
	month, monthErr := strconv.Atoi(r.URL.Query().Get("month"))
	if yearErr != nil || monthErr != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("year 与 month 必须为整数。"))
		return
	}
	items, err := h.service.ListMonthlySummaries(r.Context(), year, month)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createPunchRequest struct {
	EmploymentID string `json:"employmentId"`
	PunchType    string `json:"punchType"`
	PunchedAt    string `json:"punchedAt"`
	Timezone     string `json:"timezone"`
	Location     string `json:"location"`
}

// CreatePunch handles POST /v1/tenants/{tenantId}/attendance/punches.
func (h *Handlers) CreatePunch(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "attendance.punch.create_self") {
		return
	}
	body, ok := decodeBody[createPunchRequest](w, r)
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
	meta := RequestMeta{IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key"))}
	view, err := h.service.CreatePunch(r.Context(), CreatePunchInput{
		EmploymentID: employmentID, PunchType: body.PunchType, PunchedAt: body.PunchedAt,
		Timezone: body.Timezone, Location: body.Location,
	}, meta)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

package payroll

import (
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes payroll use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds payroll REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("payroll service is required")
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

// ListStructures handles GET /v1/tenants/{tenantId}/payroll/pay-structures.
func (h *Handlers) ListStructures(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	items, err := h.service.ListStructures(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createStructureRequest struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	EffectiveFrom string `json:"effectiveFrom"`
}

// CreateStructure handles POST /v1/tenants/{tenantId}/payroll/pay-structures.
func (h *Handlers) CreateStructure(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	body, ok := decodeBody[createStructureRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateStructure(r.Context(), CreateStructureInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ActivateStructure handles
// POST /v1/tenants/{tenantId}/payroll/pay-structures/{structureId}/actions/activate.
func (h *Handlers) ActivateStructure(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	structureID, ok := pathID(w, r, "structureId", ids.PayStructure)
	if !ok {
		return
	}
	view, err := h.service.ActivateStructure(r.Context(), structureID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type compensationComponentRequest struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Amount string `json:"amount"`
}

type createCompensationRequest struct {
	EmploymentID string                         `json:"employmentId"`
	StructureID  string                         `json:"structureId"`
	Components   []compensationComponentRequest `json:"components"`
	Currency     string                         `json:"currency"`
	ValidFrom    string                         `json:"validFrom"`
	ChangeReason string                         `json:"changeReason"`
}

// ListCompensation handles GET /v1/tenants/{tenantId}/payroll/compensation-records.
func (h *Handlers) ListCompensation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(r.URL.Query().Get("employmentId")))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	items, listErr := h.service.ListCompensation(r.Context(), employmentID)
	if listErr != nil {
		httpx.WriteError(w, r, listErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateCompensation handles POST /v1/tenants/{tenantId}/payroll/compensation-records.
func (h *Handlers) CreateCompensation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	body, ok := decodeBody[createCompensationRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.EmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "INVALID_ID", Message: "用工关系标识格式不正确。"}))
		return
	}
	structureID, err := ids.Decode(ids.PayStructure, strings.TrimSpace(body.StructureID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "structureId", Code: "INVALID_ID", Message: "薪酬结构标识格式不正确。"}))
		return
	}
	components := make([]CompensationComponent, 0, len(body.Components))
	for _, component := range body.Components {
		components = append(components, CompensationComponent(component))
	}
	view, createErr := h.service.CreateCompensation(r.Context(), CreateCompensationInput{
		EmploymentID: employmentID,
		StructureID:  structureID,
		Components:   components,
		Currency:     body.Currency,
		ValidFrom:    body.ValidFrom,
		ChangeReason: body.ChangeReason,
	})
	if createErr != nil {
		httpx.WriteError(w, r, createErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListPeriods handles GET /v1/tenants/{tenantId}/payroll/periods.
func (h *Handlers) ListPeriods(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	items, err := h.service.ListPeriods(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createPeriodRequest struct {
	Year  int `json:"year"`
	Month int `json:"month"`
}

// CreatePeriod handles POST /v1/tenants/{tenantId}/payroll/periods.
func (h *Handlers) CreatePeriod(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	body, ok := decodeBody[createPeriodRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreatePeriod(r.Context(), CreatePeriodInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// RunCalculation handles
// POST /v1/tenants/{tenantId}/payroll/periods/{periodId}/actions/run.
func (h *Handlers) RunCalculation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	periodID, ok := pathID(w, r, "periodId", ids.PayrollPeriod)
	if !ok {
		return
	}
	view, err := h.service.RunCalculation(r.Context(), RunCalculationInput{PeriodID: periodID})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetRun handles GET /v1/tenants/{tenantId}/payroll/runs/{runId}.
func (h *Handlers) GetRun(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	runID, ok := pathID(w, r, "runId", ids.PayrollRun)
	if !ok {
		return
	}
	view, err := h.service.GetRun(r.Context(), runID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ApproveRun handles
// POST /v1/tenants/{tenantId}/payroll/runs/{runId}/actions/approve.
func (h *Handlers) ApproveRun(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	runID, ok := pathID(w, r, "runId", ids.PayrollRun)
	if !ok {
		return
	}
	view, err := h.service.ApproveRun(r.Context(), runID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListPayslips handles GET /v1/tenants/{tenantId}/payroll/payslips.
func (h *Handlers) ListPayslips(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.payslip.read_self") {
		return
	}
	items, err := h.service.ListPayslips(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetPayslip handles GET /v1/tenants/{tenantId}/payroll/payslips/{payslipId}.
func (h *Handlers) GetPayslip(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.payslip.read_self") {
		return
	}
	payslipID, ok := pathID(w, r, "payslipId", ids.Payslip)
	if !ok {
		return
	}
	view, err := h.service.GetPayslip(r.Context(), payslipID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type createRegionalRuleRequest struct {
	RegionCode    string                 `json:"regionCode"`
	RuleCode      string                 `json:"ruleCode"`
	Parameters    ContributionParameters `json:"parameters"`
	EffectiveFrom string                 `json:"effectiveFrom"`
	EffectiveTo   string                 `json:"effectiveTo"`
}

// CreateRegionalRule handles POST /v1/tenants/{tenantId}/payroll/contribution-rules.
func (h *Handlers) CreateRegionalRule(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	body, ok := decodeBody[createRegionalRuleRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateRegionalRule(r.Context(), CreateRegionalRuleInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListRegionalRules handles GET /v1/tenants/{tenantId}/payroll/contribution-rules.
func (h *Handlers) ListRegionalRules(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	items, err := h.service.ListRegionalRules(r.Context(), r.URL.Query().Get("regionCode"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type setStatutoryProfileRequest struct {
	EmploymentID string `json:"employmentId"`
	RegionCode   string `json:"regionCode"`
	BaseAmount   string `json:"baseAmount"`
	HousingBase  string `json:"housingFundBase"`
	ValidFrom    string `json:"validFrom"`
	ValidTo      string `json:"validTo"`
}

// SetStatutoryProfile handles POST /v1/tenants/{tenantId}/payroll/statutory-profiles.
func (h *Handlers) SetStatutoryProfile(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.manage") {
		return
	}
	body, ok := decodeBody[setStatutoryProfileRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.EmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, err := h.service.SetStatutoryProfile(r.Context(), SetStatutoryProfileInput{
		EmploymentID: employmentID, RegionCode: body.RegionCode, BaseAmount: body.BaseAmount,
		HousingBase: body.HousingBase, ValidFrom: body.ValidFrom, ValidTo: body.ValidTo,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetStatutoryProfile handles GET /v1/tenants/{tenantId}/payroll/statutory-profiles:effective.
func (h *Handlers) GetStatutoryProfile(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(r.URL.Query().Get("employmentId")))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, err := h.service.GetStatutoryProfile(r.Context(), employmentID, r.URL.Query().Get("onDate"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type calculateContributionsRequest struct {
	EmploymentID string `json:"employmentId"`
	Year         int    `json:"year"`
	Month        int    `json:"month"`
}

// CalculateContributions handles POST /v1/tenants/{tenantId}/payroll/contributions:calculate.
func (h *Handlers) CalculateContributions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "payroll.record.read") {
		return
	}
	body, ok := decodeBody[calculateContributionsRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.EmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	view, err := h.service.CalculateContributions(r.Context(), CalculateContributionsInput{
		EmploymentID: employmentID, Year: body.Year, Month: body.Month,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

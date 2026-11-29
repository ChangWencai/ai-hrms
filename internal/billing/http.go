package billing

import (
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
)

// Handlers exposes plan and subscription endpoints.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds the HTTP layer.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("billing service is required")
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

type createPlanRequest struct {
	Code              string `json:"code"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	MonthlyPriceCents uint64 `json:"monthlyPriceCents"`
	Currency          string `json:"currency"`
	SeatQuota         uint32 `json:"seatQuota"`
	AIRunsPerMonth    uint64 `json:"aiRunsPerMonth"`
	AITokenQuota      uint64 `json:"aiTokenQuota"`
}

// ListPlans handles GET /v1/platform/plans.
func (h *Handlers) ListPlans(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListPlans(r.Context(), strings.TrimSpace(r.URL.Query().Get("status")))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreatePlan handles POST /v1/platform/plans.
func (h *Handlers) CreatePlan(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[createPlanRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreatePlan(r.Context(), CreatePlanInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updatePlanRequest struct {
	Name              string  `json:"name"`
	Description       string  `json:"description"`
	MonthlyPriceCents *uint64 `json:"monthlyPriceCents"`
	SeatQuota         *uint32 `json:"seatQuota"`
	AIRunsPerMonth    *uint64 `json:"aiRunsPerMonth"`
	AITokenQuota      *uint64 `json:"aiTokenQuota"`
	Status            string  `json:"status"`
}

// UpdatePlan handles PATCH /v1/platform/plans/{planId}.
func (h *Handlers) UpdatePlan(w http.ResponseWriter, r *http.Request) {
	planID, ok := pathUint(w, r, "planId")
	if !ok {
		return
	}
	body, ok := decodeBody[updatePlanRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdatePlan(r.Context(), planID, UpdatePlanInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type assignSubscriptionRequest struct {
	PlanID        uint64 `json:"planId"`
	StartsOn      string `json:"startsOn"`
	EndsOn        string `json:"endsOn"`
	BillingPeriod string `json:"billingPeriod"`
	RenewalMode   string `json:"renewalMode"`
}

// AssignSubscription handles PUT /v1/platform/tenants/{tenantId}/subscription.
func (h *Handlers) AssignSubscription(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantIDFromPath(w, r)
	if !ok {
		return
	}
	body, ok := decodeBody[assignSubscriptionRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.AssignSubscription(r.Context(), tenantID, AssignSubscriptionInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// TenantSubscription handles GET /v1/tenants/{tenantId}/subscription.
func (h *Handlers) TenantSubscription(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.subscription.read") {
		return
	}
	view, err := h.service.CurrentSubscription(r.Context(), 0)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// TenantSubscriptionHistory handles GET /v1/tenants/{tenantId}/subscription/history.
func (h *Handlers) TenantSubscriptionHistory(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.subscription.read") {
		return
	}
	items, err := h.service.History(r.Context(), 0)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type renewRequest struct {
	Months        int    `json:"months"`
	BillingPeriod string `json:"billingPeriod"`
}

// RenewSubscription handles POST /v1/tenants/{tenantId}/subscription/actions/renew.
func (h *Handlers) RenewSubscription(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.subscription.write") {
		return
	}
	body, ok := decodeBody[renewRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.Renew(r.Context(), 0, RenewInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

func pathUint(w http.ResponseWriter, r *http.Request, param string) (uint64, bool) {
	raw := strings.TrimSpace(httpx.PathParam(r, param))
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: param, Code: "INVALID_ID", Message: "标识格式不正确。"}))
		return 0, false
	}
	return value, true
}

// tenantIDFromPath resolves the opaque tenant identifier used by platform
// endpoints. Tenant identifiers in this codebase are strings, so the platform
// subscription endpoint accepts them verbatim.
func tenantIDFromPath(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	raw := strings.TrimSpace(httpx.PathParam(r, "tenantId"))
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "tenantId", Code: "INVALID_ID", Message: "租户标识格式不正确。"}))
		return 0, false
	}
	return value, true
}

// ExpiringSubscriptions handles GET /v1/platform/subscriptions:expiring.
func (h *Handlers) ExpiringSubscriptions(w http.ResponseWriter, r *http.Request) {
	withinDays := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("withinDays")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "withinDays", Code: "INVALID_NUMBER", Message: "withinDays 必须为整数。"}))
			return
		}
		withinDays = parsed
	}
	items, err := h.service.ExpiringSubscriptions(r.Context(), withinDays)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type generateInvoiceRequest struct {
	TenantID uint64 `json:"tenantId"`
	Period   string `json:"period"`
}

// ListTenantInvoices handles GET /v1/tenants/{tenantId}/invoices.
func (h *Handlers) ListTenantInvoices(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.invoice.read") {
		return
	}
	items, err := h.service.ListInvoices(r.Context(), 0, 24)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GeneratePlatformInvoice handles POST /v1/platform/tenants/{tenantId}/invoices.
func (h *Handlers) GeneratePlatformInvoice(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantIDFromPath(w, r)
	if !ok {
		return
	}
	var body generateInvoiceRequest
	if decodeErr := httpx.DecodeJSON(r, &body); decodeErr != nil {
		httpx.WriteError(w, r, decodeErr)
		return
	}
	view, err := h.service.GenerateInvoice(r.Context(), tenantID, body.Period)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListPlatformInvoices handles GET /v1/platform/tenants/{tenantId}/invoices.
func (h *Handlers) ListPlatformInvoices(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantIDFromPath(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListInvoices(r.Context(), tenantID, 24)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

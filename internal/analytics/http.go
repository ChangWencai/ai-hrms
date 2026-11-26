package analytics

import (
	"net/http"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
)

// Handlers exposes analytics use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds analytics REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("analytics service is required")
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

// Catalog handles GET /v1/tenants/{tenantId}/analytics/catalog.
func (h *Handlers) Catalog(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "analytics.metric.read") {
		return
	}
	definitions, err := h.service.Catalog(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": definitions})
}

type queryRequest struct {
	Metrics  []string `json:"metrics"`
	FromDate string   `json:"fromDate"`
	ToDate   string   `json:"toDate"`
}

// Query handles POST /v1/tenants/{tenantId}/analytics/queries.
func (h *Handlers) Query(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "analytics.metric.read") {
		return
	}
	var body queryRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	result, err := h.service.Query(r.Context(), QueryInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

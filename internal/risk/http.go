package risk

import (
	"net/http"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
)

// Handlers exposes the risk reminder API.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds the HTTP layer.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("risk service is required")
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

// List handles GET /v1/tenants/{tenantId}/risk/insights.
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "analytics.risk.read") {
		return
	}
	query := r.URL.Query()
	result, err := h.service.Scan(r.Context(), ScanInput{From: query.Get("from"), To: query.Get("to")})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

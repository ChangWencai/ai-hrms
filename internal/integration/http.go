package integration

import (
	"net/http"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
)

// Handlers exposes the webhook subscription API.
type Handlers struct {
	service *Service
	authz   authz.Authorizer
}

// NewHandlers builds the HTTP handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("integration service is required")
	}
	if authorizer == nil {
		return nil, apperr.Internal.WithDetail("authorizer is required")
	}
	return &Handlers{service: service, authz: authorizer}, nil
}

func (h *Handlers) require(w http.ResponseWriter, r *http.Request, code string) bool {
	if err := authz.Require(r.Context(), h.authz, code); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	return true
}

// List handles GET /v1/tenants/{tenantId}/webhook-subscriptions.
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "integration.webhook.read") {
		return
	}
	items, err := h.service.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Create handles POST /v1/tenants/{tenantId}/webhook-subscriptions.
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "integration.webhook.write") {
		return
	}
	var body CreateInput
	if decodeErr := httpx.DecodeJSON(r, &body); decodeErr != nil {
		httpx.WriteError(w, r, decodeErr)
		return
	}
	view, err := h.service.Create(r.Context(), body)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// Delete handles DELETE /v1/tenants/{tenantId}/webhook-subscriptions/{subscriptionId}.
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "integration.webhook.write") {
		return
	}
	if err := h.service.Delete(r.Context(), httpx.PathParam(r, "subscriptionId")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package notification

import (
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes notification use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds notification REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("notification service is required")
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

// List handles GET /v1/tenants/{tenantId}/notifications.
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "notification.read") {
		return
	}
	query := r.URL.Query()
	input := ListInput{
		UnreadOnly: query.Get("unreadOnly") == "true" || query.Get("unreadOnly") == "1",
		Status:     strings.TrimSpace(query.Get("status")),
	}
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			input.Limit = parsed
		}
	}
	result, err := h.service.List(r.Context(), input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// MarkRead handles POST
// /v1/tenants/{tenantId}/notifications/{notificationId}/actions/mark-read.
func (h *Handlers) MarkRead(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "notification.read") {
		return
	}
	notificationID, err := ids.Decode(ids.Notification, httpx.PathParam(r, "notificationId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	view, markErr := h.service.MarkRead(r.Context(), notificationID)
	if markErr != nil {
		httpx.WriteError(w, r, markErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// MarkAllRead handles POST
// /v1/tenants/{tenantId}/notifications/actions/mark-all-read.
func (h *Handlers) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "notification.read") {
		return
	}
	result, err := h.service.MarkAllRead(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

var _ = string("")

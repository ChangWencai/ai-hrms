package iam

import (
	"net/http"

	"example.com/aihr/hrms/internal/platform/httpx"
)

type registerUserRequest struct {
	DisplayName      string `json:"displayName"`
	Phone            string `json:"phone"`
	Password         string `json:"password"`
	VerificationCode string `json:"verificationCode"`
}

// RegisterUser handles POST /v1/user-registrations.
func (h *Handlers) RegisterUser(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[registerUserRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.RegisterUser(r.Context(), RegisterUserInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

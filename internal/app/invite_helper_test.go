package app_test

import (
	"fmt"
	"net/http"
	"testing"

	"example.com/aihr/hrms/internal/app"
)

// inviteEmployeeAsMember creates an invitation for an employee and walks the
// invitee through personal registration, email verification and acceptance. It
// returns the employee-bound access token.
func inviteEmployeeAsMember(t *testing.T, client *httpClient, application *app.App, base, ownerToken, tenantID, email, phone, employeeID string) string {
	t.Helper()
	return inviteMemberWithRole(t, client, application, base, ownerToken, tenantID, email, phone, employeeID, "employee")
}

func inviteMemberWithRole(t *testing.T, client *httpClient, application *app.App, base, ownerToken, tenantID, email, phone, employeeID, roleCode string) string {
	t.Helper()
	status, roles := client.request(http.MethodGet, base+"/roles", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list roles status = %d", status)
	}
	roleID := ""
	for _, item := range roles["items"].([]any) {
		role := item.(map[string]any)
		if role["code"] == roleCode {
			roleID = stringField(t, role, "id")
		}
	}
	if roleID == "" {
		t.Fatalf("role %s not provisioned", roleCode)
	}
	payload := map[string]any{"email": email, "roleId": roleID}
	if employeeID != "" {
		payload["employeeId"] = employeeID
	}
	status, invitation := client.request(http.MethodPost, base+"/invitations", payload, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create invitation status = %d body = %v", status, invitation)
	}
	invitationID := stringField(t, invitation, "invitationId")
	delivered := application.DevMailer.Invitations()
	if len(delivered) == 0 {
		t.Fatalf("no invitation delivered")
	}
	invitationToken := delivered[len(delivered)-1].Token

	status, registered := client.request(http.MethodPost, "/v1/user-registrations", map[string]any{
		"displayName": "成员", "phone": phone, "password": "Passw0rd2026",
		"verificationCode": testVerificationCode,
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("user registration status = %d body = %v", status, registered)
	}
	status, session := client.request(http.MethodPost, "/v1/session/login", map[string]any{
		"phone": phone, "password": "Passw0rd2026",
	}, "")
	if status != http.StatusOK {
		t.Fatalf("invitee login status = %d body = %v", status, session)
	}
	userToken := stringField(t, session, "accessToken")
	status, _ = client.request(http.MethodPost, "/v1/session/email-verifications", map[string]any{"email": email}, userToken)
	if status != http.StatusAccepted {
		t.Fatalf("request email verification status = %d", status)
	}
	codes := application.DevMailer.Verifications()
	if len(codes) == 0 {
		t.Fatalf("no verification code delivered")
	}
	status, _ = client.request(http.MethodPost, "/v1/session/email-verifications:confirm", map[string]any{
		"email": email, "code": codes[len(codes)-1].Code,
	}, userToken)
	if status != http.StatusNoContent && status != http.StatusOK {
		t.Fatalf("confirm email status = %d", status)
	}
	status, accepted := client.request(http.MethodPost, "/v1/invitations/"+invitationID+"/actions/accept", map[string]any{
		"tenantId": tenantID, "token": invitationToken,
	}, userToken)
	if status != http.StatusOK {
		t.Fatalf("accept invitation status = %d body = %v", status, accepted)
	}
	token := stringField(t, accepted, "accessToken")
	if token == "" {
		t.Fatalf("accept invitation returned no token: %v", accepted)
	}
	return token
}

var _ = fmt.Sprintf

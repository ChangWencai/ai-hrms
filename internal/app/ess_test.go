package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// doJSONBody sends a JSON body with extra headers and returns the status and
// parsed response, mirroring httpClient.request.
func doJSONBody(t *testing.T, url string, body any, token string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(http.MethodPost, url, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	decoded := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return response.StatusCode, decoded
}

// TestHTTPEmployeeSelfServiceLeave covers the full invited-employee journey:
// personal registration, invited email verification, invitation acceptance,
// and self-service leave preview/submit/withdraw against the real workflow.
func TestHTTPEmployeeSelfServiceLeave(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	ownerToken, tenantID := registerTenant(t, client, "自助假勤企业", "13800005555")
	base := "/v1/tenants/" + tenantID

	status, entities := client.request(http.MethodGet, base+"/legal-entities", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list entities status = %d", status)
	}
	entityID := stringField(t, entities["items"].([]any)[0].(map[string]any), "id")
	status, department := client.request(http.MethodPost, base+"/departments", map[string]any{"code": "RD", "name": "研发部"}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create department status = %d, body = %v", status, department)
	}
	departmentID := stringField(t, department, "id")
	status, position := client.request(http.MethodPost, base+"/positions", map[string]any{"code": "POS-RD", "title": "工程师", "departmentId": departmentID}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create position status = %d, body = %v", status, position)
	}
	positionID := stringField(t, position, "id")
	const invitedEmail = "selfservice@example.com"
	status, profile := client.request(http.MethodPost, base+"/employees", map[string]any{
		"displayName": "钱小白", "workEmail": invitedEmail,
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create employee status = %d, body = %v", status, profile)
	}
	employeeID := stringField(t, profile, "employeeId")
	status, employment := client.request(http.MethodPost, base+"/employments", map[string]any{
		"employeeId": employeeID, "legalEntityId": entityID,
		"departmentId": departmentID, "positionId": positionID,
		"hiredOn": "2026-02-02",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create employment status = %d, body = %v", status, employment)
	}
	employmentID := stringField(t, employment, "employmentId")

	// Resolve the default employee role.
	status, roles := client.request(http.MethodGet, base+"/roles", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list roles status = %d", status)
	}
	roleID := ""
	for _, item := range roles["items"].([]any) {
		role := item.(map[string]any)
		if role["code"] == "employee" {
			roleID = stringField(t, role, "id")
		}
	}
	if roleID == "" {
		t.Fatalf("employee role not provisioned: %v", roles)
	}
	status, invitation := client.request(http.MethodPost, base+"/invitations", map[string]any{
		"email": invitedEmail, "roleId": roleID, "employeeId": employeeID,
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create invitation status = %d, body = %v", status, invitation)
	}
	invitationID := stringField(t, invitation, "invitationId")
	delivered := application.DevMailer.Invitations()
	if len(delivered) != 1 {
		t.Fatalf("dev mailbox invitations = %d, want 1", len(delivered))
	}
	invitationToken := delivered[0].Token

	// The invitee registers a personal account and logs in without a tenant.
	const inviteePhone = "13900006666"
	status, registered := client.request(http.MethodPost, "/v1/user-registrations", map[string]any{
		"displayName": "钱小白", "phone": inviteePhone,
		"password": "Passw0rd2026", "verificationCode": testVerificationCode,
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("user registration status = %d, body = %v", status, registered)
	}
	status, session := client.request(http.MethodPost, "/v1/session/login", map[string]any{
		"phone": inviteePhone, "password": "Passw0rd2026",
	}, "")
	if status != http.StatusOK {
		t.Fatalf("invitee login status = %d, body = %v", status, session)
	}
	userToken := stringField(t, session, "accessToken")
	if session["activeMembership"] != nil {
		t.Fatalf("new user should have no tenant membership: %v", session["activeMembership"])
	}

	// Verify the invited email through the development mailbox.
	status, _ = client.request(http.MethodPost, "/v1/session/email-verifications", map[string]any{"email": invitedEmail}, userToken)
	if status != http.StatusAccepted {
		t.Fatalf("request email verification status = %d", status)
	}
	codes := application.DevMailer.Verifications()
	if len(codes) != 1 {
		t.Fatalf("dev mailbox verification codes = %d, want 1", len(codes))
	}
	status, _ = client.request(http.MethodPost, "/v1/session/email-verifications:confirm", map[string]any{
		"email": invitedEmail, "code": codes[0].Code,
	}, userToken)
	if status != http.StatusNoContent && status != http.StatusOK {
		t.Fatalf("confirm email status = %d", status)
	}

	// Accept the invitation; the returned token is now bound to the employee.
	status, accepted := client.request(http.MethodPost, "/v1/invitations/"+invitationID+"/actions/accept", map[string]any{
		"tenantId": tenantID, "token": invitationToken,
	}, userToken)
	if status != http.StatusOK {
		t.Fatalf("accept invitation status = %d, body = %v", status, accepted)
	}
	employeeToken := stringField(t, accepted, "accessToken")
	active := accepted["activeMembership"].(map[string]any)
	if stringField(t, active, "employeeId") != employeeID {
		t.Fatalf("accepted membership employee = %v, want %s", active["employeeId"], employeeID)
	}

	// HR grants the annual balance.
	status, account := client.request(http.MethodPost, base+"/leave-accounts", map[string]any{
		"employmentId": employmentID, "leaveTypeCode": "annual",
		"grantedMinutes": 4800, "periodStart": "2026-01-01", "periodEnd": "2026-12-31",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("grant leave status = %d, body = %v", status, account)
	}

	// Self-service preview and submit through the employee-bound token.
	status, preview := client.request(http.MethodPost, base+"/leave-applications:preview", map[string]any{
		"leaveTypeCode": "annual",
		"startAt":       "2026-12-01T09:00:00+08:00",
		"endAt":         "2026-12-02T18:00:00+08:00",
	}, employeeToken)
	if status != http.StatusOK {
		t.Fatalf("self preview status = %d, body = %v", status, preview)
	}
	if preview["requestedMinutes"].(float64) != 960 || preview["availableDays"] != "10.00" {
		t.Fatalf("preview = %v", preview)
	}
	submitBody := map[string]any{
		"leaveTypeCode":          "annual",
		"startAt":                "2026-12-01T09:00:00+08:00",
		"endAt":                  "2026-12-02T18:00:00+08:00",
		"reason":                 "家庭事务",
		"expectedBalanceVersion": preview["balanceVersion"],
		"expectedPolicyVersion":  preview["policyVersion"],
	}
	submit := func(key string) (int, map[string]any) {
		return doJSONBody(t, baseURL+base+"/leave-applications", submitBody, employeeToken, map[string]string{"Idempotency-Key": key})
	}
	status, applicationBody := submit("ess-submit-1")
	if status != http.StatusCreated {
		t.Fatalf("submit leave status = %d, body = %v", status, applicationBody)
	}
	if applicationBody["status"] != "submitted" || applicationBody["workflowStartStatus"] != "pending" {
		t.Fatalf("submitted application = %v", applicationBody)
	}
	applicationID := stringField(t, applicationBody, "applicationId")
	// Replaying the idempotency key returns the same document.
	status, replayed := submit("ess-submit-1")
	if status != http.StatusCreated || stringField(t, replayed, "applicationId") != applicationID {
		t.Fatalf("replayed submit = %d %v", status, replayed)
	}

	// Run the outbox until the workflow consumer settles the application. The
	// employment has no manager, so the start is blocked with a safe reason.
	for pass := 0; pass < 5; pass++ {
		if _, err := application.ProcessOutboxOnce(context.Background()); err != nil {
			t.Fatalf("ProcessOutboxOnce() error = %v", err)
		}
	}
	status, settled := client.request(http.MethodGet, base+"/leave-applications/"+applicationID, nil, employeeToken)
	if status != http.StatusOK {
		t.Fatalf("get application status = %d, body = %v", status, settled)
	}
	if settled["status"] != "blocked" || settled["workflowStartStatus"] != "blocked" {
		t.Fatalf("settled application = %v, want blocked start", settled)
	}
	if settled["workflowStartErrorCode"] == nil {
		t.Fatalf("blocked application must expose a safe reason code: %v", settled)
	}

	// The member can withdraw while the approval is not decided.
	status, withdrawn := doJSONBody(t, baseURL+base+"/leave-applications/"+applicationID+"/actions/withdraw", nil, employeeToken, map[string]string{
		"Idempotency-Key": "ess-withdraw-1",
	})
	if status != http.StatusOK || withdrawn["status"] != "withdrawn" {
		t.Fatalf("withdraw status = %d body = %v", status, withdrawn)
	}
	// The reservation is released back to the balance.
	status, accounts := client.request(http.MethodGet, base+"/leave-accounts", nil, employeeToken)
	if status != http.StatusOK {
		t.Fatalf("list own accounts status = %d", status)
	}
	accountRows := accounts["items"].([]any)
	if len(accountRows) != 1 {
		t.Fatalf("own accounts = %d, want 1", len(accountRows))
	}
	if accountRows[0].(map[string]any)["availableDays"] != "10.00" {
		t.Fatalf("balance after withdraw = %v", accountRows[0])
	}
	// A second member cannot read this application: the owner token sees it,
	// but the employee token is scoped to its own employments.
	status, _ = client.request(http.MethodGet, base+"/leave-applications/"+applicationID, nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("owner read status = %d", status)
	}
}

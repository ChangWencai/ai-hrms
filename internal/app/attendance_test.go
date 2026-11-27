package app_test

import (
	"net/http"
	"testing"
)

// startLeaveTestTenant provisions a tenant and returns a base path, its token
// and the default employment/employee created through the organization APIs.
func startLeaveTestTenant(t *testing.T, client *httpClient, baseURL, tenantName, phone string) (string, string, string, string) {
	t.Helper()
	accessToken, tenantID := registerTenant(t, client, tenantName, phone)
	base := "/v1/tenants/" + tenantID

	status, entities := client.request(http.MethodGet, base+"/legal-entities", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list entities status = %d", status)
	}
	entityID := stringField(t, entities["items"].([]any)[0].(map[string]any), "id")

	status, department := client.request(http.MethodPost, base+"/departments", map[string]any{
		"code": "HR", "name": "人力资源部",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create department status = %d, body = %v", status, department)
	}
	departmentID := stringField(t, department, "id")
	status, position := client.request(http.MethodPost, base+"/positions", map[string]any{
		"code": "POS-HR", "title": "HR 专员", "departmentId": departmentID,
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create position status = %d, body = %v", status, position)
	}
	positionID := stringField(t, position, "id")
	status, profile := client.request(http.MethodPost, base+"/employees", map[string]any{
		"displayName": "赵小云", "workEmail": "xiaoyun@example.com",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create employee status = %d, body = %v", status, profile)
	}
	employeeID := stringField(t, profile, "employeeId")
	status, employment := client.request(http.MethodPost, base+"/employments", map[string]any{
		"employeeId": employeeID, "legalEntityId": entityID,
		"departmentId": departmentID, "positionId": positionID,
		"hiredOn": "2026-01-05",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create employment status = %d, body = %v", status, employment)
	}
	return accessToken, base, employeeID, stringField(t, employment, "employmentId")
}

func TestHTTPAttendanceLeaveConfiguration(t *testing.T) {
	baseURL, _ := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, base, _, employmentID := startLeaveTestTenant(t, client, baseURL, "假勤配置企业", "13800004444")

	// Default leave types and the default attendance policy are provisioned.
	status, leaveTypes := client.request(http.MethodGet, base+"/leave-types", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list leave types status = %d, body = %v", status, leaveTypes)
	}
	// 6 种常规假期 + 调休(加班选择调休补偿时的入账目标)。
	if len(leaveTypes["items"].([]any)) != 7 {
		t.Fatalf("leave types = %d, want 7 provisioned types", len(leaveTypes["items"].([]any)))
	}
	status, created := client.request(http.MethodPost, base+"/leave-types", map[string]any{
		"code": "study", "name": "学习假", "paid": true,
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create leave type status = %d, body = %v", status, created)
	}
	if created["code"] != "study" {
		t.Fatalf("created leave type = %v", created)
	}
	// Duplicate codes are rejected.
	status, _ = client.request(http.MethodPost, base+"/leave-types", map[string]any{
		"code": "study", "name": "重复学习假",
	}, accessToken)
	if status != http.StatusConflict {
		t.Fatalf("duplicate leave type status = %d, want 409", status)
	}

	status, policies := client.request(http.MethodGet, base+"/attendance/policies", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list policies status = %d, body = %v", status, policies)
	}
	policyItems := policies["items"].([]any)
	if len(policyItems) != 1 {
		t.Fatalf("policies = %d, want 1", len(policyItems))
	}
	policy := policyItems[0].(map[string]any)
	current := policy["currentVersion"].(map[string]any)
	rules := current["rules"].(map[string]any)
	if rules["workStart"] != "09:00" || rules["workEnd"] != "18:00" {
		t.Fatalf("default rules = %v", rules)
	}

	// Publish a new immutable policy version.
	status, published := client.request(http.MethodPost, base+"/attendance/policies/"+stringField(t, policy, "policyId")+"/versions", map[string]any{
		"rules": map[string]any{
			"timezone": "Asia/Shanghai", "workdays": []any{1, 2, 3, 4, 5},
			"workStart": "08:30", "workEnd": "17:30", "breakStart": "12:00", "breakEnd": "13:00",
		},
		"effectiveFrom": "2027-01-01",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("publish policy version status = %d, body = %v", status, published)
	}
	if len(published["versions"].([]any)) != 2 {
		t.Fatalf("policy versions = %d, want 2", len(published["versions"].([]any)))
	}

	// Grant a balance for one employment.
	status, account := client.request(http.MethodPost, base+"/leave-accounts", map[string]any{
		"employmentId":   employmentID,
		"leaveTypeCode":  "annual",
		"grantedMinutes": 4800,
		"periodStart":    "2026-01-01",
		"periodEnd":      "2026-12-31",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("grant leave status = %d, body = %v", status, account)
	}
	if account["grantedMinutes"].(float64) != 4800 || account["availableDays"] != "10.00" {
		t.Fatalf("granted account = %v", account)
	}
	status, accounts := client.request(http.MethodGet, base+"/leave-accounts?employmentId="+employmentID, nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list accounts status = %d, body = %v", status, accounts)
	}
	accountItems := accounts["items"].([]any)
	if len(accountItems) != 1 {
		t.Fatalf("accounts = %d, want 1", len(accountItems))
	}
	accountID := stringField(t, accountItems[0].(map[string]any), "accountId")
	status, ledger := client.request(http.MethodGet, base+"/leave-accounts/"+accountID+"/ledger", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("ledger status = %d, body = %v", status, ledger)
	}
	entries := ledger["items"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["entryType"] != "grant" {
		t.Fatalf("ledger entries = %v", entries)
	}

	// The owner membership is not linked to an employee profile yet, so the
	// self-service leave endpoints fail closed with a clear reason.
	status, selfPreview := client.request(http.MethodPost, base+"/leave-applications:preview", map[string]any{
		"leaveTypeCode": "annual",
		"startAt":       "2026-12-01T09:00:00+08:00",
		"endAt":         "2026-12-02T18:00:00+08:00",
	}, accessToken)
	if status != http.StatusForbidden {
		t.Fatalf("self preview status = %d, body = %v", status, selfPreview)
	}
	// Submit carries an idempotency key so the request reaches the documented
	// member-to-employee linkage guard instead of stopping at header validation.
	status, selfSubmit := client.requestWithHeaders(http.MethodPost, base+"/leave-applications", map[string]any{
		"leaveTypeCode": "annual",
		"startAt":       "2026-12-01T09:00:00+08:00",
		"endAt":         "2026-12-02T18:00:00+08:00",
	}, accessToken, map[string]string{"Idempotency-Key": "attendance-self-submit-1"})
	if status != http.StatusForbidden {
		t.Fatalf("self submit status = %d, body = %v", status, selfSubmit)
	}
	status, listed := client.request(http.MethodGet, base+"/leave-applications", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list applications status = %d, body = %v", status, listed)
	}
	if len(listed["items"].([]any)) != 0 {
		t.Fatalf("applications = %v, want none", listed["items"])
	}
}

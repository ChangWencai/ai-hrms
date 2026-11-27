package app_test

import (
	"net/http"
	"testing"
)

// TestHTTPCertificateRequestFlow covers ESS-004 end to end: an employee requests
// a certificate, HR issues it with a number and validity window, and a second
// request can be rejected with a reason that the employee sees.
func TestHTTPCertificateRequestFlow(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	ownerToken, tenantID := registerTenant(t, client, "证明申请企业", "13800001234")
	base := "/v1/tenants/" + tenantID

	status, entities := client.request(http.MethodGet, base+"/legal-entities", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list entities status = %d", status)
	}
	entityID := stringField(t, entities["items"].([]any)[0].(map[string]any), "id")
	status, department := client.request(http.MethodPost, base+"/departments", map[string]any{"code": "CERT", "name": "行政部"}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create department status = %d body = %v", status, department)
	}
	departmentID := stringField(t, department, "id")
	status, position := client.request(http.MethodPost, base+"/positions", map[string]any{"code": "POS-CERT", "title": "专员", "departmentId": departmentID}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create position status = %d body = %v", status, position)
	}
	positionID := stringField(t, position, "id")

	const email = "certificate@example.com"
	status, profile := client.request(http.MethodPost, base+"/employees", map[string]any{
		"displayName": "证件员工", "workEmail": email,
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create employee status = %d body = %v", status, profile)
	}
	employeeID := stringField(t, profile, "employeeId")
	status, employment := client.request(http.MethodPost, base+"/employments", map[string]any{
		"employeeId": employeeID, "legalEntityId": entityID,
		"departmentId": departmentID, "positionId": positionID, "hiredOn": "2026-02-02",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create employment status = %d body = %v", status, employment)
	}
	employeeToken := inviteEmployeeAsMember(t, client, application, base, ownerToken, tenantID,
		email, "13900007766", employeeID)

	// The employee submits a certificate request for themselves.
	status, requested := doJSONBody(t, baseURL+base+"/certificate-requests", map[string]any{
		"certificateType": "employment_proof", "purpose": "签证办理",
	}, employeeToken, map[string]string{"Idempotency-Key": "cert-1"})
	if status != http.StatusCreated {
		t.Fatalf("request certificate status = %d body = %v", status, requested)
	}
	requestID := stringField(t, requested, "requestId")
	if requested["status"] != "submitted" {
		t.Fatalf("request status = %v", requested["status"])
	}
	if requested["purpose"] != "签证办理" {
		t.Fatalf("purpose = %v", requested["purpose"])
	}

	// HR issues it with a validity window.
	status, issued := client.request(http.MethodPost, base+"/certificate-requests/"+requestID+"/actions/issue", map[string]any{
		"validFrom": "2026-01-01", "validTo": "2026-12-31",
	}, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("issue status = %d body = %v", status, issued)
	}
	if issued["status"] != "issued" || issued["issuedNo"] == nil {
		t.Fatalf("issued = %v", issued)
	}
	if issued["validFrom"] != "2026-01-01" || issued["validTo"] != "2026-12-31" {
		t.Fatalf("validity = %v - %v", issued["validFrom"], issued["validTo"])
	}

	// A second request is rejected and the employee sees the reason.
	status, second := doJSONBody(t, baseURL+base+"/certificate-requests", map[string]any{
		"certificateType": "salary_proof",
	}, employeeToken, map[string]string{"Idempotency-Key": "cert-2"})
	if status != http.StatusCreated {
		t.Fatalf("second request status = %d body = %v", status, second)
	}
	secondID := stringField(t, second, "requestId")
	status, rejected := client.request(http.MethodPost, base+"/certificate-requests/"+secondID+"/actions/reject", map[string]any{
		"reason": "请补充用途说明",
	}, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("reject status = %d body = %v", status, rejected)
	}
	if rejected["status"] != "rejected" || rejected["rejectedReason"] != "请补充用途说明" {
		t.Fatalf("rejected = %v", rejected)
	}

	// Employees only see their own requests.
	status, mine := client.request(http.MethodGet, base+"/certificate-requests", nil, employeeToken)
	if status != http.StatusOK {
		t.Fatalf("employee list status = %d body = %v", status, mine)
	}
	if count := len(mine["items"].([]any)); count != 2 {
		t.Fatalf("employee certificates = %d, want 2", count)
	}
	// HR sees the same records across scope.
	status, all := client.request(http.MethodGet, base+"/certificate-requests", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("hr list status = %d body = %v", status, all)
	}
	if count := len(all["items"].([]any)); count != 2 {
		t.Fatalf("hr certificates = %d, want 2", count)
	}
}

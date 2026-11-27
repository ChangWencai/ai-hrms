package app_test

import (
	"net/http"
	"testing"
)

// TestHTTPAnalyticsCatalogAndQuery covers the metric catalog and a real-data
// aggregate query over employees and leave applications.
func TestHTTPAnalyticsCatalogAndQuery(t *testing.T) {
	baseURL, _ := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, base, _, employmentID := startLeaveTestTenant(t, client, baseURL, "分析报表企业", "13800005555")

	status, catalog := client.request(http.MethodGet, base+"/analytics/catalog", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("catalog status = %d, body = %v", status, catalog)
	}
	items := catalog["items"].([]any)
	if len(items) < 5 {
		t.Fatalf("catalog items = %d", len(items))
	}
	codes := map[string]bool{}
	for _, item := range items {
		codes[stringField(t, item.(map[string]any), "code")] = true
	}
	for _, required := range []string{"workforce.headcount", "workforce.new_hires", "attendance.leave_days", "attendance.pending_leave", "payroll.cost", "recruitment.pipeline", "attendance.exceptions"} {
		if !codes[required] {
			t.Fatalf("catalog missing %s: %v", required, codes)
		}
	}

	// The owner membership is not linked to the created employee, so it cannot
	// submit a self-service leave application here; the leave metric therefore
	// reports an empty period while the workforce metric sees the employee.
	status, accounts := client.request(http.MethodPost, base+"/leave-accounts", map[string]any{
		"employmentId": employmentID, "leaveTypeCode": "annual", "grantedMinutes": 2400, "periodStart": "2026-01-01",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("grant status = %d, body = %v", status, accounts)
	}

	status, queried := client.request(http.MethodPost, base+"/analytics/queries", map[string]any{
		"metrics":  []string{"workforce.headcount", "attendance.leave_days", "attendance.pending_leave"},
		"fromDate": "2026-01-01",
		"toDate":   "2026-12-31",
	}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("query status = %d, body = %v", status, queried)
	}
	results := queried["results"].([]any)
	if len(results) != 3 {
		t.Fatalf("results = %v", queried)
	}
	byCode := map[string]map[string]any{}
	for _, item := range results {
		entry := item.(map[string]any)
		byCode[stringField(t, entry, "code")] = entry
	}
	headcount := byCode["workforce.headcount"]
	if headcount["total"].(string) != "1" {
		t.Fatalf("headcount = %v", headcount)
	}
	points := headcount["points"].([]any)
	if len(points) != 1 {
		t.Fatalf("headcount points = %v", points)
	}
	leaveDays := byCode["attendance.leave_days"]
	if leaveDays["total"].(string) != "0.00" || len(leaveDays["points"].([]any)) != 0 {
		t.Fatalf("leave days = %v", leaveDays)
	}
	pending := byCode["attendance.pending_leave"]
	if pending["total"].(string) != "0" {
		t.Fatalf("pending total = %v", pending["total"])
	}
	// Unauthorized metric codes are rejected with a validation error.
	status, rejected := client.request(http.MethodPost, base+"/analytics/queries", map[string]any{
		"metrics": []string{"not.a.real_metric"},
	}, accessToken)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown metric status = %d, body = %v", status, rejected)
	}
}

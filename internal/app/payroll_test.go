package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/platform/ids"
)

// TestHTTPPayrollFlow covers structures, compensation, calculation, approval
// and the self-service payslip view.
func TestHTTPPayrollFlow(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, base, _, employmentID := startLeaveTestTenant(t, client, baseURL, "薪酬测试企业", "13800007777")

	status, structure := client.request(http.MethodPost, base+"/payroll/pay-structures", map[string]any{
		"code": "std", "name": "标准薪酬", "effectiveFrom": "2026-01-01",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create structure = %d %v", status, structure)
	}
	structureID := stringField(t, structure, "structureId")
	status, activated := client.request(http.MethodPost, base+"/payroll/pay-structures/"+structureID+"/actions/activate", nil, accessToken)
	if status != http.StatusOK || activated["status"] != "active" {
		t.Fatalf("activate structure = %d %v", status, activated)
	}

	status, compensation := client.request(http.MethodPost, base+"/payroll/compensation-records", map[string]any{
		"employmentId": employmentID,
		"structureId":  structureID,
		"validFrom":    "2026-01-01",
		"components": []any{
			map[string]any{"code": "base", "name": "基本工资", "type": "earning", "amount": "15000"},
			map[string]any{"code": "social", "name": "社保个人", "type": "deduction", "amount": "1500.50"},
		},
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create compensation = %d %v", status, compensation)
	}
	status, listed := client.request(http.MethodGet, base+"/payroll/compensation-records?employmentId="+employmentID, nil, accessToken)
	if status != http.StatusOK || len(listed["items"].([]any)) != 1 {
		t.Fatalf("list compensation = %d %v", status, listed)
	}

	status, period := client.request(http.MethodPost, base+"/payroll/periods", map[string]any{"year": 2026, "month": 3}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create period = %d %v", status, period)
	}
	periodID := stringField(t, period, "periodId")
	status, daily := client.request(http.MethodPost, base+"/attendance/daily-results:calculate", map[string]any{
		"employmentId": employmentID, "workDate": "2026-03-02",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("daily attendance = %d %v", status, daily)
	}
	status, monthly := client.request(http.MethodPost, base+"/attendance/monthly-summaries:calculate", map[string]any{
		"year": 2026, "month": 3,
	}, accessToken)
	if status != http.StatusCreated || len(monthly["items"].([]any)) != 1 {
		t.Fatalf("monthly attendance = %d %v", status, monthly)
	}
	summaryID := stringField(t, monthly["items"].([]any)[0].(map[string]any), "summaryId")
	expectedSummary, _ := ids.Decode(ids.AttendanceMonthlySummary, summaryID)
	status, run := client.request(http.MethodPost, base+"/payroll/periods/"+periodID+"/actions/run", nil, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("run calculation = %d %v", status, run)
	}
	if run["totalGross"] != "15000.00" || run["totalNet"] != "13499.50" {
		t.Fatalf("run totals = %v %v", run["totalGross"], run["totalNet"])
	}
	runID := stringField(t, run, "runId")
	tenantID, _ := ids.Decode(ids.Tenant, strings.TrimPrefix(base, "/v1/tenants/"))
	internalRunID, _ := ids.Decode(ids.PayrollRun, runID)
	var employeeSnapshot payroll.RunEmployee
	if err := application.Connections.DB.Where("tenant_id = ? AND payroll_run_id = ?", tenantID, internalRunID).Take(&employeeSnapshot).Error; err != nil {
		t.Fatal(err)
	}
	plaintext, err := application.Cipher.Decrypt(employeeSnapshot.InputSnapshotCiphertext)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Attendance struct {
			SummaryID uint64 `json:"summaryId"`
			Status    string `json:"status"`
			Version   uint32 `json:"sourceVersion"`
		} `json:"attendance"`
	}
	if err := json.Unmarshal(plaintext, &snapshot); err != nil || snapshot.Attendance.SummaryID != expectedSummary || snapshot.Attendance.Version != 1 || snapshot.Attendance.Status != "draft" {
		t.Fatalf("wrong attendance snapshot: %+v, %v", snapshot, err)
	}
	status, approved := client.request(http.MethodPost, base+"/payroll/runs/"+runID+"/actions/approve", nil, accessToken)
	if status != http.StatusOK || approved["status"] != "approved" {
		t.Fatalf("approve run = %d %v", status, approved)
	}
	status, runDetail := client.request(http.MethodGet, base+"/payroll/runs/"+runID, nil, accessToken)
	if status != http.StatusOK || runDetail["status"] != "approved" {
		t.Fatalf("run detail = %d %v", status, runDetail)
	}

	// The owner membership is not linked to an employee, so self payslips are empty.
	status, payslips := client.request(http.MethodGet, base+"/payroll/payslips", nil, accessToken)
	if status != http.StatusOK || len(payslips["items"].([]any)) != 0 {
		t.Fatalf("self payslips = %d %v", status, payslips)
	}
	status, periods := client.request(http.MethodGet, base+"/payroll/periods", nil, accessToken)
	if status != http.StatusOK || len(periods["items"].([]any)) != 1 {
		t.Fatalf("periods = %d %v", status, periods)
	}
}

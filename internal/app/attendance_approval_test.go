package app_test

import (
	"context"
	"net/http"
	"testing"
)

// TestHTTPAttendanceApprovalClosedLoop covers the full attendance approval chain:
// an invited employee submits overtime, the submission event starts a workflow
// instance whose approvers resolve to the direct manager and the HR approver,
// the manager approves, and the outcome is written back to the overtime record.
//
// It guards the platform registration points that previously broke this chain:
// permission codes, assignee resolution for attendance subjects, and the
// submission event mapping.
func TestHTTPAttendanceApprovalClosedLoop(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	ownerToken, tenantID := registerTenant(t, client, "加班闭环企业", "13800007777")
	base := "/v1/tenants/" + tenantID

	status, entities := client.request(http.MethodGet, base+"/legal-entities", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list entities status = %d", status)
	}
	entityID := stringField(t, entities["items"].([]any)[0].(map[string]any), "id")
	status, department := client.request(http.MethodPost, base+"/departments", map[string]any{"code": "OPS", "name": "运维部"}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create department status = %d body = %v", status, department)
	}
	departmentID := stringField(t, department, "id")
	status, position := client.request(http.MethodPost, base+"/positions", map[string]any{"code": "POS-OPS", "title": "工程师", "departmentId": departmentID}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create position status = %d body = %v", status, position)
	}
	positionID := stringField(t, position, "id")

	// The manager is an employee whose membership approves the request.
	status, managerProfile := client.request(http.MethodPost, base+"/employees", map[string]any{
		"displayName": "周经理", "workEmail": "manager@example.com",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create manager employee status = %d body = %v", status, managerProfile)
	}
	managerEmployeeID := stringField(t, managerProfile, "employeeId")
	status, managerEmployment := client.request(http.MethodPost, base+"/employments", map[string]any{
		"employeeId": managerEmployeeID, "legalEntityId": entityID,
		"departmentId": departmentID, "positionId": positionID, "hiredOn": "2026-01-05",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create manager employment status = %d body = %v", status, managerEmployment)
	}
	managerEmploymentID := stringField(t, managerEmployment, "employmentId")
	managerToken := inviteEmployeeAsMember(t, client, application, base, ownerToken, tenantID,
		"manager@example.com", "13900008881", managerEmployeeID)

	// The requester reports to the manager.
	const requesterEmail = "overtime@example.com"
	status, profile := client.request(http.MethodPost, base+"/employees", map[string]any{
		"displayName": "孙加加", "workEmail": requesterEmail,
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create employee status = %d body = %v", status, profile)
	}
	employeeID := stringField(t, profile, "employeeId")
	status, employment := client.request(http.MethodPost, base+"/employments", map[string]any{
		"employeeId": employeeID, "legalEntityId": entityID,
		"departmentId": departmentID, "positionId": positionID,
		"managerEmploymentId": managerEmploymentID, "hiredOn": "2026-03-02",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create employment status = %d body = %v", status, employment)
	}
	employmentID := stringField(t, employment, "employmentId")
	employeeToken := inviteEmployeeAsMember(t, client, application, base, ownerToken, tenantID,
		requesterEmail, "13900008888", employeeID)

	// Self-service overtime submission.
	status, overtime := doJSONBody(t, baseURL+base+"/overtime-applications", map[string]any{
		"employmentId": employmentID, "startsAt": "2026-12-05T19:00:00+08:00",
		"endsAt": "2026-12-05T22:00:00+08:00", "compensationType": "pay", "reason": "发布值守",
	}, employeeToken, map[string]string{"Idempotency-Key": "loop-ot-1"})
	if status != http.StatusCreated {
		t.Fatalf("submit overtime status = %d body = %v", status, overtime)
	}
	overtimeID := stringField(t, overtime, "applicationId")

	// Drive the outbox so the workflow consumer starts the instance.
	for pass := 0; pass < 6; pass++ {
		if _, err := application.ProcessOutboxOnce(context.Background()); err != nil {
			t.Fatalf("ProcessOutboxOnce() error = %v", err)
		}
	}
	status, started := client.request(http.MethodGet, base+"/overtime-applications/"+overtimeID, nil, employeeToken)
	if status != http.StatusOK {
		t.Fatalf("get overtime status = %d body = %v", status, started)
	}
	if started["workflowInstanceId"] == nil {
		t.Fatalf("overtime must start a workflow instance: %v", started)
	}

	// The direct manager receives the pending approval task.
	status, tasks := client.request(http.MethodGet, base+"/workflows/tasks", nil, managerToken)
	if status != http.StatusOK {
		t.Fatalf("list tasks status = %d body = %v", status, tasks)
	}
	taskID := ""
	for _, item := range tasks["items"].([]any) {
		task := item.(map[string]any)
		if task["status"] == "pending" && task["subjectId"] != nil {
			taskID = stringField(t, task, "taskId")
			break
		}
	}
	if taskID == "" {
		t.Fatalf("no pending approval task: %v", tasks["items"])
	}

	status, acted := client.request(http.MethodPost, base+"/workflows/tasks/"+taskID+"/actions/act", map[string]any{
		"actionCode": "approve", "comment": "同意",
	}, managerToken)
	if status != http.StatusOK {
		t.Fatalf("approve task status = %d body = %v", status, acted)
	}
	for pass := 0; pass < 6; pass++ {
		if _, err := application.ProcessOutboxOnce(context.Background()); err != nil {
			t.Fatalf("ProcessOutboxOnce() error = %v", err)
		}
	}
	// The second approval node belongs to the HR approver (the owner holds
	// attendance.overtime.approve).
	status, ownerTasks := client.request(http.MethodGet, base+"/workflows/tasks", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list owner tasks status = %d body = %v", status, ownerTasks)
	}
	secondTaskID := ""
	for _, item := range ownerTasks["items"].([]any) {
		task := item.(map[string]any)
		if task["status"] == "pending" {
			secondTaskID = stringField(t, task, "taskId")
			break
		}
	}
	if secondTaskID == "" {
		t.Fatalf("HR approver received no task: %v", ownerTasks["items"])
	}
	status, secondActed := client.request(http.MethodPost, base+"/workflows/tasks/"+secondTaskID+"/actions/act", map[string]any{
		"actionCode": "approve", "comment": "同意",
	}, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("approve second task status = %d body = %v", status, secondActed)
	}
	for pass := 0; pass < 6; pass++ {
		if _, err := application.ProcessOutboxOnce(context.Background()); err != nil {
			t.Fatalf("ProcessOutboxOnce() error = %v", err)
		}
	}
	status, decided := client.request(http.MethodGet, base+"/overtime-applications/"+overtimeID, nil, employeeToken)
	if status != http.StatusOK {
		t.Fatalf("get decided overtime status = %d body = %v", status, decided)
	}
	if decided["status"] != "approved" {
		t.Fatalf("approved overtime status = %v, want approved", decided["status"])
	}
	if decided["approvedMinutes"] == nil || decided["approvedMinutes"].(float64) != 180 {
		t.Fatalf("approved minutes = %v, want 180", decided["approvedMinutes"])
	}

	// The approved overtime must reach the attendance reporting pipeline: a daily
	// result anchors the employment in the month, then the monthly summary rolls
	// up the approved overtime minutes.
	status, daily := client.request(http.MethodPost, base+"/attendance/daily-results:calculate", map[string]any{
		"employmentId": employmentID, "workDate": "2026-12-05",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("calculate daily result status = %d body = %v", status, daily)
	}
	status, monthly := client.request(http.MethodPost, base+"/attendance/monthly-summaries:calculate", map[string]any{
		"year": 2026, "month": 12,
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("calculate monthly summary status = %d body = %v", status, monthly)
	}
	status, summaries := client.request(http.MethodGet, base+"/attendance/monthly-summaries?year=2026&month=12", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list monthly summaries status = %d body = %v", status, summaries)
	}
	var summary map[string]any
	for _, item := range summaries["items"].([]any) {
		candidate := item.(map[string]any)
		if candidate["employmentId"] == employmentID {
			summary = candidate
			break
		}
	}
	if summary == nil {
		t.Fatalf("monthly summary missing for employment %s: %v", employmentID, summaries["items"])
	}
	if summary["overtimeMinutes"] == nil || summary["overtimeMinutes"].(float64) != 180 {
		t.Fatalf("monthly overtime minutes = %v, want 180", summary["overtimeMinutes"])
	}
}

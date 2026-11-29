package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func confirmationEvent(t *testing.T, url, token string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("SSE status %d", res.StatusCode)
	}
	scanner := bufio.NewScanner(res.Body)
	var event string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
		if strings.HasPrefix(line, "data:") && event == "confirmation.required" {
			var payload map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data:")), &payload); err != nil {
				t.Fatal(err)
			}
			return payload
		}
	}
	t.Fatalf("no confirmation event: %v", scanner.Err())
	return nil
}

func TestHTTPAssistantReceivesLeaveApprovalOutcome(t *testing.T) {
	t.Setenv("HR_OUTBOX_INTERVAL", "1")
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	owner, base, employeeID, employmentID := startLeaveTestTenant(t, client, baseURL, "AI 审批流程验证", "13800006551")
	tenantID := strings.TrimPrefix(base, "/v1/tenants/")
	employee := inviteEmployeeAsMember(t, client, application, base, owner, tenantID, "xiaoyun@example.com", "13800006552", employeeID)
	status, rule := client.request(http.MethodPut, base+"/workflows/templates/leave_application", map[string]any{"nodes": []map[string]any{{
		"code": "review", "name": "审批", "assigneeType": "permission", "permissionCode": "workflow.task.act", "dueInHours": 24,
	}}}, owner)
	if status != http.StatusOK {
		t.Fatalf("template: %d %v", status, rule)
	}
	const month = "2026-12"
	status, account := client.request(http.MethodPost, base+"/leave-accounts", map[string]any{
		"employmentId": employmentID, "leaveTypeCode": "annual", "grantedMinutes": 4800, "periodStart": "2026-01-01", "periodEnd": month + "-31",
	}, owner)
	if status != http.StatusCreated {
		t.Fatalf("leave grant: %d %v", status, account)
	}
	status, conversation := client.request(http.MethodPost, base+"/ai/conversations", map[string]any{"title": "请假"}, employee)
	if status != http.StatusCreated {
		t.Fatalf("conversation: %d %v", status, conversation)
	}
	conversationID := stringField(t, conversation, "conversationId")
	status, created := client.requestWithHeaders(http.MethodPost, base+"/ai/conversations/"+conversationID+"/runs", map[string]any{
		"message": "提交年假 " + month + "-01T09:00:00+08:00/" + month + "-01T18:00:00+08:00",
	}, employee, map[string]string{"Idempotency-Key": "ai-leave-outcome-e2e"})
	if status != http.StatusAccepted {
		t.Fatalf("run: %d %v", status, created)
	}
	if _, err := application.AI.ProcessRunsOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	runPath := base + "/ai/runs/" + stringField(t, created, "runId")
	confirmation := confirmationEvent(t, baseURL+runPath+"/events", employee)
	status, waiting := client.request(http.MethodPost, runPath+"/confirmations/"+stringField(t, confirmation, "requestId")+"/actions/decide", map[string]any{
		"decision": "confirmed", "confirmationToken": stringField(t, confirmation, "confirmationToken"), "expectedActionHash": stringField(t, confirmation, "actionHash"),
	}, employee)
	if status != http.StatusOK || waiting["status"] != "awaiting_approval" {
		t.Fatalf("confirmed run: %d %v", status, waiting)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var taskID string
	waitForOfferDelivery(t, ctx, "Workflow did not receive the leave submission", func() bool {
		code, tasks := client.request(http.MethodGet, base+"/workflows/tasks?status=pending", nil, owner)
		items, ok := tasks["items"].([]any)
		if code != http.StatusOK || !ok || len(items) != 1 {
			return false
		}
		taskID = stringField(t, items[0].(map[string]any), "taskId")
		return true
	})
	status, decision := client.request(http.MethodPost, base+"/workflows/tasks/"+taskID+"/actions/act", map[string]any{"actionCode": "approve"}, owner)
	if status != http.StatusOK || decision["status"] != "approved" {
		t.Fatalf("decision: %d %v", status, decision)
	}
	waitForOfferDelivery(t, ctx, "Workflow outcome did not reach the AI run", func() bool {
		code, run := client.request(http.MethodGet, runPath, nil, employee)
		return code == http.StatusOK && run["status"] == "succeeded" && run["resultText"] != nil
	})
}

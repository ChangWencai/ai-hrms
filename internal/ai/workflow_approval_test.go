package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/workflow"
)

func approvalInbox(t *testing.T, env *testEnv) *inbox.Store {
	t.Helper()
	if err := env.db.AutoMigrate(&inbox.Record{}); err != nil {
		t.Fatal(err)
	}
	// Match the MySQL-only token uniqueness constraint, including Workflow gates.
	if err := env.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS test_approval_hash ON ai_approval_requests(tenant_id, confirmation_token_hash)`).Error; err != nil {
		t.Fatal(err)
	}
	store, err := inbox.NewStore(env.db, env.service.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func workflowMessage(t *testing.T, tenantID uint64, eventType, subjectType string, subjectID, instanceID uint64) messaging.Message {
	t.Helper()
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{"subjectType": subjectType, "subjectId": ids.Encode(ids.Reference, subjectID), "workflowInstanceId": ids.Encode(ids.WorkflowInst, instanceID)})
	if err != nil {
		t.Fatal(err)
	}
	return messaging.Message{Envelope: messaging.Envelope{TenantID: tenantID, EventID: eventID, Source: "urn:aihr:workflow", Type: eventType, Data: body}}
}

func confirmCorrectionWorkflow(t *testing.T, env *testEnv) (uint64, ApprovalRequest) {
	t.Helper()
	runID, requestID, token := startCorrectionConfirmation(t, env)
	view, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token)
	if err != nil || view.Status != RunAwaitingApproval || view.ResultText == nil || view.CompletedAt != nil || view.PendingConfirmation != nil {
		t.Fatalf("confirmed submission = %+v, %v", view, err)
	}
	var gate ApprovalRequest
	if err := env.db.Where("tenant_id = ? AND decision_type = ?", testTenantID, workflowGate).Order("id DESC").First(&gate).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := env.service.DecideConfirmation(env.ctx, runID, gate.ID, ConfirmationConfirmed, token); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("user could reach private Workflow gate: %v", err)
	}
	return runID, gate
}

func TestWorkflowApprovalOutcomes(t *testing.T) {
	for _, tc := range []struct{ name, event, run, decision, outbox string }{
		{"approved", workflow.EventInstanceCompleted, RunSucceeded, "approved", "com.aihr.ai.run.completed.v1"},
		{"rejected", workflow.EventInstanceRejected, RunRejected, ConfirmationRejected, "com.aihr.ai.run.rejected.v1"},
		{"cancelled", workflow.EventInstanceCancelled, RunRejected, ConfirmationRejected, "com.aihr.ai.run.rejected.v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, []string{"ai.use", "attendance.adjustment.create_self"})
			boxes := approvalInbox(t, env)
			runID, gate := confirmCorrectionWorkflow(t, env)
			deliver := func(event messaging.Message) {
				t.Helper()
				if err := env.service.HandleWorkflowEvent(context.Background(), boxes, event); err != nil {
					t.Fatal(err)
				}
			}
			deliver(workflowMessage(t, testTenantID+1, tc.event, attendance.SubjectAttendanceAdjustment, 8702, 8801))
			deliver(workflowMessage(t, testTenantID, tc.event, attendance.SubjectLeaveApplication, 8702, 8801))
			deliver(workflowMessage(t, testTenantID, workflow.EventInstanceBlocked, attendance.SubjectAttendanceAdjustment, 8702, 8801))
			deliver(workflowMessage(t, testTenantID, workflow.EventInstanceStarted, attendance.SubjectAttendanceAdjustment, 8702, 8801))
			deliver(workflowMessage(t, testTenantID, tc.event, attendance.SubjectAttendanceAdjustment, 8702, 8802))
			waiting, err := env.service.GetRun(env.ctx, runID)
			if err != nil || waiting.Status != RunAwaitingApproval {
				t.Fatalf("unrelated outcome changed run: %+v, %v", waiting, err)
			}
			result := workflowMessage(t, testTenantID, tc.event, attendance.SubjectAttendanceAdjustment, 8702, 8801)
			deliver(result)
			deliver(result)
			deliver(workflowMessage(t, testTenantID, tc.event, attendance.SubjectAttendanceAdjustment, 8702, 8801))
			deliver(workflowMessage(t, testTenantID, workflow.EventInstanceStarted, attendance.SubjectAttendanceAdjustment, 8702, 8801))
			view, err := env.service.GetRun(env.ctx, runID)
			if err != nil || view.Status != tc.run || view.CompletedAt == nil || view.ResultText == nil || view.ErrorCode != nil {
				t.Fatalf("run = %+v, %v", view, err)
			}
			gate, err = env.service.store.ApprovalRequestByID(env.ctx, testTenantID, gate.ID)
			if err != nil || gate.Status != tc.decision || gate.DecidedAt == nil {
				t.Fatalf("gate = %+v, %v", gate, err)
			}
			inv, err := env.service.store.ToolInvocationForRun(env.ctx, testTenantID, runID, gate.ToolInvocationID)
			if err != nil || inv.BusinessRefType == nil || *inv.BusinessRefType != workflowRef || inv.BusinessRefID == nil || *inv.BusinessRefID != 8801 {
				t.Fatalf("workflow ref = %+v, %v", inv, err)
			}
			var outboxCount, messages int64
			if err := env.db.Model(&outbox.Event{}).Where("tenant_id = ? AND aggregate_id = ? AND event_type = ?", testTenantID, runID, tc.outbox).Count(&outboxCount).Error; err != nil {
				t.Fatal(err)
			}
			if err := env.db.Model(&Message{}).Where("tenant_id = ? AND message_role = ?", testTenantID, RoleAssistant).Count(&messages).Error; err != nil {
				t.Fatal(err)
			}
			if outboxCount != 1 || messages != 1 || env.attendance.submitted != 1 {
				t.Fatalf("outbox=%d messages=%d writes=%d", outboxCount, messages, env.attendance.submitted)
			}
			var published outbox.Event
			if err := env.db.Where("tenant_id = ? AND aggregate_id = ? AND event_type = ?", testTenantID, runID, tc.outbox).First(&published).Error; err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal(published.PayloadJSON, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["resultMessageId"] == nil || (tc.run == RunSucceeded && payload["completedAt"] == nil) ||
				(tc.run == RunRejected && (payload["decisionType"] != "workflow_approval" || payload["rejectedAt"] == nil)) {
				t.Fatalf("incomplete outbox contract: %v", payload)
			}
		})
	}
}

type approvalStatusReader struct{ instance workflow.Instance }

func (r approvalStatusReader) StatusForSubject(context.Context, uint64, string, uint64) (workflow.Instance, bool) {
	return r.instance, true
}

func TestWorkflowApprovalReconcilesOutcomeDeliveredBeforeLink(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.adjustment.create_self"})
	boxes := approvalInbox(t, env)
	instance := workflow.Instance{TenantID: testTenantID, ID: 8801, SubjectType: attendance.SubjectAttendanceAdjustment, SubjectID: 8702, Status: workflow.InstanceCompleted}
	if err := env.service.HandleWorkflowEvent(env.ctx, boxes, workflowMessage(t, testTenantID, workflow.EventInstanceCompleted, instance.SubjectType, instance.SubjectID, instance.ID)); err != nil {
		t.Fatal(err)
	}
	runID, _ := confirmCorrectionWorkflow(t, env)
	// A delayed start must not hide the earlier terminal outcome from reconciliation.
	if err := env.service.HandleWorkflowEvent(env.ctx, boxes, workflowMessage(t, testTenantID, workflow.EventInstanceStarted, instance.SubjectType, instance.SubjectID, instance.ID)); err != nil {
		t.Fatal(err)
	}
	env.service.SetWorkflowApprovalReader(approvalStatusReader{instance})
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatal(err)
	}
	if view, err := env.service.GetRun(env.ctx, runID); err != nil || view.Status != RunSucceeded {
		t.Fatalf("view = %+v, %v", view, err)
	}
}

func TestWorkflowApprovalRollsBackInboxOnWritebackFailure(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.adjustment.create_self"})
	boxes := approvalInbox(t, env)
	runID, _ := confirmCorrectionWorkflow(t, env)
	event := workflowMessage(t, testTenantID, workflow.EventInstanceCompleted, attendance.SubjectAttendanceAdjustment, 8702, 8801)
	if err := env.db.Exec(`CREATE TRIGGER fail_workflow_message BEFORE INSERT ON ai_messages BEGIN SELECT RAISE(ABORT, 'failed workflow message'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.service.HandleWorkflowEvent(env.ctx, boxes, event); err == nil {
		t.Fatal("writeback failure was ignored")
	}
	var receipts int64
	if err := env.db.Model(&inbox.Record{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("failed outcome kept inbox receipt: %d, %v", receipts, err)
	}
	if view, err := env.service.GetRun(env.ctx, runID); err != nil || view.Status != RunAwaitingApproval {
		t.Fatalf("view = %+v, %v", view, err)
	}
	if err := env.db.Exec(`DROP TRIGGER fail_workflow_message`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.service.HandleWorkflowEvent(env.ctx, boxes, event); err != nil {
		t.Fatal(err)
	}
	if view, err := env.service.GetRun(env.ctx, runID); err != nil || view.Status != RunSucceeded {
		t.Fatalf("view = %+v, %v", view, err)
	}
}

func TestWorkflowApprovalDoesNotReviveCancelledAssistant(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.adjustment.create_self"})
	boxes := approvalInbox(t, env)
	runID, gate := confirmCorrectionWorkflow(t, env)
	if view, err := env.service.CancelRun(env.ctx, runID, "USER_CANCELLED"); err != nil || view.Status != RunCancelled {
		t.Fatalf("cancel = %+v, %v", view, err)
	}
	event := workflowMessage(t, testTenantID, workflow.EventInstanceCompleted, attendance.SubjectAttendanceAdjustment, 8702, 8801)
	if err := env.service.HandleWorkflowEvent(env.ctx, boxes, event); err != nil {
		t.Fatal(err)
	}
	if view, err := env.service.GetRun(env.ctx, runID); err != nil || view.Status != RunCancelled {
		t.Fatalf("late completion changed cancelled run = %+v, %v", view, err)
	}
	if gate, err := env.service.store.ApprovalRequestByID(env.ctx, testTenantID, gate.ID); err != nil || gate.Status != "cancelled" {
		t.Fatalf("cancelled gate = %+v, %v", gate, err)
	}
}

func TestLeaveApprovalThroughWorkflowSubscription(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.create_self"})
	boxes := approvalInbox(t, env)
	broker := messaging.NewMemoryBroker()
	t.Cleanup(func() { _ = broker.Close() })
	if err := env.service.SubscribeWorkflowEvents(env.ctx, broker, boxes); err != nil {
		t.Fatal(err)
	}
	env.service.gateway = fixedToolPlan{{Code: ToolLeaveSubmit, Arguments: map[string]any{
		"leaveTypeCode": "annual", "startAt": "2026-12-01T09:00:00+08:00", "endAt": "2026-12-01T18:00:00+08:00", "reason": "年假",
	}}}
	runID := queueToolTestRun(t, env, "leave-approval")
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatal(err)
	}
	events, err := env.service.RunEvents(env.ctx, runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var token, encodedRequestID string
	for _, event := range events {
		if event.EventType == "confirmation.required" {
			body, err := env.service.EventPayload(event)
			if err != nil {
				t.Fatal(err)
			}
			var data struct{ ConfirmationToken, RequestID string }
			if err := json.Unmarshal([]byte(body), &data); err != nil {
				t.Fatal(err)
			}
			token, encodedRequestID = data.ConfirmationToken, data.RequestID
		}
	}
	requestID, err := ids.Decode(ids.Approval, encodedRequestID)
	if err != nil {
		t.Fatal(err)
	}
	if view, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); err != nil || view.Status != RunAwaitingApproval {
		t.Fatalf("confirm = %+v, %v", view, err)
	}
	run, err := env.service.store.RunByID(env.ctx, testTenantID, runID)
	if err != nil {
		t.Fatal(err)
	}
	manifestPlaintext, err := env.service.cipher.Decrypt(run.ContextManifestCiphertext)
	if err != nil {
		t.Fatal(err)
	}
	var manifest contextManifest
	if err := json.Unmarshal(manifestPlaintext, &manifest); err != nil {
		t.Fatal(err)
	}
	if !containsContextSource(manifest.Sources, "attendance.leave_application", ids.Encode(ids.LeaveApp, 8701)) {
		t.Fatalf("manifest does not identify the submitted leave application: %+v", manifest.Sources)
	}
	manifestHash := sha256.Sum256(manifestPlaintext)
	if !bytes.Equal(run.ContextManifestHash, manifestHash[:]) {
		t.Fatal("persisted context manifest hash does not match")
	}
	message := workflowMessage(t, testTenantID, workflow.EventInstanceCompleted, attendance.SubjectLeaveApplication, 8701, 8802)
	message.Envelope.AggregateVersion = 1
	if err := broker.Publish(env.ctx, message.Envelope); err != nil {
		t.Fatal(err)
	}
	if view, err := env.service.GetRun(env.ctx, runID); err != nil || view.Status != RunSucceeded {
		t.Fatalf("run = %+v, %v", view, err)
	}
}

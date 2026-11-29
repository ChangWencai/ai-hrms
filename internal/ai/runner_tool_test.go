package ai

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

type fixedToolPlan []ToolCall

func (p fixedToolPlan) Plan(context.Context, PlanRequest) (PlanResponse, error) {
	return PlanResponse{ToolCalls: p}, nil
}

func queueToolTestRun(t *testing.T, env *testEnv, key string) uint64 {
	t.Helper()
	conversation, err := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	if err != nil {
		t.Fatal(err)
	}
	conversationID, err := ids.Decode(ids.Conversation, conversation.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	result, err := env.service.CreateRun(env.ctx, CreateRunInput{ConversationID: conversationID, Message: "test tools"}, key)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := ids.Decode(ids.Run, result.RunID)
	if err != nil {
		t.Fatal(err)
	}
	return runID
}

func TestRunnerPersistsToolCallsAgainstRunStep(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.read_self"})
	// The SQLite test models omit the composite FK in the MySQL baseline.
	if err := env.db.Exec(`CREATE TRIGGER check_invocation_step BEFORE INSERT ON ai_tool_invocations
  WHEN NOT EXISTS (SELECT 1 FROM ai_agent_run_steps WHERE tenant_id = NEW.tenant_id AND id = NEW.agent_run_step_id)
  BEGIN SELECT RAISE(ABORT, 'missing invocation step'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Exec(`CREATE UNIQUE INDEX check_invocation_call ON ai_tool_invocations(tenant_id, agent_run_step_id, call_no)`).Error; err != nil {
		t.Fatal(err)
	}
	env.service.gateway = fixedToolPlan{{Code: ToolAttendanceRecords}, {Code: ToolKnowledgeSearch}, {Code: ToolAttendanceExceptions}, {Code: ToolAdjustmentSubmit}}
	runID := queueToolTestRun(t, env, "read-run")
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatal(err)
	}
	var steps []RunStep
	if err := env.db.Where("tenant_id = ? AND agent_run_id = ?", testTenantID, runID).Find(&steps).Error; err != nil {
		t.Fatal(err)
	}
	var calls []ToolInvocation
	if err := env.db.Where("tenant_id = ?", testTenantID).Order("call_no").Find(&calls).Error; err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || len(calls) != 3 {
		t.Fatalf("got %d steps and %d invocations", len(steps), len(calls))
	}
	for i, status := range []string{"completed", "failed", "completed"} {
		if calls[i].AgentRunStepID != steps[0].ID || calls[i].CallNo != uint16(i+1) || calls[i].Status != status {
			t.Fatalf("invocation %d: step=%d call=%d status=%s", i, calls[i].AgentRunStepID, calls[i].CallNo, calls[i].Status)
		}
	}
}

type capturedCorrection struct {
	stubAttendance
	input attendance.SubmitAdjustmentInput
	meta  attendance.RequestMeta
	actor tenant.Context
}

func (s *capturedCorrection) SubmitAdjustment(ctx context.Context, input attendance.SubmitAdjustmentInput, meta attendance.RequestMeta) (attendance.AttendanceAdjustmentView, error) {
	s.input, s.meta = input, meta
	s.actor, _ = tenant.FromContext(ctx)
	return s.stubAttendance.SubmitAdjustment(ctx, input, meta)
}

func startCorrectionConfirmation(t *testing.T, env *testEnv) (uint64, uint64, string) {
	t.Helper()
	env.service.gateway = fixedToolPlan{{Code: ToolAttendanceRecords}, {Code: ToolAdjustmentSubmit, Arguments: map[string]any{
		"punchType": "out", "punchAt": "2026-11-28T18:00:00+08:00", "reason": "漏打卡",
	}}}
	runID := queueToolTestRun(t, env, "correction-run")
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatal(err)
	}
	events, err := env.service.RunEvents(env.ctx, runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.EventType != "confirmation.required" {
			continue
		}
		payload, err := env.service.EventPayload(event)
		if err != nil {
			t.Fatal(err)
		}
		var data struct {
			RequestID         string
			ConfirmationToken string
		}
		if err := json.Unmarshal([]byte(payload), &data); err != nil {
			t.Fatal(err)
		}
		requestID, err := ids.Decode(ids.Approval, data.RequestID)
		if err != nil || data.ConfirmationToken == "" {
			t.Fatalf("invalid confirmation event: %v", err)
		}
		return runID, requestID, data.ConfirmationToken
	}
	t.Fatal("confirmation event missing")
	return 0, 0, ""
}

func TestRunnerConfirmsOriginalAttendanceCorrection(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.read_self", "attendance.adjustment.create_self"})
	domain := &capturedCorrection{}
	env.service.attendance = domain
	runID, requestID, token := startCorrectionConfirmation(t, env)
	view, err := env.service.GetRun(env.ctx, runID)
	if err != nil || view.PendingConfirmation == nil || view.PendingConfirmation.ToolCode != ToolAdjustmentSubmit {
		t.Errorf("wrong confirmation tool: %+v / %v", view.PendingConfirmation, err)
	}
	if domain.submitted != 0 {
		t.Fatal("write before confirmation")
	}
	actor, err := tenant.FromContext(env.ctx)
	if err != nil {
		t.Fatal(err)
	}
	actor.PolicyVersion = "current-policy"
	view, err = env.service.DecideConfirmation(tenant.WithContext(env.ctx, actor), runID, requestID, ConfirmationConfirmed, token)
	if err != nil || view.Status != RunAwaitingApproval {
		t.Fatalf("confirm: %s / %v", view.Status, err)
	}
	if domain.submitted != 1 || domain.input.PunchType != "out" || domain.input.PunchAt != "2026-11-28T18:00:00+08:00" || domain.input.Reason != "漏打卡" || domain.input.EmploymentID != 0 || domain.input.OriginalPunchID != 0 {
		t.Fatalf("wrong domain dispatch: count=%d input=%+v", domain.submitted, domain.input)
	}
	var calls []ToolInvocation
	if err := env.db.Where("tenant_id = ?", testTenantID).Order("call_no").Find(&calls).Error; err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0].AgentRunStepID == 0 || calls[0].AgentRunStepID != calls[1].AgentRunStepID || calls[1].CallNo != 2 || calls[1].Status != "completed" || calls[1].PolicyVersion != actor.PolicyVersion || domain.actor.UserID != testUserID || domain.actor.AIRunID != runID || domain.actor.AIToolInvocationID != calls[1].ID || domain.meta.IdempotencyKey != calls[1].IdempotencyKey {
		t.Fatalf("confirmation did not reuse stored invocation and verified actor: calls=%d actor=%+v", len(calls), domain.actor)
	}
}

func TestRunnerRechecksConfirmationAccessAndResources(t *testing.T) {
	for _, scenario := range []string{"revoked permission", "disabled tool", "disabled binding", "another run", "cancelled run", "changed action", "stale client hash"} {
		t.Run(scenario, func(t *testing.T) {
			env := newTestEnv(t, []string{"ai.use", "attendance.leave.create_self", "attendance.adjustment.create_self"})
			runID, requestID, token := startCorrectionConfirmation(t, env)
			switch scenario {
			case "revoked permission":
				env.service.identity = stubIdentity{permissions: []string{"ai.use", "attendance.leave.create_self"}}
			case "disabled tool", "disabled binding":
				tools, err := env.service.store.ToolsByCodes(env.ctx, testTenantID, []string{ToolAdjustmentSubmit})
				if err != nil {
					t.Fatal(err)
				}
				toolID := tools[ToolAdjustmentSubmit].ID
				if scenario == "disabled tool" {
					err = env.db.Model(&Tool{}).Where("tenant_id = ? AND id = ?", testTenantID, toolID).Update("status", "disabled").Error
				} else {
					err = env.db.Model(&AgentTool{}).Where("tenant_id = ? AND tool_id = ?", testTenantID, toolID).Update("enabled", false).Error
				}
				if err != nil {
					t.Fatal(err)
				}
			case "another run":
				runID = queueToolTestRun(t, env, "other-run")
				if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
					t.Fatal(err)
				}
			case "cancelled run":
				if _, err := env.service.CancelRun(env.ctx, runID, "USER_CANCELLED"); err != nil {
					t.Fatal(err)
				}
			case "changed action":
				if err := env.db.Model(&ApprovalRequest{}).Where("tenant_id = ? AND id = ?", testTenantID, requestID).Update("action_hash", make([]byte, 32)).Error; err != nil {
					t.Fatal(err)
				}
			}
			want := "PERMISSION_DENIED"
			if scenario == "another run" {
				want = "RESOURCE_NOT_FOUND"
			}
			if scenario == "cancelled run" {
				want = "INVALID_STATE_TRANSITION"
			}
			expectedActionHash := ""
			if scenario == "stale client hash" {
				expectedActionHash = "stale"
			}
			if _, err := env.service.decideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token, expectedActionHash); !apperr.Is(err, want) {
				t.Errorf("confirm error = %v, want %s", err, want)
			}
			if env.attendance.submitted != 0 {
				t.Fatal("unauthorized domain dispatch")
			}
		})
	}
}

type blockingCorrection struct {
	stubAttendance
	entered chan struct{}
	release chan struct{}
}

func (s *blockingCorrection) SubmitAdjustment(ctx context.Context, input attendance.SubmitAdjustmentInput, meta attendance.RequestMeta) (attendance.AttendanceAdjustmentView, error) {
	// A second dispatch returns immediately so a duplicate is observable.
	select {
	case <-s.entered:
		return attendance.AttendanceAdjustmentView{}, apperr.Internal
	default:
		close(s.entered)
	}
	<-s.release
	return s.stubAttendance.SubmitAdjustment(ctx, input, meta)
}

func TestRunnerClaimsConfirmationBeforeDomainWrite(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.adjustment.create_self"})
	domain := &blockingCorrection{entered: make(chan struct{}), release: make(chan struct{})}
	env.service.attendance = domain
	runID, requestID, token := startCorrectionConfirmation(t, env)
	first := make(chan error, 1)
	go func() {
		_, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token)
		first <- err
	}()
	select {
	case <-domain.entered:
	case err := <-first:
		t.Fatalf("first decision did not dispatch: %v", err)
	case <-time.After(5 * time.Second):
		close(domain.release)
		t.Fatal("first decision did not reach domain")
	}
	_, secondErr := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token)
	close(domain.release)
	if err := <-first; err != nil {
		t.Fatalf("first decision failed: %v", err)
	}
	if !apperr.Is(secondErr, "INVALID_STATE_TRANSITION") || domain.submitted != 1 {
		t.Fatalf("second decision error = %v, successful writes = %d", secondErr, domain.submitted)
	}
}

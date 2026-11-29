package ai

import (
	"context"
	"errors"
	"testing"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/tenant"
)

type liveToolSettings struct {
	iam.AISettingsView
	err      error
	tenantID uint64
}

func (s *liveToolSettings) GetAISettings(ctx context.Context) (iam.AISettingsView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return iam.AISettingsView{}, err
	}
	s.tenantID = actor.TenantID
	return s.AISettingsView, s.err
}

type plannerFunc func(context.Context, PlanRequest) (PlanResponse, error)

func (p plannerFunc) Plan(ctx context.Context, req PlanRequest) (PlanResponse, error) {
	return p(ctx, req)
}

func TestRunnerFiltersToolsAndRechecksLiveFlagsAfterPlanning(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.read_self"})
	settings := &liveToolSettings{AISettingsView: iam.AISettingsView{Features: map[string]bool{"policy_qa": false, "knowledgeQa": true}, PolicyVersion: "1"}}
	env.service.aiSettings = settings
	env.service.gateway = plannerFunc(func(_ context.Context, req PlanRequest) (PlanResponse, error) {
		if _, ok := toolByCode(req.Tools, ToolKnowledgeSearch); ok {
			t.Error("disabled knowledge tool was offered to the model")
		}
		if _, ok := toolByCode(req.Tools, ToolAttendanceRecords); !ok {
			t.Error("enabled attendance tool was not offered to the model")
		}
		settings.Features[ToolAttendanceRecords] = false
		settings.PolicyVersion = "2"
		return PlanResponse{ToolCalls: []ToolCall{{Code: ToolKnowledgeSearch}, {Code: ToolAttendanceRecords}, {Code: ToolAttendanceExceptions}}}, nil
	})
	runID := queueToolTestRun(t, env, "live-tool-flags")
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatal(err)
	}
	run, err := env.service.GetRun(env.ctx, runID)
	if err != nil || run.Status != RunSucceeded || settings.tenantID != testTenantID {
		t.Fatalf("run = %+v, settings tenant = %d, error = %v", run, settings.tenantID, err)
	}
	var invocations []ToolInvocation
	if err := env.db.Where("tenant_id = ?", testTenantID).Find(&invocations).Error; err != nil {
		t.Fatal(err)
	}
	if len(invocations) != 1 || invocations[0].CallNo != 3 || invocations[0].PolicyVersion != "2" {
		t.Fatalf("invocations = %+v", invocations)
	}
	var denied GuardrailEvent
	if err := env.db.Where("tenant_id = ? AND agent_run_id = ? AND policy_code = ? AND decision = ?", testTenantID, runID, ToolAttendanceRecords, "blocked").First(&denied).Error; err != nil {
		t.Fatalf("missing guardrail: %v", err)
	}
}

func TestRunnerConfirmationRequiresLiveToolPolicy(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.adjustment.create_self"})
	settings := &liveToolSettings{AISettingsView: iam.AISettingsView{PolicyVersion: "1"}}
	env.service.aiSettings = settings
	runID, requestID, token := startCorrectionConfirmation(t, env)
	settings.Features = map[string]bool{"write_tools": false}
	if _, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("disabled confirmation = %v", err)
	}
	settings.Features["write_tools"] = true
	settings.err = errors.New("settings service unavailable")
	if _, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); !apperr.Is(err, apperr.DependencyUnavailable.Code) {
		t.Fatalf("confirmation with unavailable policy = %v", err)
	}
	if env.attendance.submitted != 0 {
		t.Fatal("write ran without current policy")
	}
	settings.err = nil
	settings.PolicyVersion = "2"
	if run, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); err != nil || run.Status != RunAwaitingApproval || env.attendance.submitted != 1 {
		t.Fatalf("enabled confirmation = %s, writes = %d, error = %v", run.Status, env.attendance.submitted, err)
	}
}

func TestRunnerDoesNotPlanWhenToolPolicyUnavailable(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	env.service.aiSettings = &liveToolSettings{err: errors.New("settings service unavailable")}
	gateway := &countingPlanner{}
	env.service.gateway = gateway
	runID := queueToolTestRun(t, env, "unavailable-tool-policy")
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatal(err)
	}
	run, err := env.service.GetRun(env.ctx, runID)
	if err != nil || run.Status != RunFailed || gateway.calls != 0 {
		t.Fatalf("run = %s, planner calls = %d, error = %v", run.Status, gateway.calls, err)
	}
}

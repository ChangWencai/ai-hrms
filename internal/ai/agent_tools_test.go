package ai

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestAgentToolBindingsFollowCatalogue covers the published-agent contract: an
// agent version must bind concrete tool records (ai_agent_tools), and the
// binding set must be reconciled with the code catalogue so existing tenants get
// newly added tools without losing the ability to audit which tool ran.
func TestAgentToolBindingsFollowCatalogue(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})

	version, err := environment.service.store.ActiveAgentVersion(ctx, testTenantID)
	if err != nil {
		t.Fatalf("active version: %v", err)
	}
	bound, err := environment.service.store.AgentToolIDs(ctx, testTenantID, version.ID)
	if err != nil {
		t.Fatalf("bound tools: %v", err)
	}
	if len(bound) == 0 {
		t.Fatal("provisioned agent version must bind its tools")
	}
	// Every built-in tool must be bound exactly once.
	if len(bound) != len(builtinToolCodes()) {
		t.Fatalf("bound %d tools, want %d", len(bound), len(builtinToolCodes()))
	}
	unique := map[uint64]struct{}{}
	for _, id := range bound {
		if _, ok := unique[id]; ok {
			t.Fatalf("duplicate binding for tool id %d", id)
		}
		unique[id] = struct{}{}
	}

	// Simulate a tool added after the agent version was published: drop both the
	// tool row and its binding, then reconcile.
	var target Tool
	if err := environment.service.store.DB().WithContext(ctx).
		Where("tenant_id = ? AND tool_code = ?", testTenantID, ToolPayslipSelf).
		First(&target).Error; err != nil {
		t.Fatalf("load tool: %v", err)
	}
	if err := environment.service.store.DB().WithContext(ctx).
		Where("tenant_id = ? AND tool_id = ?", testTenantID, target.ID).
		Delete(&AgentTool{}).Error; err != nil {
		t.Fatalf("delete binding: %v", err)
	}
	if err := environment.service.store.DB().WithContext(ctx).
		Where("tenant_id = ? AND id = ?", testTenantID, target.ID).
		Delete(&Tool{}).Error; err != nil {
		t.Fatalf("delete tool: %v", err)
	}

	if err := environment.service.EnsureTools(ctx, testTenantID); err != nil {
		t.Fatalf("ensure tools: %v", err)
	}
	rebound, err := environment.service.store.AgentToolIDs(ctx, testTenantID, version.ID)
	if err != nil {
		t.Fatalf("bound tools after reconcile: %v", err)
	}
	if len(rebound) != len(builtinToolCodes()) {
		t.Fatalf("after reconcile bound %d tools, want %d", len(rebound), len(builtinToolCodes()))
	}

	// Reconciliation must be idempotent: no duplicate bindings pile up.
	if err := environment.service.EnsureTools(ctx, testTenantID); err != nil {
		t.Fatalf("ensure tools again: %v", err)
	}
	again, err := environment.service.store.AgentToolIDs(ctx, testTenantID, version.ID)
	if err != nil {
		t.Fatalf("bound tools after second reconcile: %v", err)
	}
	if len(again) != len(rebound) {
		t.Fatalf("second reconcile changed bindings: %d -> %d", len(rebound), len(again))
	}
}

func TestRunnerPlannerFailsClosedOnToolBindings(t *testing.T) {
	for _, scenario := range []string{"catalogue lookup fails", "no active tool matches", "all bindings disabled", "one enabled binding", "legacy unbound"} {
		t.Run(scenario, func(t *testing.T) {
			env := newTestEnv(t, []string{"ai.use", "attendance.leave.read_self"})
			runID := queueToolTestRun(t, env, "binding-check")
			bindings := env.db.Model(&AgentTool{}).Where("tenant_id = ?", testTenantID)
			var err error
			switch scenario {
			case "catalogue lookup fails":
				err = env.db.Migrator().DropTable(&Tool{})
			case "no active tool matches":
				err = env.db.Model(&Tool{}).Where("tenant_id = ?", testTenantID).Update("status", "disabled").Error
			case "all bindings disabled":
				err = bindings.Update("enabled", false).Error
			case "one enabled binding":
				knowledge := env.db.Model(&Tool{}).Select("id").Where("tenant_id = ? AND tool_code = ?", testTenantID, ToolKnowledgeSearch)
				err = bindings.Where("tool_id NOT IN (?)", knowledge).Update("enabled", false).Error
			case "legacy unbound":
				err = bindings.Delete(&AgentTool{}).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			planned := 0
			var offered []string
			env.service.gateway = plannerFunc(func(_ context.Context, req PlanRequest) (PlanResponse, error) {
				planned++
				for _, spec := range req.Tools {
					offered = append(offered, spec.Code)
				}
				return PlanResponse{}, nil
			})
			if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
				t.Fatal(err)
			}
			view, err := env.service.GetRun(env.ctx, runID)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "catalogue lookup fails":
				if planned != 0 || view.Status != RunFailed {
					t.Fatalf("planner calls = %d, run = %s; want no planning and failed run", planned, view.Status)
				}
			case "one enabled binding":
				if planned != 1 || len(offered) != 1 || offered[0] != ToolKnowledgeSearch {
					t.Fatalf("planner calls = %d, offered = %v; want only knowledge search", planned, offered)
				}
			case "legacy unbound":
				if planned != 1 || len(offered) < 2 {
					t.Fatalf("legacy planner calls = %d, offered = %v; want permitted catalogue tools", planned, offered)
				}
			default:
				if planned != 1 || len(offered) != 0 || view.Status != RunSucceeded {
					t.Fatalf("planner calls = %d, offered = %v, run = %s; want no tools", planned, offered, view.Status)
				}
			}
		})
	}
}

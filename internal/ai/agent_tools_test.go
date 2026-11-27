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

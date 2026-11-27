package ai

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestEnsureToolsBackfillsMissingCatalogueRows covers tenants provisioned before a
// tool existed. ai_tool_invocations.tool_id is a foreign key to ai_tools, so a
// missing row makes the tool call fail instead of merely losing audit detail.
func TestEnsureToolsBackfillsMissingCatalogueRows(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})

	// Simulate an older tenant by deleting one catalogue row.
	if err := environment.service.store.DB().WithContext(ctx).
		Where("tenant_id = ? AND tool_code = ?", testTenantID, ToolLeaveBalance).
		Delete(&Tool{}).Error; err != nil {
		t.Fatalf("delete tool: %v", err)
	}
	// Read the store directly: toolIDs reconciles, so it cannot observe the gap.
	before, err := environment.service.store.ToolCodesForTenant(ctx, testTenantID, builtinToolCodes())
	if err != nil {
		t.Fatalf("read catalogue: %v", err)
	}
	if _, ok := before[ToolLeaveBalance]; ok {
		t.Fatalf("tool row should be missing before reconciliation")
	}
	if _, ok := before[ToolKnowledgeSearch]; !ok {
		t.Fatalf("existing tools must stay in the catalogue: %v", before)
	}
	beforeIDs, err := environment.service.store.ToolsByCodes(ctx, testTenantID, builtinToolCodes())
	if err != nil {
		t.Fatalf("read tools: %v", err)
	}

	// Reconciling restores the missing row without touching the others.
	if err := environment.service.EnsureTools(ctx, testTenantID); err != nil {
		t.Fatalf("ensure tools: %v", err)
	}
	after := environment.service.toolIDs(ctx, testTenantID)
	if after[ToolLeaveBalance] == 0 {
		t.Fatalf("missing tool was not backfilled: %v", after)
	}
	if after[ToolKnowledgeSearch] != beforeIDs[ToolKnowledgeSearch].ID {
		t.Fatalf("existing tool id changed: %d -> %d", beforeIDs[ToolKnowledgeSearch].ID, after[ToolKnowledgeSearch])
	}

	// Every built-in tool must resolve to a real row, which is what the foreign
	// key on ai_tool_invocations requires.
	for _, code := range builtinToolCodes() {
		if after[code] == 0 {
			t.Fatalf("tool %q has no catalogue row", code)
		}
	}

	// Reconciliation is idempotent.
	if err := environment.service.EnsureTools(ctx, testTenantID); err != nil {
		t.Fatalf("ensure tools again: %v", err)
	}
	again := environment.service.toolIDs(ctx, testTenantID)
	if len(again) != len(after) {
		t.Fatalf("second reconciliation changed the catalogue: %d -> %d", len(after), len(again))
	}
}

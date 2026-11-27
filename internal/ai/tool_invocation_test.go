package ai

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestListToolInvocationsExposesGovernanceRecords covers AI governance: tool
// invocations record which tool ran with which authorization decision, but the
// records had no read API, so tool usage could not be audited.
func TestListToolInvocationsExposesGovernanceRecords(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	service := environment.service

	var tool Tool
	if err := service.store.DB().WithContext(ctx).
		Where("tenant_id = ? AND tool_code = ?", testTenantID, ToolKnowledgeSearch).
		First(&tool).Error; err != nil {
		t.Fatalf("load tool: %v", err)
	}
	runID, err := service.store.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	stepID, err := service.store.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	now := time.Now().UTC()
	if err := service.store.DB().WithContext(ctx).Create(&RunStep{
		TenantID: testTenantID, ID: stepID, AgentRunID: runID, StepNo: 1,
		StepType: "tool", Status: "succeeded", StartedAt: &now, CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create step: %v", err)
	}
	invocationID, err := service.store.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	if err := service.store.DB().WithContext(ctx).Create(&ToolInvocation{
		TenantID: testTenantID, ID: invocationID, AgentRunStepID: stepID, ToolID: tool.ID, CallNo: 1,
		PermissionCode: "knowledge.document.read", PermissionDecision: "granted",
		PolicyVersion: "1", RiskLevel: RiskL1, Status: "succeeded",
		IdempotencyKey: "gov-" + ToolKnowledgeSearch, StartedAt: &now, CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create invocation: %v", err)
	}

	views, err := service.ListToolInvocations(ctx, "", 20)
	if err != nil {
		t.Fatalf("list invocations: %v", err)
	}
	if len(views) != 1 {
		t.Fatalf("invocations = %d, want 1", len(views))
	}
	view := views[0]
	if view.ToolCode != ToolKnowledgeSearch {
		t.Fatalf("tool code = %q", view.ToolCode)
	}
	if view.PermissionDecision != "granted" || view.RiskLevel != RiskL1 {
		t.Fatalf("decision/risk = %q/%q", view.PermissionDecision, view.RiskLevel)
	}
	if view.Status != "succeeded" || view.InvocationID == "" {
		t.Fatalf("status/id = %q/%q", view.Status, view.InvocationID)
	}

	// Status filtering narrows the result set.
	if filtered, err := service.ListToolInvocations(ctx, "failed", 20); err != nil || len(filtered) != 0 {
		t.Fatalf("failed filter returned %d rows (err=%v)", len(filtered), err)
	}
}

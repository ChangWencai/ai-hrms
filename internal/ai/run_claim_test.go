package ai

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestClaimRunIsExclusive guards the run claim: the API and the worker both poll
// for queued runs, so an unconditional status update would let both execute the
// same run (two model calls, two billing records, duplicated messages).
func TestClaimRunIsExclusive(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	store := environment.service.store

	runID, err := store.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	version, err := store.ActiveAgentVersion(ctx, testTenantID)
	if err != nil {
		t.Fatalf("active version: %v", err)
	}
	conversationID, err := store.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	if err := store.CreateConversation(nil, Conversation{
		TenantID: testTenantID, ID: conversationID, ChannelCode: "web",
		Status: "active", OwnerMembershipID: testMembershipID,
	}); err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	now := time.Now().UTC()
	if err := store.CreateRun(nil, Run{
		TenantID: testTenantID, ID: runID, ConversationID: conversationID,
		AgentVersionID: version.ID, InitiatingMembershipID: testMembershipID,
		TaskType: TaskTypeGeneral, IdempotencyKey: "claim-test-1",
		ConfigurationHash: version.ConfigurationHash, Status: RunQueued, MaxRetries: 2,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create run: %v", err)
	}

	// First claim wins.
	claimed, err := store.ClaimRun(nil, testTenantID, runID, now, now.Add(-staleRunAge))
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if !claimed {
		t.Fatal("first claim must succeed")
	}
	// A second process must not be able to take a fresh running run.
	claimed, err = store.ClaimRun(nil, testTenantID, runID, now.Add(time.Second), now.Add(-staleRunAge))
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if claimed {
		t.Fatal("second claim must fail while the run is fresh")
	}
	// A stale running run may be taken over so a crashed process does not strand it.
	staleBefore := now.Add(time.Minute)
	claimed, err = store.ClaimRun(nil, testTenantID, runID, now.Add(10*time.Minute), staleBefore)
	if err != nil {
		t.Fatalf("stale claim: %v", err)
	}
	if !claimed {
		t.Fatal("stale run must be reclaimable")
	}
	// Finished runs are never re-claimed.
	claimed, err = store.ClaimRun(nil, testTenantID, runID, now.Add(20*time.Minute), staleBefore)
	if err != nil {
		t.Fatalf("finished claim: %v", err)
	}
	if claimed {
		t.Fatal("running run with fresh started_at must not be re-claimed")
	}
}

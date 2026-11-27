package ai

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestCreateConversationStampsRetention guards the retention deadline: without it
// the retention job never matches the conversation and sensitive message content
// is kept forever.
func TestCreateConversationStampsRetention(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})

	// Default test environment has no retention configured: no deadline.
	view, err := environment.service.CreateConversation(ctx, CreateConversationInput{Channel: "web"})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	conversationID, err := idsDecodeConversation(view.ConversationID)
	if err != nil {
		t.Fatalf("decode conversation: %v", err)
	}
	stored, err := environment.service.store.ConversationByID(ctx, testTenantID, conversationID)
	if err != nil {
		t.Fatalf("load conversation: %v", err)
	}
	if stored.RetentionUntil != nil {
		t.Fatalf("retention must be unset when the window is disabled: %v", stored.RetentionUntil)
	}

	// With a window configured the deadline is stamped at creation.
	environment.service.conversationRetention = 30 * 24 * time.Hour
	view, err = environment.service.CreateConversation(ctx, CreateConversationInput{Channel: "mobile"})
	if err != nil {
		t.Fatalf("create conversation with retention: %v", err)
	}
	conversationID, err = idsDecodeConversation(view.ConversationID)
	if err != nil {
		t.Fatalf("decode conversation: %v", err)
	}
	stored, err = environment.service.store.ConversationByID(ctx, testTenantID, conversationID)
	if err != nil {
		t.Fatalf("load conversation: %v", err)
	}
	if stored.RetentionUntil == nil {
		t.Fatal("retention deadline must be stamped when a window is configured")
	}
	want := time.Now().UTC().Add(30 * 24 * time.Hour)
	if diff := stored.RetentionUntil.Sub(want); diff > time.Hour || diff < -time.Hour {
		t.Fatalf("retention deadline = %v, want about %v", stored.RetentionUntil, want)
	}

	// The stamped conversation becomes purgeable once the window passes.
	expired := time.Now().UTC().Add(-time.Hour)
	if err := environment.service.store.DB().Model(&Conversation{}).
		Where("tenant_id = ? AND id = ?", testTenantID, conversationID).
		Update("retention_until", expired).Error; err != nil {
		t.Fatalf("expire conversation: %v", err)
	}
	stats, err := environment.service.PurgeExpired(ctx, 100)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if stats.Conversations != 1 {
		t.Fatalf("purged conversations = %d, want 1", stats.Conversations)
	}
}

// idsDecodeConversation decodes an opaque conversation identifier.
func idsDecodeConversation(encoded string) (uint64, error) {
	return ids.Decode(ids.Conversation, encoded)
}

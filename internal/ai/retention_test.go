package ai

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestPurgeExpiredRemovesOnlyExpiredData guards the retention rules: expired run
// events, memory items and past-retention conversations (with their messages) are
// removed, while fresh data and business records are kept.
func TestPurgeExpiredRemovesOnlyExpiredData(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	service := environment.service
	db := service.store.DB()
	now := time.Now().UTC()
	past := now.Add(-48 * time.Hour)
	future := now.Add(48 * time.Hour)

	newConversation := func(retention *time.Time) uint64 {
		id, err := service.store.NewID()
		if err != nil {
			t.Fatalf("new id: %v", err)
		}
		if err := service.store.CreateConversation(nil, Conversation{
			TenantID: testTenantID, ID: id, ChannelCode: "web", Status: "active",
			OwnerMembershipID: testMembershipID, RetentionUntil: retention,
		}); err != nil {
			t.Fatalf("create conversation: %v", err)
		}
		return id
	}
	expiredConversation := newConversation(&past)
	activeConversation := newConversation(&future)

	addMessage := func(conversationID uint64) {
		id, err := service.store.NewID()
		if err != nil {
			t.Fatalf("new id: %v", err)
		}
		if err := service.store.CreateMessage(nil, Message{
			TenantID: testTenantID, ID: id, ConversationID: conversationID,
			SequenceNo: 1, MessageRole: "user", ContentType: "text",
			ContentCiphertext: []byte("cipher"),
		}); err != nil {
			t.Fatalf("create message: %v", err)
		}
	}
	addMessage(expiredConversation)
	addMessage(activeConversation)

	addRunEvent := func(expiresAt *time.Time, sequence uint64) {
		id, err := service.store.NewID()
		if err != nil {
			t.Fatalf("new id: %v", err)
		}
		if err := db.Create(&RunEvent{
			TenantID: testTenantID, ID: id, AgentRunID: 1, SequenceNo: sequence,
			EventType: "run.status", PayloadCiphertext: []byte("c"),
			PayloadHash: make([]byte, 32), ExpiresAt: expiresAt, CreatedAt: now,
		}).Error; err != nil {
			t.Fatalf("create run event: %v", err)
		}
	}
	addRunEvent(&past, 1)
	addRunEvent(&future, 2)

	addMemory := func(expiresAt *time.Time) {
		id, err := service.store.NewID()
		if err != nil {
			t.Fatalf("new id: %v", err)
		}
		if err := db.Create(&MemoryItem{
			TenantID: testTenantID, ID: id, RetentionPolicyCode: "default",
			ContentCiphertext: []byte("c"), Status: "active",
			ExpiresAt: expiresAt, CreatedAt: now,
		}).Error; err != nil {
			t.Fatalf("create memory item: %v", err)
		}
	}
	addMemory(&past)
	addMemory(&future)

	stats, err := service.PurgeExpired(ctx, 100)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if stats.Conversations != 1 || stats.Messages != 1 {
		t.Fatalf("conversation purge stats = %+v", stats)
	}
	if stats.RunEvents != 1 || stats.MemoryItems != 1 {
		t.Fatalf("event/memory purge stats = %+v", stats)
	}

	// Fresh data survives.
	var conversations int64
	if err := db.Model(&Conversation{}).Where("tenant_id = ?", testTenantID).Count(&conversations).Error; err != nil {
		t.Fatalf("count conversations: %v", err)
	}
	if conversations != 1 {
		t.Fatalf("conversations remaining = %d, want 1", conversations)
	}
	var messages int64
	if err := db.Model(&Message{}).Where("tenant_id = ?", testTenantID).Count(&messages).Error; err != nil {
		t.Fatalf("count messages: %v", err)
	}
	if messages != 1 {
		t.Fatalf("messages remaining = %d, want 1", messages)
	}
	var events int64
	if err := db.Model(&RunEvent{}).Where("tenant_id = ?", testTenantID).Count(&events).Error; err != nil {
		t.Fatalf("count events: %v", err)
	}
	if events != 1 {
		t.Fatalf("run events remaining = %d, want 1", events)
	}
	var memories int64
	if err := db.Model(&MemoryItem{}).Where("tenant_id = ?", testTenantID).Count(&memories).Error; err != nil {
		t.Fatalf("count memories: %v", err)
	}
	if memories != 1 {
		t.Fatalf("memory items remaining = %d, want 1", memories)
	}

	// A second purge finds nothing left to remove.
	again, err := service.PurgeExpired(ctx, 100)
	if err != nil {
		t.Fatalf("purge again: %v", err)
	}
	if again.Conversations+again.Messages+again.RunEvents+again.MemoryItems != 0 {
		t.Fatalf("second purge removed data: %+v", again)
	}
}

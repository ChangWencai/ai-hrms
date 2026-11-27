package ai

import (
	"context"
	"sync"
	"testing"

	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// TestMessageSequenceIsSerialised guards concurrent runs of the same
// conversation. Sequence numbers were allocated with MAX(sequence_no)+1 and no
// lock, so two runs finishing together computed the same number and the losing
// insert failed with a unique violation — surfacing as a failed run even though
// the model call succeeded.
func TestMessageSequenceIsSerialised(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	store := environment.service.store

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

	const writers = 6
	var waitGroup sync.WaitGroup
	sequences := make([]uint64, writers)
	failures := make(chan error, writers)
	for index := 0; index < writers; index++ {
		waitGroup.Add(1)
		go func(position int) {
			defer waitGroup.Done()
			messageID, idErr := store.NewID()
			if idErr != nil {
				failures <- idErr
				return
			}
			runErr := store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				sequence, seqErr := store.NextMessageSequence(ctx, tx, testTenantID, conversationID)
				if seqErr != nil {
					return seqErr
				}
				sequences[position] = sequence
				return store.CreateMessage(tx, Message{
					TenantID: testTenantID, ID: messageID, ConversationID: conversationID,
					SequenceNo: sequence, MessageRole: "assistant", ContentType: "text",
					ContentCiphertext: []byte("cipher"),
				})
			})
			if runErr != nil {
				failures <- runErr
			}
		}(index)
	}
	waitGroup.Wait()
	close(failures)
	for failure := range failures {
		t.Fatalf("concurrent message write failed: %v", failure)
	}

	// Every writer must have received a distinct sequence number.
	seen := map[uint64]struct{}{}
	for _, sequence := range sequences {
		if sequence == 0 {
			t.Fatalf("sequence was not allocated: %v", sequences)
		}
		if _, ok := seen[sequence]; ok {
			t.Fatalf("duplicate sequence %d allocated across writers: %v", sequence, sequences)
		}
		seen[sequence] = struct{}{}
	}

	// And the conversation must read back in strict order without gaps.
	messages, err := store.Messages(ctx, testTenantID, conversationID, 50)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != writers {
		t.Fatalf("messages = %d, want %d", len(messages), writers)
	}
	for index, message := range messages {
		if message.SequenceNo != uint64(index+1) {
			t.Fatalf("sequence %d at position %d", message.SequenceNo, index)
		}
	}
}

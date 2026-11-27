package ai

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// RetentionStats reports how many rows each retention rule removed.
type RetentionStats struct {
	RunEvents     int64
	MemoryItems   int64
	Messages      int64
	Conversations int64
}

// PurgeExpired removes data whose retention window has elapsed. The database
// design requires expiry cleanup per data category; without this job sensitive
// conversation content and transient run events accumulate forever.
//
// Business records (offers, approvals) are intentionally excluded: their expiry
// marks them non-actionable, not removable.
func (s *Service) PurgeExpired(ctx context.Context, batch int) (RetentionStats, error) {
	if batch <= 0 || batch > 5000 {
		batch = 500
	}
	now := s.now().UTC()
	stats := RetentionStats{}
	db := s.store.DB().WithContext(ctx)

	// Run events are resumable SSE buffers; they expire with the stream window.
	deleted, err := deleteBatch(db, &RunEvent{}, "expires_at IS NOT NULL AND expires_at < ?", now, batch)
	if err != nil {
		return stats, err
	}
	stats.RunEvents = deleted

	// Memory items carry an explicit TTL chosen by policy.
	deleted, err = deleteBatch(db, &MemoryItem{}, "expires_at IS NOT NULL AND expires_at < ?", now, batch)
	if err != nil {
		return stats, err
	}
	stats.MemoryItems = deleted

	// Conversations past their retention window are purged together with their
	// messages: the message bodies are the sensitive content.
	expiredIDs, err := s.expiredConversationIDs(ctx, now, batch)
	if err != nil {
		return stats, err
	}
	if len(expiredIDs) > 0 {
		messageResult := db.Where("conversation_id IN ?", expiredIDs).Delete(&Message{})
		if messageResult.Error != nil {
			return stats, messageResult.Error
		}
		stats.Messages = messageResult.RowsAffected
		conversationResult := db.Where("id IN ?", expiredIDs).Delete(&Conversation{})
		if conversationResult.Error != nil {
			return stats, conversationResult.Error
		}
		stats.Conversations = conversationResult.RowsAffected
	}
	return stats, nil
}

// expiredConversationIDs lists conversations whose retention window closed.
func (s *Service) expiredConversationIDs(ctx context.Context, now time.Time, limit int) ([]uint64, error) {
	var ids []uint64
	if err := s.store.DB().WithContext(ctx).Model(&Conversation{}).
		Where("retention_until IS NOT NULL AND retention_until < ?", now).
		Limit(limit).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// deleteBatch removes at most limit rows matching the condition.
func deleteBatch(db *gorm.DB, model any, condition string, args any, limit int) (int64, error) {
	ids, err := limitIDs(db, model, condition, args, limit)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	result := db.Where("id IN ?", ids).Delete(model)
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

// limitIDs selects the primary keys of rows to delete.
func limitIDs(db *gorm.DB, model any, condition string, args any, limit int) ([]uint64, error) {
	var ids []uint64
	if err := db.Model(model).Where(condition, args).Limit(limit).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

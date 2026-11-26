package inbox

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// Begin records a processing inbox row. The boolean result is true when the
// event was already recorded for this consumer, in which case it must be skipped.
func (s *Store) Begin(ctx context.Context, consumerCode string, envelope messaging.Envelope) (uint64, bool, error) {
	if consumerCode == "" || envelope.TenantID == 0 || envelope.EventID.IsZero() || envelope.Type == "" {
		return 0, false, errors.New("inbox record is incomplete")
	}
	recordID, err := s.nextID()
	if err != nil {
		return 0, false, errors.New("could not allocate inbox ID")
	}
	now := s.now().UTC()
	row := Record{
		TenantID:     envelope.TenantID,
		ID:           recordID,
		ConsumerCode: consumerCode,
		EventSource:  envelope.Source,
		EventID:      envelope.EventID,
		EventType:    envelope.Type,
		Status:       "processing",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		if store.IsDuplicate(err) {
			return 0, true, nil
		}
		return 0, false, errors.New("could not record inbox event")
	}
	return recordID, false, nil
}

// Complete marks an inbox record processed.
func (s *Store) Complete(ctx context.Context, tenantID, recordID uint64) error {
	processedAt := s.now().UTC()
	if err := s.db.WithContext(ctx).Model(&Record{}).
		Where("tenant_id = ? AND id = ?", tenantID, recordID).
		Updates(map[string]any{"status": "processed", "processed_at": processedAt}).Error; err != nil {
		return errors.New("could not mark inbox event processed")
	}
	return nil
}

// Discard removes an inbox row so a failed handler can be retried.
func (s *Store) Discard(ctx context.Context, tenantID, recordID uint64) error {
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, recordID).
		Delete(&Record{}).Error; err != nil {
		return errors.New("could not discard inbox event")
	}
	return nil
}

var _ = gorm.ErrRecordNotFound
var _ = types.UUID{}
var _ = time.Now

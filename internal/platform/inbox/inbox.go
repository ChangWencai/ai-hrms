// Package inbox implements persistent consumer de-duplication. Consumers record
// the event and apply their local state change in one transaction so a
// redelivered event cannot be processed twice.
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

// Record is one consumer event record.
type Record struct {
	TenantID      uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_event_inbox_consumer_event,priority:1"`
	ID            uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ConsumerCode  string     `gorm:"column:consumer_code;size:96;not null;uniqueIndex:uq_event_inbox_consumer_event,priority:2"`
	EventSource   string     `gorm:"column:event_source;size:191;not null;uniqueIndex:uq_event_inbox_consumer_event,priority:3"`
	EventID       types.UUID `gorm:"column:event_id;type:binary(16);not null;uniqueIndex:uq_event_inbox_consumer_event,priority:4"`
	EventType     string     `gorm:"column:event_type;size:128;not null"`
	Status        string     `gorm:"column:status;size:24;not null;default:processing"`
	ProcessedAt   *time.Time `gorm:"column:processed_at"`
	LastErrorCode *string    `gorm:"column:last_error_code;size:64"`
	CreatedAt     time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Record) TableName() string { return "event_inbox" }

// Store records consumer de-duplication rows.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
	now    func() time.Time
}

// NewStore builds an inbox store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil {
		return nil, errors.New("inbox store requires a database")
	}
	if nextID == nil {
		return nil, errors.New("inbox ID generator is required")
	}
	return &Store{db: db, nextID: nextID, now: time.Now}, nil
}

// Process stores the inbox record and runs the handler in the caller's
// transaction. The boolean result reports whether the handler ran; false means
// a row already exists for this consumer and event. Return any error from the
// enclosing transaction callback to roll back both the inbox and handler writes.
func (s *Store) Process(ctx context.Context, tx *gorm.DB, consumerCode string, envelope messaging.Envelope, handler func(tx *gorm.DB) error) (bool, error) {
	if tx == nil {
		return false, errors.New("inbox processing requires a transaction")
	}
	if consumerCode == "" || envelope.TenantID == 0 || envelope.EventID.IsZero() || envelope.Type == "" {
		return false, errors.New("inbox record is incomplete")
	}
	if handler == nil {
		return false, errors.New("inbox handler is required")
	}
	recordID, err := s.nextID()
	if err != nil {
		return false, errors.New("could not allocate inbox ID")
	}
	row := Record{
		TenantID:     envelope.TenantID,
		ID:           recordID,
		ConsumerCode: consumerCode,
		EventSource:  envelope.Source,
		EventID:      envelope.EventID,
		EventType:    envelope.Type,
		Status:       "processing",
		CreatedAt:    s.now().UTC(),
		UpdatedAt:    s.now().UTC(),
	}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		if store.IsDuplicate(err) {
			return false, nil
		}
		return false, errors.New("could not record inbox event")
	}
	if err := handler(tx); err != nil {
		return true, err
	}
	processedAt := s.now().UTC()
	if err := tx.WithContext(ctx).Model(&Record{}).
		Where("tenant_id = ? AND id = ?", row.TenantID, row.ID).
		Updates(map[string]any{"status": "processed", "processed_at": processedAt}).Error; err != nil {
		return true, errors.New("could not mark inbox event processed")
	}
	return true, nil
}

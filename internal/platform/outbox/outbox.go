// Package outbox implements the transactional outbox pattern: domain services
// append events in the same local transaction as business data, and a relay
// publishes committed events to the broker.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// Event is a pending outbox row.
type Event struct {
	TenantID         uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID               uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EventID          types.UUID `gorm:"column:event_id;type:binary(16);not null"`
	AggregateType    string     `gorm:"column:aggregate_type;size:64;not null"`
	AggregateID      uint64     `gorm:"column:aggregate_id;not null"`
	AggregateVersion uint64     `gorm:"column:aggregate_version;not null"`
	EventType        string     `gorm:"column:event_type;size:96;not null"`
	EventVersion     uint16     `gorm:"column:event_version;not null;default:1"`
	CorrelationID    types.UUID `gorm:"column:correlation_id;type:binary(16)"`
	CausationID      types.UUID `gorm:"column:causation_id;type:binary(16)"`
	PayloadJSON      types.JSON `gorm:"column:payload_json;type:text;not null"`
	OccurredAt       time.Time  `gorm:"column:occurred_at;not null"`
	PublishedAt      *time.Time `gorm:"column:published_at"`
	PublishAttempts  uint16     `gorm:"column:publish_attempts;not null;default:0"`
	LastErrorCode    *string    `gorm:"column:last_error_code;size:64"`
	CreatedAt        time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Event) TableName() string { return "outbox_events" }

// NewEvent is the domain-facing description of an event to append.
type NewEvent struct {
	AggregateType    string
	AggregateID      uint64
	AggregateVersion uint64
	Type             string
	Version          uint16
	CorrelationID    types.UUID
	CausationID      types.UUID
	Data             any
	OccurredAt       time.Time
}

// Writer appends outbox events inside a caller-owned transaction.
type Writer struct {
	nextID  func() (uint64, error)
	now     func() time.Time
	newUUID func() (types.UUID, error)
}

// NewWriter builds an outbox writer.
func NewWriter(nextID func() (uint64, error)) (*Writer, error) {
	if nextID == nil {
		return nil, errors.New("outbox ID generator is required")
	}
	return &Writer{nextID: nextID, now: time.Now, newUUID: types.NewUUID}, nil
}

// Append validates and inserts an event into the transaction.
func (w *Writer) Append(tx *gorm.DB, tenantID uint64, event NewEvent) (types.UUID, error) {
	if tx == nil {
		return types.UUID{}, errors.New("outbox write requires a transaction")
	}
	if tenantID == 0 || event.AggregateType == "" || event.AggregateID == 0 ||
		event.AggregateVersion == 0 || event.Type == "" {
		return types.UUID{}, errors.New("outbox event is incomplete")
	}
	if event.Data == nil {
		return types.UUID{}, errors.New("outbox event data is required")
	}
	payload, err := json.Marshal(event.Data)
	if err != nil {
		return types.UUID{}, errors.New("could not encode outbox event data")
	}
	eventID, err := w.newUUID()
	if err != nil {
		return types.UUID{}, err
	}
	rowID, err := w.nextID()
	if err != nil {
		return types.UUID{}, err
	}
	occurredAt := event.OccurredAt.UTC()
	if occurredAt.IsZero() {
		occurredAt = w.now().UTC()
	}
	version := event.Version
	if version == 0 {
		version = 1
	}
	row := Event{
		TenantID:         tenantID,
		ID:               rowID,
		EventID:          eventID,
		AggregateType:    event.AggregateType,
		AggregateID:      event.AggregateID,
		AggregateVersion: event.AggregateVersion,
		EventType:        event.Type,
		EventVersion:     version,
		CorrelationID:    event.CorrelationID,
		CausationID:      event.CausationID,
		PayloadJSON:      types.JSON(payload),
		OccurredAt:       occurredAt,
		CreatedAt:        w.now().UTC(),
	}
	if err := tx.Omit("published_at", "last_error_code").Create(&row).Error; err != nil {
		return types.UUID{}, errors.New("could not append outbox event")
	}
	return eventID, nil
}

// Relay publishes committed outbox rows.
type Relay struct {
	db        *gorm.DB
	publisher messaging.Publisher
	now       func() time.Time
	batchSize int
	log       *slog.Logger
}

// NewRelay builds a relay for the given broker publisher.
func NewRelay(db *gorm.DB, publisher messaging.Publisher, log *slog.Logger) (*Relay, error) {
	if db == nil || publisher == nil {
		return nil, errors.New("relay requires a database and publisher")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Relay{db: db, publisher: publisher, now: time.Now, batchSize: 50, log: log}, nil
}

// RunOnce publishes up to one batch of pending events and reports how many were
// delivered. Failures are recorded on the row and retried on the next pass.
func (r *Relay) RunOnce(ctx context.Context) (int, error) {
	var pending []Event
	if err := r.db.WithContext(ctx).
		Where("published_at IS NULL").
		Order("created_at ASC, id ASC").
		Limit(r.batchSize).
		Find(&pending).Error; err != nil {
		return 0, errors.New("could not load pending outbox events")
	}
	delivered := 0
	for _, row := range pending {
		envelope := messaging.Envelope{
			TenantID:         row.TenantID,
			EventID:          row.EventID,
			Source:           messaging.SourceForType(row.EventType),
			Type:             row.EventType,
			Subject:          messaging.SubjectForType(row.EventType),
			Time:             row.OccurredAt.UTC(),
			CorrelationID:    row.CorrelationID,
			CausationID:      row.CausationID,
			AggregateVersion: row.AggregateVersion,
			EventVersion:     int(row.EventVersion),
			Data:             row.PayloadJSON,
		}
		if err := r.publisher.Publish(ctx, envelope); err != nil {
			r.markFailed(ctx, row, "PUBLISH_FAILED")
			continue
		}
		publishedAt := r.now().UTC()
		result := r.db.WithContext(ctx).Model(&Event{}).
			Where("tenant_id = ? AND id = ? AND published_at IS NULL", row.TenantID, row.ID).
			Updates(map[string]any{"published_at": publishedAt, "publish_attempts": gorm.Expr("publish_attempts + 1")})
		if result.Error != nil {
			return delivered, errors.New("could not mark outbox event as published")
		}
		delivered++
	}
	return delivered, nil
}

func (r *Relay) markFailed(ctx context.Context, row Event, errorCode string) {
	result := r.db.WithContext(ctx).Model(&Event{}).
		Where("tenant_id = ? AND id = ?", row.TenantID, row.ID).
		Updates(map[string]any{
			"publish_attempts": gorm.Expr("publish_attempts + 1"),
			"last_error_code":  errorCode,
		})
	if result.Error != nil {
		r.log.Warn("could not record outbox publish failure", "eventType", row.EventType)
		return
	}
	// 发布失败会一直重试,没有死信队列。若不留下日志,投递持续失败的事件
	// 只在数据库里累加计数,运维无从发现积压。这里按尝试次数分级:
	// 首次失败记 info,多次失败升级为 warn,便于用日志告警捕获毒消息。
	attempts := int(row.PublishAttempts) + 1
	if attempts >= stuckAttemptThreshold {
		r.log.Warn("outbox event keeps failing",
			"eventType", row.EventType, "tenantId", row.TenantID,
			"attempts", attempts, "errorCode", errorCode)
		return
	}
	r.log.Info("outbox event publish failed",
		"eventType", row.EventType, "attempts", attempts, "errorCode", errorCode)
}

// stuckAttemptThreshold 是判为「持续失败」的尝试次数,用于把日志级别升级为 warn。
const stuckAttemptThreshold = 5

// Run continuously publishes pending events until the context is cancelled.
func (r *Relay) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := r.RunOnce(ctx); err != nil {
				r.log.Warn("outbox relay pass failed")
			}
		}
	}
}

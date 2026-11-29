package integration

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/store"
)

// Store persists webhook subscriptions.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil {
		return nil, errors.New("integration store requires a database")
	}
	if nextID == nil {
		return nil, errors.New("integration store requires an id generator")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// NextID returns a new opaque identifier value.
func (s *Store) NextID() (uint64, error) { return s.nextID() }

// Create inserts one subscription.
func (s *Store) Create(tx *gorm.DB, record Subscription) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.InvalidState
		}
		return errors.New("could not create webhook subscription")
	}
	return nil
}

// Update saves mutable columns and bumps the version.
func (s *Store) Update(tx *gorm.DB, record Subscription) error {
	result := s.conn(tx).Model(&Subscription{}).
		Where("tenant_id = ? AND id = ?", record.TenantID, record.ID).
		Updates(map[string]any{
			"name": record.Name, "target_url": record.TargetURL,
			"event_types_json": record.EventTypesJSON, "status": record.Status,
			"version": record.Version + 1,
		})
	if result.Error != nil {
		return errors.New("could not update webhook subscription")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// Delete removes one subscription.
func (s *Store) Delete(ctx context.Context, tenantID, id uint64) error {
	result := s.db.WithContext(ctx).Model(&Subscription{}).Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&Subscription{})
	if result.Error != nil {
		return errors.New("could not delete webhook subscription")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ByID loads one subscription.
func (s *Store) ByID(ctx context.Context, tenantID, id uint64) (Subscription, error) {
	var record Subscription
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Subscription{}, apperr.NotFound
	}
	if err != nil {
		return Subscription{}, errors.New("could not load webhook subscription")
	}
	return record, nil
}

// ListByTenant lists a tenant's subscriptions.
func (s *Store) ListByTenant(ctx context.Context, tenantID uint64) ([]Subscription, error) {
	var records []Subscription
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).
		Order("created_at DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list webhook subscriptions")
	}
	return records, nil
}

// ActiveByTenant lists active subscriptions for delivery.
func (s *Store) ActiveByTenant(ctx context.Context, tenantID uint64) ([]Subscription, error) {
	var records []Subscription
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ?", tenantID, StatusActive).
		Order("id").Find(&records).Error; err != nil {
		return nil, errors.New("could not list active webhook subscriptions")
	}
	return records, nil
}

func (s *Store) activeBatch(ctx context.Context, afterTenantID, afterID uint64, limit int) ([]Subscription, error) {
	var records []Subscription
	err := s.db.WithContext(ctx).Where("status = ? AND (tenant_id > ? OR (tenant_id = ? AND id > ?))",
		StatusActive, afterTenantID, afterTenantID, afterID).
		Order("tenant_id, id").Limit(limit).Find(&records).Error
	return records, err
}

// RecentEvents returns outbox events in publication order after the cursor.
func (s *Store) RecentEvents(ctx context.Context, tenantID uint64, subscription Subscription, limit int) ([]EventRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Table("outbox_events").
		Select("id, event_id, event_type, event_version, aggregate_type, aggregate_id, payload_json, occurred_at, published_at").
		Where("tenant_id = ? AND published_at IS NOT NULL", tenantID)
	if subscription.LastPublishedAt != nil {
		query = query.Where("(published_at > ? OR (published_at = ? AND id > ?))",
			*subscription.LastPublishedAt, *subscription.LastPublishedAt, subscription.LastOutboxID)
	} else if subscription.LastEventAt != nil {
		// Preserve progress recorded by installations that dispatched manually.
		query = query.Where("occurred_at > ?", *subscription.LastEventAt)
	}
	var rows []EventRow
	if err := query.Order("published_at, id").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, errors.New("could not read outbox events")
	}
	return rows, nil
}

// MarkDelivery records the outcome and advances the cursor.
func (s *Store) MarkDelivery(ctx context.Context, tenantID, id uint64, cursor *EventRow, status, detail string) error {
	updates := map[string]any{"last_status": status, "last_delivered_at": time.Now().UTC()}
	if cursor != nil {
		setCursor(updates, *cursor)
	}
	if status == DeliveryFailed {
		updates["last_error"] = detail
	} else {
		updates["last_error"] = nil
	}
	if err := s.db.WithContext(ctx).Model(&Subscription{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error; err != nil {
		return errors.New("could not record webhook delivery")
	}
	return nil
}

func (s *Store) Advance(ctx context.Context, tenantID, id uint64, cursor EventRow) error {
	updates := make(map[string]any, 3)
	setCursor(updates, cursor)
	return s.db.WithContext(ctx).Model(&Subscription{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, StatusActive).Updates(updates).Error
}

func setCursor(updates map[string]any, event EventRow) {
	updates["last_event_at"] = event.OccurredAt
	updates["last_published_at"] = event.PublishedAt
	updates["last_outbox_id"] = event.ID
}

func (s *Store) withTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(fn)
}

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

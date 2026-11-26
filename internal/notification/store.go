package notification

import (
	"context"
	"errors"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
)

// Store provides tenant-scoped notification persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a notification store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("notification store requires a database and ID generator")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// NewID allocates an internal identifier.
func (s *Store) NewID() (uint64, error) { return s.nextID() }

// DB exposes the database for transaction composition inside the domain.
func (s *Store) DB() *gorm.DB { return s.db }

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// Create inserts one notification.
func (s *Store) Create(tx *gorm.DB, record Notification) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create notification")
	}
	return nil
}

// ByID loads one notification.
func (s *Store) ByID(ctx context.Context, tenantID, id uint64) (Notification, error) {
	var record Notification
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Notification{}, apperr.NotFound
	}
	if err != nil {
		return Notification{}, errors.New("could not read notification")
	}
	return record, nil
}

// List returns the recipient's notifications, newest first.
func (s *Store) List(ctx context.Context, tenantID, recipientID uint64, unreadOnly bool, status string, limit int) ([]Notification, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ? AND recipient_membership_id = ?", tenantID, recipientID)
	if unreadOnly {
		query = query.Where("read_at IS NULL")
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []Notification
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list notifications")
	}
	return records, nil
}

// UnreadCount counts unread notifications of a recipient.
func (s *Store) UnreadCount(ctx context.Context, tenantID, recipientID uint64) (int64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Notification{}).
		Where("tenant_id = ? AND recipient_membership_id = ? AND read_at IS NULL", tenantID, recipientID).
		Count(&count).Error; err != nil {
		return 0, errors.New("could not count unread notifications")
	}
	return count, nil
}

// MarkRead marks one notification as read; an already read row is unchanged.
func (s *Store) MarkRead(tx *gorm.DB, tenantID, id, recipientID uint64, at any) (bool, error) {
	result := s.conn(tx).Model(&Notification{}).
		Where("tenant_id = ? AND id = ? AND recipient_membership_id = ? AND read_at IS NULL", tenantID, id, recipientID).
		Updates(map[string]any{"read_at": at, "status": StatusSent})
	if result.Error != nil {
		return false, errors.New("could not mark the notification as read")
	}
	return result.RowsAffected > 0, nil
}

// MarkAllRead marks every unread notification of a recipient as read.
func (s *Store) MarkAllRead(tx *gorm.DB, tenantID, recipientID uint64, at any) (int64, error) {
	result := s.conn(tx).Model(&Notification{}).
		Where("tenant_id = ? AND recipient_membership_id = ? AND read_at IS NULL", tenantID, recipientID).
		Updates(map[string]any{"read_at": at, "status": StatusSent})
	if result.Error != nil {
		return 0, errors.New("could not mark notifications as read")
	}
	return result.RowsAffected, nil
}

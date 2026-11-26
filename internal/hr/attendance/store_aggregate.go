package attendance

import (
	"context"
	"errors"
	"time"
)

// ApplicationsBetween lists applications overlapping a period for aggregation.
func (s *Store) ApplicationsBetween(ctx context.Context, tenantID uint64, from, to time.Time) ([]LeaveApplication, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if !from.IsZero() {
		query = query.Where("starts_at_utc <= ?", to)
	}
	if !to.IsZero() {
		query = query.Where("ends_at_utc >= ?", from)
	}
	var records []LeaveApplication
	if err := query.Order("starts_at_utc ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list leave applications")
	}
	return records, nil
}

// PendingApplicationCount counts applications still awaiting a decision.
func (s *Store) PendingApplicationCount(ctx context.Context, tenantID uint64, from, to time.Time) (int64, error) {
	query := s.db.WithContext(ctx).Model(&LeaveApplication{}).
		Where("tenant_id = ? AND status IN ?", tenantID, []string{LeaveSubmitted, LeavePendingApproval})
	if !from.IsZero() {
		query = query.Where("starts_at_utc <= ?", to)
	}
	if !to.IsZero() {
		query = query.Where("ends_at_utc >= ?", from)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, errors.New("could not count pending leave applications")
	}
	return count, nil
}

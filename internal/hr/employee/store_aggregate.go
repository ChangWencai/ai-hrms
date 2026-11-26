package employee

import (
	"context"
	"errors"
)

// EmploymentsForTenant lists every employment of a tenant for aggregation.
// Callers must already hold an analytics permission; individual records stay in
// this domain.
func (s *Store) EmploymentsForTenant(ctx context.Context, tenantID uint64) ([]Employment, error) {
	var records []Employment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("hired_on ASC").
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list employments")
	}
	return records, nil
}

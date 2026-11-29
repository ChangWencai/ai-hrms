package employee

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// CountActiveEmployees returns the tenant's current seat count on the supplied
// UTC date. A person counts once even if several employments are in force.
// Probation and notice periods count; pending hires and departures do not.
// This internal platform projection returns only a tenant-wide aggregate.
func (s *Service) CountActiveEmployees(ctx context.Context, tenantID uint64, asOf time.Time) (int64, error) {
	if tenantID == 0 || asOf.IsZero() {
		return 0, apperr.BadRequest
	}
	date := asOf.UTC().Format(time.DateOnly)
	var count int64
	err := s.store.db.WithContext(ctx).Model(&Employment{}).
		Joins("JOIN employees ON employees.tenant_id = employments.tenant_id AND employees.id = employments.employee_id").
		Where("employments.tenant_id = ? AND employees.status = ? AND employees.archived_at IS NULL", tenantID, "active").
		Where("employments.status IN ? AND employments.hired_on <= ?", []string{EmploymentProbation, EmploymentActive, EmploymentLeaving}, date).
		Where("employments.terminated_on IS NULL OR employments.terminated_on >= ?", date).
		Distinct("employments.employee_id").Count(&count).Error
	if err != nil {
		return 0, apperr.Internal.WithDetail("could not count active employees")
	}
	return count, nil
}

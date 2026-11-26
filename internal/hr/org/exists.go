package org

import (
	"context"
)

// DepartmentExists reports whether a department belongs to the tenant.
func (s *Service) DepartmentExists(ctx context.Context, tenantID, departmentID uint64) (bool, error) {
	if _, err := s.Department(ctx, tenantID, departmentID); err != nil {
		return false, nil
	}
	return true, nil
}

// PositionExists reports whether a position belongs to the tenant.
func (s *Service) PositionExists(ctx context.Context, tenantID, positionID uint64) (bool, error) {
	if _, err := s.Position(ctx, tenantID, positionID); err != nil {
		return false, nil
	}
	return true, nil
}

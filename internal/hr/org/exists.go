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

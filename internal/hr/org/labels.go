package org

import (
	"context"
)

// DepartmentName resolves a department label for cross-domain projections such
// as analytics dimension labels.
func (s *Service) DepartmentName(ctx context.Context, tenantID, departmentID uint64) (string, bool) {
	record, err := s.Department(ctx, tenantID, departmentID)
	if err != nil {
		return "", false
	}
	return record.Name, true
}

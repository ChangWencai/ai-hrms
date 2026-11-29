package employee

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/permission"
)

// CostDepartment identifies an employment's primary department at period end.
// This projection is for internal aggregation, not an API response.
type CostDepartment struct {
	EmployeeID   uint64
	DepartmentID uint64
}

// PayrollCostDepartments returns only primary assignments within the caller's
// department scope, evaluated against each employment's historical department.
func (s *Service) PayrollCostDepartments(ctx context.Context, employmentIDs []uint64, at time.Time) (map[uint64]CostDepartment, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := s.identity.DataScope(ctx, permission.DataScopeResourceEmployee)
	if err != nil {
		return nil, err
	}
	result := map[uint64]CostDepartment{}
	var departments map[uint64]struct{}
	switch scope {
	case permission.ScopeTenant, permission.ScopeOrganization:
	case permission.ScopeDepartment:
		departments, err = s.scopedDepartments(ctx, actor)
		if err != nil {
			return nil, err
		}
		if len(departments) == 0 {
			return result, nil
		}
	default:
		return nil, apperr.PermissionDenied
	}
	employments, err := s.store.EmploymentsByIDs(ctx, actor.TenantID, employmentIDs)
	if err != nil {
		return nil, err
	}
	assignments, err := s.store.AssignmentsForEmployments(ctx, actor.TenantID, employmentIDs)
	if err != nil {
		return nil, err
	}
	for id, employment := range employments {
		assignment := currentAssignment(assignments[id], at)
		if assignment == nil || !assignment.IsPrimary {
			continue
		}
		if _, allowed := departments[assignment.DepartmentID]; departments != nil && !allowed {
			continue
		}
		result[id] = CostDepartment{EmployeeID: employment.EmployeeID, DepartmentID: assignment.DepartmentID}
	}
	return result, nil
}

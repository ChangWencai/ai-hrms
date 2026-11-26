package employee

import (
	"context"
)

// SelfDepartmentID returns the department of the caller's current primary job
// assignment. Knowledge ACL evaluation uses it for department-scoped documents.
func (s *Service) SelfDepartmentID(ctx context.Context) (uint64, bool) {
	employeeID, ok := s.SelfEmployeeID(ctx)
	if !ok {
		return 0, false
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return 0, false
	}
	employments, err := s.store.EmploymentsForEmployee(ctx, actor.TenantID, employeeID)
	if err != nil || len(employments) == 0 {
		return 0, false
	}
	now := s.now().UTC()
	for _, employment := range employments {
		if employment.Status != EmploymentActive && employment.Status != EmploymentProbation && employment.Status != EmploymentLeaving {
			continue
		}
		assignment, assignErr := s.currentPrimaryAssignment(ctx, actor.TenantID, employment.ID, now)
		if assignErr == nil && assignment.DepartmentID != 0 {
			return assignment.DepartmentID, true
		}
	}
	return 0, false
}

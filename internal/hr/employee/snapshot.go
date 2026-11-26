package employee

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
)

// EmploymentSnapshot is the cross-domain projection of one employment. It
// exposes only the facts sibling domains need for eligibility and display; it
// is not a substitute for the employment detail API.
type EmploymentSnapshot struct {
	EmploymentID uint64
	EmployeeID   uint64
	EmployeeName string
	Status       string
	HiredOn      time.Time
	TerminatedOn *time.Time
}

// EligibleForLeave reports whether the employment may request leave.
func (e EmploymentSnapshot) EligibleForLeave() bool {
	switch e.Status {
	case EmploymentPending, EmploymentProbation, EmploymentActive, EmploymentLeaving:
		return true
	default:
		return false
	}
}

// EmploymentSnapshot loads one employment as a cross-domain projection.
func (s *Service) EmploymentSnapshot(ctx context.Context, employmentID uint64) (EmploymentSnapshot, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EmploymentSnapshot{}, err
	}
	employment, err := s.store.EmploymentByID(ctx, actor.TenantID, employmentID)
	if err != nil {
		return EmploymentSnapshot{}, err
	}
	employee, err := s.store.EmployeeByID(ctx, actor.TenantID, employment.EmployeeID)
	if err != nil {
		return EmploymentSnapshot{}, err
	}
	return EmploymentSnapshot{
		EmploymentID: employment.ID,
		EmployeeID:   employment.EmployeeID,
		EmployeeName: employee.DisplayName,
		Status:       employment.Status,
		HiredOn:      employment.HiredOn,
		TerminatedOn: employment.TerminatedOn,
	}, nil
}

// EmploymentSnapshotsByEmployees loads the employments of several employees.
func (s *Service) EmploymentSnapshotsByEmployees(ctx context.Context, employeeIDs []uint64) ([]EmploymentSnapshot, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	employments, err := s.store.EmploymentsByEmployeeIDs(ctx, actor.TenantID, employeeIDs)
	if err != nil {
		return nil, err
	}
	employees, err := s.store.EmployeesByIDs(ctx, actor.TenantID, employeeIDs)
	if err != nil {
		return nil, err
	}
	result := make([]EmploymentSnapshot, 0, len(employments))
	for _, employment := range employments {
		snapshot := EmploymentSnapshot{
			EmploymentID: employment.ID,
			EmployeeID:   employment.EmployeeID,
			Status:       employment.Status,
			HiredOn:      employment.HiredOn,
			TerminatedOn: employment.TerminatedOn,
		}
		if employee, ok := employees[employment.EmployeeID]; ok {
			snapshot.EmployeeName = employee.DisplayName
		}
		result = append(result, snapshot)
	}
	return result, nil
}

// ScopedEmployeeIDs returns the employees the current actor may see, applying
// the configured data scope. Sibling domains use it to narrow self-service and
// departmental queries.
func (s *Service) ScopedEmployeeIDs(ctx context.Context) (map[uint64]struct{}, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	return s.scopedEmployeeIDs(ctx, actor)
}

// EmploymentRef encodes an employment as an opaque identifier for events and
// cross-domain payloads.
func EmploymentRef(employmentID uint64) string {
	return ids.Encode(ids.Employment, employmentID)
}

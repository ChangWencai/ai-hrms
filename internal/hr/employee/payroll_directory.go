package employee

import (
	"context"
	"sort"
)

// PayrollEmployment is the employment projection payroll needs for one period.
// It carries only the fields required to decide eligibility and to label the
// result; compensation amounts stay in the payroll domain.
type PayrollEmployment struct {
	EmploymentID uint64
	EmployeeID   uint64
	EmployeeName string
	Status       string
	HiredOn      string
	TerminatedOn string
}

// PayrollEmployments lists tenant employments for payroll calculation.
func (s *Service) PayrollEmployments(ctx context.Context) ([]PayrollEmployment, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	employments, err := s.store.EmploymentsForTenant(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	employeeIDs := make([]uint64, 0, len(employments))
	for _, employment := range employments {
		employeeIDs = append(employeeIDs, employment.EmployeeID)
	}
	employees, err := s.store.EmployeesByIDs(ctx, actor.TenantID, employeeIDs)
	if err != nil {
		return nil, err
	}
	result := make([]PayrollEmployment, 0, len(employments))
	for _, employment := range employments {
		name := ""
		if employee, ok := employees[employment.EmployeeID]; ok {
			name = employee.DisplayName
		}
		entry := PayrollEmployment{
			EmploymentID: employment.ID,
			EmployeeID:   employment.EmployeeID,
			EmployeeName: name,
			Status:       employment.Status,
			HiredOn:      employment.HiredOn.Format("2006-01-02"),
		}
		if employment.TerminatedOn != nil {
			entry.TerminatedOn = employment.TerminatedOn.Format("2006-01-02")
		}
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].EmploymentID < result[j].EmploymentID })
	return result, nil
}

// SelfEmploymentIDs returns the caller's employment identifiers.
func (s *Service) SelfEmploymentIDs(ctx context.Context) ([]uint64, error) {
	employeeID, ok := s.SelfEmployeeID(ctx)
	if !ok {
		return nil, nil
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	employments, err := s.store.EmploymentsForEmployee(ctx, actor.TenantID, employeeID)
	if err != nil {
		return nil, err
	}
	result := make([]uint64, 0, len(employments))
	for _, employment := range employments {
		result = append(result, employment.ID)
	}
	return result, nil
}

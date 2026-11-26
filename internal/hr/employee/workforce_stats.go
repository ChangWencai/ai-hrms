package employee

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// WorkforceStats is the aggregate headcount view used by analytics.
type WorkforceStats struct {
	TotalHeadcount        int
	HeadcountByDepartment map[uint64]int
	HiresByMonth          map[string]int
	ExitsByMonth          map[string]int
}

// WorkforceStats aggregates headcount, hires and exits for a tenant. Analytics
// composes it; no individual employee record leaves this domain.
func (s *Service) WorkforceStats(ctx context.Context, from, to time.Time) (WorkforceStats, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return WorkforceStats{}, err
	}
	employments, err := s.store.EmploymentsForTenant(ctx, actor.TenantID)
	if err != nil {
		return WorkforceStats{}, err
	}
	stats := WorkforceStats{
		HeadcountByDepartment: map[uint64]int{},
		HiresByMonth:          map[string]int{},
		ExitsByMonth:          map[string]int{},
	}
	activeIDs := make([]uint64, 0, len(employments))
	now := s.now().UTC()
	for _, employment := range employments {
		if employment.HiredOn.After(now) {
			continue
		}
		if !from.IsZero() && !to.IsZero() {
			if !employment.HiredOn.Before(from) && !employment.HiredOn.After(to) {
				stats.HiresByMonth[monthKey(employment.HiredOn)]++
			}
		}
		if employment.TerminatedOn != nil {
			if !from.IsZero() && !to.IsZero() && !employment.TerminatedOn.Before(from) && !employment.TerminatedOn.After(to) {
				stats.ExitsByMonth[monthKey(*employment.TerminatedOn)]++
			}
			if !employment.TerminatedOn.After(now) {
				continue
			}
		}
		if !employmentActive(employment) {
			continue
		}
		stats.TotalHeadcount++
		activeIDs = append(activeIDs, employment.ID)
	}
	if len(activeIDs) > 0 {
		assignments, assignErr := s.store.AssignmentsForEmployments(ctx, actor.TenantID, activeIDs)
		if assignErr != nil {
			return WorkforceStats{}, assignErr
		}
		for _, employmentID := range activeIDs {
			for _, assignment := range assignments[employmentID] {
				if !assignment.ValidFrom.After(now) && (assignment.ValidTo == nil || !assignment.ValidTo.Before(now)) && assignment.ManagerAssignmentID != nil {
					continue
				}
				stats.HeadcountByDepartment[assignment.DepartmentID]++
				break
			}
		}
	}
	return stats, nil
}

func employmentActive(employment Employment) bool {
	switch employment.Status {
	case EmploymentActive, EmploymentProbation, EmploymentLeaving:
		return true
	default:
		return false
	}
}

func monthKey(value time.Time) string {
	return fmt.Sprintf("%04d-%02d", value.Year(), int(value.Month()))
}

var _ = sort.Ints

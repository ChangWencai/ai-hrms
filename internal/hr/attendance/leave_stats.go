package attendance

import (
	"context"
	"time"
)

// LeaveStats is the aggregate leave view used by analytics.
type LeaveStats struct {
	MinutesByLeaveType  map[string]int64
	LeaveTypeNames      map[string]string
	PendingCount        int64
	CountedApplications int64
	TotalDays           string
}

// LeaveStats aggregates leave minutes and pending approvals in a period.
// Analytics composes it; individual applications stay in this domain.
func (s *Service) LeaveStats(ctx context.Context, from, to time.Time) (LeaveStats, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveStats{}, err
	}
	applications, err := s.store.ApplicationsBetween(ctx, actor.TenantID, from, to)
	if err != nil {
		return LeaveStats{}, err
	}
	leaveTypes, err := s.store.LeaveTypes(ctx, actor.TenantID, true)
	if err != nil {
		return LeaveStats{}, err
	}
	typeByID := map[uint64]LeaveType{}
	for _, leaveType := range leaveTypes {
		typeByID[leaveType.ID] = leaveType
	}
	stats := LeaveStats{
		MinutesByLeaveType: map[string]int64{},
		LeaveTypeNames:     map[string]string{},
	}
	var totalMinutes int64
	for _, application := range applications {
		leaveType, ok := typeByID[application.LeaveTypeID]
		code := "unknown"
		if ok {
			code = leaveType.Code
			stats.LeaveTypeNames[code] = leaveType.Name
		}
		switch application.Status {
		case LeaveSubmitted, LeavePendingApproval, LeaveApproved:
			stats.MinutesByLeaveType[code] += int64(application.RequestedMinutes)
			totalMinutes += int64(application.RequestedMinutes)
			stats.CountedApplications++
		}
	}
	standard := s.standardDayMinutes(ctx, actor.TenantID)
	stats.TotalDays = formatDays(totalMinutes, standard)
	pending, err := s.store.PendingApplicationCount(ctx, actor.TenantID, from, to)
	if err != nil {
		return LeaveStats{}, err
	}
	stats.PendingCount = pending
	return stats, nil
}

func (s *Service) standardDayMinutes(ctx context.Context, tenantID uint64) int64 {
	now := s.now().UTC()
	_, rules, err := s.effectivePolicy(ctx, nil, tenantID, now)
	if err != nil {
		return 480
	}
	return rules.StandardDayMinutes()
}

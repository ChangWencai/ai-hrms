package workflow

import (
	"context"
)

// InstanceInitiator returns the membership that started a workflow instance.
// Notification delivery uses it to reach the requester without exposing the
// instance payload; callers only receive the membership reference.
func (s *Service) InstanceInitiator(ctx context.Context, tenantID, instanceID uint64) (uint64, bool) {
	instance, err := s.store.InstanceByID(ctx, tenantID, instanceID)
	if err != nil || instance.StartedByMembershipID == nil || *instance.StartedByMembershipID == 0 {
		return 0, false
	}
	return *instance.StartedByMembershipID, true
}

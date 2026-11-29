package audit

import (
	"context"
	"errors"

	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// Record appends a successful audit row inside a caller-owned transaction so the
// business write and its audit evidence commit atomically.
func (s *Store) Record(ctx context.Context, tx *gorm.DB, event Event) error {
	if tx == nil {
		return errors.New("audit record requires a transaction")
	}
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	if event.ActionCode == "" || event.ResourceType == "" {
		return errors.New("audited operation is incomplete")
	}
	event.Outcome = "succeeded"
	return s.append(tx, "user", actor, event)
}

// RecordService appends a worker's audit entry without reusing the initiator's
// credentials. The membership is retained for attribution.
func (s *Store) RecordService(ctx context.Context, tx *gorm.DB, tenantID, membershipID uint64, event Event) error {
	if tx == nil || tenantID == 0 || event.ActionCode == "" || event.ResourceType == "" {
		return errors.New("service audit record is incomplete")
	}
	event.Outcome = "succeeded"
	return s.append(tx.WithContext(ctx), "service", tenant.Context{TenantID: tenantID, MembershipID: membershipID}, event)
}

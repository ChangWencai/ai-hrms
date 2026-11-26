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
	return s.append(tx, actor, event)
}

package knowledge

import (
	"context"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// FileObjectExists reports whether a stored object exists for the tenant. Other
// domains use it to validate document links without reaching into this store.
func (s *Service) FileObjectExists(ctx context.Context, tenantID, fileObjectID uint64) error {
	if tenantID == 0 || fileObjectID == 0 {
		return apperr.NotFound
	}
	if _, err := s.store.FileObjectByID(ctx, tenantID, fileObjectID); err != nil {
		return apperr.From(err)
	}
	return nil
}

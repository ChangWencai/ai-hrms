package iam

import (
	"context"
	"errors"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// AccessPrinciples returns the caller's membership and role identifiers inside
// the verified tenant. Document ACL evaluation uses it; it never widens the
// caller's permission scope.
func (s *Service) AccessPrinciples(ctx context.Context) (uint64, []uint64, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return 0, nil, err
	}
	roleIDs, err := s.store.RoleIDsForMembership(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return 0, nil, err
	}
	return actor.MembershipID, roleIDs, nil
}

// MembershipExists reports whether a membership belongs to the tenant.
func (s *Service) MembershipExists(ctx context.Context, tenantID, membershipID uint64) (bool, error) {
	_, err := s.store.MembershipByID(ctx, tenantID, membershipID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) || apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return false, nil
	}
	return false, err
}

// RoleExists reports whether a role belongs to the tenant.
func (s *Service) RoleExists(ctx context.Context, tenantID, roleID uint64) (bool, error) {
	_, err := s.store.RoleByID(ctx, tenantID, roleID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) || apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return false, nil
	}
	return false, err
}

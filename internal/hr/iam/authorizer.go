package iam

import (
	"context"
	"slices"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// ValidateMembership re-verifies the live membership and returns the tenant
// context used by every domain handler.
func (s *Service) ValidateMembership(ctx context.Context, claims auth.AccessClaims) (tenant.Context, error) {
	if claims.UserID == 0 || claims.MembershipID == 0 || claims.TenantID == 0 {
		return tenant.Context{}, apperr.AuthenticationRequired
	}
	tenantRecord, err := s.store.TenantByID(ctx, claims.TenantID)
	if err != nil {
		return tenant.Context{}, apperr.AuthenticationRequired
	}
	if tenantRecord.Status != StatusActive {
		return tenant.Context{}, apperr.PermissionDenied.WithDetail("企业已停用。")
	}
	membership, err := s.store.MembershipByID(ctx, claims.TenantID, claims.MembershipID)
	if err != nil {
		return tenant.Context{}, apperr.AuthenticationRequired
	}
	if membership.UserID != claims.UserID {
		return tenant.Context{}, apperr.AuthenticationRequired
	}
	if membership.Status != StatusActive {
		return tenant.Context{}, apperr.PermissionDenied.WithDetail("成员关系已失效。")
	}
	policyVersion, err := s.store.PolicyVersion(ctx, claims.TenantID)
	if err != nil {
		return tenant.Context{}, apperr.PermissionDenied
	}
	return tenant.Context{
		TenantID:      claims.TenantID,
		UserID:        claims.UserID,
		MembershipID:  claims.MembershipID,
		PolicyVersion: policyVersion,
	}, nil
}

// ValidatePlatformOperator rejects identities without a platform role.
func (s *Service) ValidatePlatformOperator(ctx context.Context, userID uint64) error {
	allowed, err := s.store.IsPlatformOperator(ctx, userID)
	if err != nil {
		return err
	}
	if !allowed {
		return apperr.PermissionDenied
	}
	return nil
}

// Authorize enforces a permission code for the current tenant context.
func (s *Service) Authorize(ctx context.Context, code string) error {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return apperr.AuthenticationRequired
	}
	codes, err := s.store.PermissionCodesForMembership(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return apperr.PermissionDenied
	}
	if !slices.Contains(effectiveCodes(codes), code) {
		return apperr.PermissionDenied
	}
	return nil
}

// HasPermission reports whether the current member holds a permission code.
func (s *Service) HasPermission(ctx context.Context, code string) bool {
	return s.Authorize(ctx, code) == nil
}

// PermissionCodes returns the effective permission codes of the current member.
func (s *Service) PermissionCodes(ctx context.Context) ([]string, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, apperr.AuthenticationRequired
	}
	codes, err := s.store.PermissionCodesForMembership(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return nil, err
	}
	return effectiveCodes(codes), nil
}

// DataScope returns the effective data scope for a resource.
func (s *Service) DataScope(ctx context.Context, resource string) (permission.DataScope, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return "", apperr.AuthenticationRequired
	}
	scopes, err := s.store.DataScopesForMembership(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return "", apperr.PermissionDenied
	}
	if scope, ok := scopes[resource]; ok {
		return permission.DataScope(scope), nil
	}
	return permission.ScopeSelf, nil
}

// SelfEmployeeID resolves the employee record bound to the current membership.
func (s *Service) SelfEmployeeID(ctx context.Context) (uint64, bool) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return 0, false
	}
	membership, err := s.store.MembershipByID(ctx, actor.TenantID, actor.MembershipID)
	if err != nil || membership.EmployeeID == nil {
		return 0, false
	}
	return *membership.EmployeeID, true
}

// Member looks up a membership in the current tenant.
func (s *Service) Member(ctx context.Context, membershipID uint64) (TenantMembership, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return TenantMembership{}, apperr.AuthenticationRequired
	}
	return s.store.MembershipByID(ctx, actor.TenantID, membershipID)
}

// MemberByEmployee resolves the membership bound to an employee.
func (s *Service) MemberByEmployee(ctx context.Context, employeeID uint64) (TenantMembership, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return TenantMembership{}, apperr.AuthenticationRequired
	}
	return s.store.MembershipByEmployee(ctx, actor.TenantID, employeeID)
}

// MembersWithPermission lists active memberships that hold a permission code,
// used to resolve approval assignees.
func (s *Service) MembersWithPermission(ctx context.Context, code string) ([]TenantMembership, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, apperr.AuthenticationRequired
	}
	return s.store.MembershipsWithPermission(ctx, actor.TenantID, code)
}

// MemberByEmployeeInTenant resolves a membership for background consumers.
func (s *Service) MemberByEmployeeInTenant(ctx context.Context, tenantID, employeeID uint64) (TenantMembership, error) {
	return s.store.MembershipByEmployee(ctx, tenantID, employeeID)
}

// MembersWithPermissionInTenant resolves approval assignees without a tenant
// context, e.g. inside the workflow consumer.
func (s *Service) MembersWithPermissionInTenant(ctx context.Context, tenantID uint64, code string) ([]TenantMembership, error) {
	return s.store.MembershipsWithPermission(ctx, tenantID, code)
}

// MembershipDisplayNameInTenant resolves a display name for projections.
func (s *Service) MembershipDisplayNameInTenant(ctx context.Context, tenantID, membershipID uint64) (string, error) {
	membership, err := s.store.MembershipByID(ctx, tenantID, membershipID)
	if err != nil {
		return "", err
	}
	return membership.DisplayName, nil
}

// SetEmployeeDirectory wires the employee validator used by invitations after
// the composition root has constructed both domains.
func (s *Service) SetEmployeeDirectory(directory EmployeeDirectory) {
	s.employees = directory
}

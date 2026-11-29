package recruitment

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/permission"
)

type renewalIdentity struct {
	stubIdentity
	allow bool
}

func (i renewalIdentity) Authorize(_ context.Context, code string) error {
	if i.allow && code == string(permission.EmployeeContractWrite) {
		return nil
	}
	return apperr.PermissionDenied
}

type renewalDirectory struct {
	*stubHire
	scope map[uint64]struct{}
}

func (d renewalDirectory) ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error) {
	return d.scope, nil
}

func (renewalDirectory) EmploymentSnapshot(context.Context, uint64) (employee.EmploymentSnapshot, error) {
	return employee.EmploymentSnapshot{EmployeeID: 1}, nil
}

func TestContractRenewalPermissionAndOwnerScope(t *testing.T) {
	svc, ctx := newTestService(t)
	if _, err := svc.RenewEmploymentDocument(ctx, 1, RenewEmploymentDocumentInput{}); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("missing contract authorization: %v", err)
	}
	svc.hire = renewalDirectory{scope: map[uint64]struct{}{2: {}}}
	svc.identity = renewalIdentity{allow: true}
	if err := svc.authorizeContractEmployment(ctx, testEmploymentID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("out of scope: %v", err)
	}
	svc.hire = renewalDirectory{scope: map[uint64]struct{}{1: {}}}
	if err := svc.authorizeContractEmployment(ctx, testEmploymentID); err != nil {
		t.Fatalf("in scope: %v", err)
	}
}

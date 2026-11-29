package payroll

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

func TestSelfServicePayslipsRequirePublicationAndOwnership(t *testing.T) {
	svc, _, ctx := newTestService(t)
	for _, fixture := range []struct {
		id, employment uint64
		status         string
	}{
		{1, testEmploymentID, PayslipGenerated},
		{2, testEmploymentID, PayslipPublished},
		{3, otherEmployment, PayslipPublished},
	} {
		if err := svc.store.CreateRunEmployee(nil, RunEmployee{
			TenantID: testTenantID, ID: fixture.id, PayrollRunID: fixture.id,
			EmploymentID: fixture.employment, InputSnapshotCiphertext: []byte("fixture"),
		}); err != nil {
			t.Fatal(err)
		}
		if err := svc.store.CreatePayslip(nil, Payslip{
			TenantID: testTenantID, ID: fixture.id, PayrollRunEmployeeID: fixture.id,
			Status: fixture.status, GeneratedAt: svc.now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	views, err := svc.ListPayslips(ctx)
	if err != nil || len(views) != 1 || views[0].PayslipID != ids.Encode(ids.Payslip, 2) {
		t.Fatalf("published self-service list: %+v, %v", views, err)
	}
	for _, id := range []uint64{1, 3} {
		if _, err := svc.GetPayslip(ctx, id); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
			t.Fatalf("ineligible payslip %d: %v", id, err)
		}
		slip, err := svc.store.PayslipByID(ctx, testTenantID, id)
		if err != nil || slip.ViewedAt != nil {
			t.Fatalf("ineligible payslip was marked viewed: %+v, %v", slip, err)
		}
	}
	if view, err := svc.GetPayslip(ctx, 2); err != nil || view.ViewedAt == nil {
		t.Fatalf("eligible payslip: %+v, %v", view, err)
	}
}

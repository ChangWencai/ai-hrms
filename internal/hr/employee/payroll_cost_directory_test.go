package employee

import (
	"context"
	"strconv"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/permission"
)

type costTestIdentity struct {
	stubIdentity
	scope permission.DataScope
}

func (costTestIdentity) SelfEmployeeID(context.Context) (uint64, bool) { return 1, true }
func (i costTestIdentity) DataScope(context.Context, string) (permission.DataScope, error) {
	return i.scope, nil
}

func TestPayrollCostDepartmentsUsesHistoricalDepartmentScope(t *testing.T) {
	service, ctx := newTestService(t)
	service.identity = costTestIdentity{scope: permission.ScopeDepartment}
	date := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	service.now = func() time.Time { return date(time.November, 29) }
	octoberStart := date(time.October, 1)
	novemberStart := date(time.November, 1)
	otherDepartment := testDepartment + 1
	insert := func(record any) {
		t.Helper()
		if err := service.store.DB().Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []uint64{1, 2, 3, 4} {
		insert(&Employment{TenantID: testTenantID, ID: id, EmployeeID: id, EmploymentNo: strconv.FormatUint(id, 10), HiredOn: octoberStart})
	}
	insert(&Employment{TenantID: testTenantID + 1, ID: 5, EmployeeID: 5, EmploymentNo: "other", HiredOn: octoberStart})
	assignment := func(tenant, id, employmentID, department uint64, from time.Time, to *time.Time, primary bool) {
		insert(&JobAssignment{TenantID: tenant, ID: id, EmploymentID: employmentID, DepartmentID: department,
			ValidFrom: from, ValidTo: to, IsPrimary: primary})
		// GORM fills a false value from the create default; persist this secondary assignment explicitly.
		if !primary {
			if err := service.store.DB().Model(&JobAssignment{}).Where("tenant_id = ? AND id = ?", tenant, id).Update("is_primary", false).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	assignment(testTenantID, 1, 1, testDepartment, octoberStart, nil, true)
	assignment(testTenantID, 2, 2, otherDepartment, octoberStart, &novemberStart, true)
	assignment(testTenantID, 3, 2, testDepartment, novemberStart, nil, true)
	assignment(testTenantID, 4, 3, testDepartment, octoberStart, &novemberStart, true)
	assignment(testTenantID, 5, 3, otherDepartment, novemberStart, nil, true)
	assignment(testTenantID, 6, 4, testDepartment, octoberStart, nil, false)
	assignment(testTenantID+1, 7, 5, testDepartment, octoberStart, nil, true)
	ids := []uint64{1, 2, 3, 4, 5}
	oct, err := service.PayrollCostDepartments(ctx, ids, date(time.October, 31))
	if err != nil || len(oct) != 2 || oct[1].DepartmentID != testDepartment || oct[3].DepartmentID != testDepartment {
		t.Fatalf("October scoped projection: %+v, %v", oct, err)
	}
	nov, err := service.PayrollCostDepartments(ctx, ids, novemberStart)
	if err != nil || len(nov) != 2 || nov[1].DepartmentID != testDepartment || nov[2].DepartmentID != testDepartment {
		t.Fatalf("November scoped projection: %+v, %v", nov, err)
	}
	service.identity = costTestIdentity{scope: permission.ScopeTenant}
	all, err := service.PayrollCostDepartments(ctx, ids, date(time.October, 31))
	if err != nil || len(all) != 3 || all[2].DepartmentID != otherDepartment {
		t.Fatalf("tenant-wide projection: %+v, %v", all, err)
	}
	service.identity = costTestIdentity{scope: permission.ScopeSelf}
	if _, err := service.PayrollCostDepartments(ctx, nil, novemberStart); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("self scope got access: %v", err)
	}
}

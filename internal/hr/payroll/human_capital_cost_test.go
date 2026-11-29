package payroll

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
)

type costAuthorization map[string]bool

func (a costAuthorization) Authorize(_ context.Context, code string) error {
	if !a[code] {
		return apperr.PermissionDenied
	}
	return nil
}

type costDirectory func(context.Context, []uint64, time.Time) (map[uint64]employee.CostDepartment, error)

func (fn costDirectory) PayrollCostDepartments(ctx context.Context, ids []uint64, at time.Time) (map[uint64]employee.CostDepartment, error) {
	return fn(ctx, ids, at)
}

func TestHumanCapitalCost(t *testing.T) {
	service, _, ctx := newTestService(t)
	var next uint64
	insert := func(record any) {
		t.Helper()
		if err := service.store.db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	period := func(tenantID uint64, month time.Month) Period {
		start := time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC)
		record := Period{TenantID: tenantID, ID: uint64(month), YearNo: 2026, MonthNo: uint8(month), PeriodStart: start, PeriodEnd: start.AddDate(0, 1, -1)}
		insert(&record)
		return record
	}
	run := func(period Period, number uint32) Run {
		next++
		record := Run{TenantID: period.TenantID, ID: next, PayrollPeriodID: period.ID, RunNo: number, Status: RunApproved}
		insert(&record)
		return record
	}
	slip := func(run Run, employmentID uint64, gross, currency, status string) {
		next++
		ciphertext, err := service.cipher.Encrypt([]byte(fmt.Sprintf(`{"gross":%q}`, gross)))
		if err != nil {
			t.Fatal(err)
		}
		insert(&RunEmployee{TenantID: run.TenantID, ID: next, PayrollRunID: run.ID, EmploymentID: employmentID,
			CurrencyCode: currency, InputSnapshotCiphertext: []byte{1}, ResultTotalsCiphertext: ciphertext})
		insert(&Payslip{TenantID: run.TenantID, ID: next, PayrollRunEmployeeID: next, Status: status})
	}
	oct := period(testTenantID, time.October)
	nov := period(testTenantID, time.November)
	octRun := run(oct, 1)
	novRun := run(nov, 1)
	for _, id := range []uint64{101, 102, 103} {
		slip(octRun, id, "100.01", "CNY", PayslipPublished)
		slip(novRun, id, "200.00", "CNY", PayslipPublished)
	}
	correction := run(nov, 2)
	slip(correction, 101, "230.02", "CNY", PayslipPublished)
	slip(correction, 102, "999.00", "CNY", "generated")
	slip(correction, 104, "50.00", "USD", PayslipPublished)
	slip(correction, 105, "50.00", "CNY", PayslipPublished)
	slip(correction, 106, "999.00", "CNY", PayslipPublished)
	slip(correction, 107, "999.00", "CNY", PayslipPublished)
	// One October contributor may not be recovered by subtracting November
	// from the range, despite November meeting the reporting threshold.
	slip(octRun, 108, "999.00", "CNY", PayslipPublished)
	for _, id := range []uint64{108, 109, 110} {
		slip(novRun, id, "10.00", "CNY", PayslipPublished)
	}
	foreign := run(period(testTenantID+1, time.November), 1)
	slip(foreign, 101, "1000.00", "CNY", PayslipPublished)
	dec := run(period(testTenantID, time.December), 1)
	slip(dec, 101, "1000.00", "CNY", PayslipPublished)

	var dates []string
	directory := costDirectory(func(_ context.Context, ids []uint64, at time.Time) (map[uint64]employee.CostDepartment, error) {
		dates = append(dates, at.Format("2006-01-02"))
		result := map[uint64]employee.CostDepartment{}
		for _, id := range ids {
			switch id {
			case 101, 102, 103, 104:
				result[id] = employee.CostDepartment{EmployeeID: id, DepartmentID: 1}
			case 105:
				result[id] = employee.CostDepartment{EmployeeID: id, DepartmentID: 2}
			case 107:
				result[id] = employee.CostDepartment{EmployeeID: 105, DepartmentID: 2}
			case 108, 109, 110:
				result[id] = employee.CostDepartment{EmployeeID: id, DepartmentID: 3}
			}
		}
		return result, nil
	})
	grants := costAuthorization{string(permission.PayrollRecordRead): true}
	reader, err := NewHumanCapitalCostReader(service, directory, grants)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.HumanCapitalCost(context.Background(), "2026-10", "2026-11"); !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		t.Fatalf("unverified tenant: %v", err)
	}
	if _, err := reader.HumanCapitalCost(ctx, "2026-10", "2026-11"); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("missing analytics permission: %v", err)
	}
	grants[string(permission.AnalyticsMetricRead)] = true
	grants[string(permission.PayrollRecordRead)] = false
	if _, err := reader.HumanCapitalCost(ctx, "2026-10", "2026-11"); !apperr.Is(err, "PERMISSION_DENIED") || len(dates) != 0 {
		t.Fatalf("missing payroll permission reached scope lookup: %v, %v", err, dates)
	}
	grants[string(permission.PayrollRecordRead)] = true
	if _, err := reader.HumanCapitalCost(ctx, "2025-01", "2026-01"); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("unbounded date range: %v", err)
	}
	report, err := reader.HumanCapitalCost(ctx, "2026-10", "2026-11")
	want := []DepartmentCost{
		{DepartmentID: ids.Encode(ids.Department, 1), Currency: "CNY", Gross: "930.05"},
		{DepartmentID: ids.Encode(ids.Department, 3), Currency: "CNY", Gross: "30.00"},
	}
	if err != nil || !reflect.DeepEqual(report.Departments, want) || report.From != "2026-10" || report.To != "2026-11" || report.Caliber == "" {
		t.Fatalf("authorized summary = %+v, %v; want %+v", report, err, want)
	}
	wantMonthly := []MonthlyDepartmentCost{
		{Month: "2026-10", DepartmentID: ids.Encode(ids.Department, 1), Currency: "CNY", Gross: "300.03"},
		{Month: "2026-11", DepartmentID: ids.Encode(ids.Department, 1), Currency: "CNY", Gross: "630.02"},
		{Month: "2026-11", DepartmentID: ids.Encode(ids.Department, 3), Currency: "CNY", Gross: "30.00"},
	}
	if !reflect.DeepEqual(report.Monthly, wantMonthly) {
		t.Fatalf("monthly summary = %+v; want %+v", report.Monthly, wantMonthly)
	}
	if !reflect.DeepEqual(dates, []string{"2026-10-31", "2026-11-30"}) {
		t.Fatalf("historical assignment lookup dates = %v", dates)
	}
}

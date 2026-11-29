package attendance

import "testing"

func TestPayrollMonthlyInputsReturnOnlyRequestedTenantLatestVersion(t *testing.T) {
	env := newTestEnvironment(t)
	seed := []AttendanceMonthlySummary{
		{TenantID: testTenantID, ID: 10, EmploymentID: testEmploymentID, YearNo: 2026, MonthNo: 12, SourceVersion: 1, WorkedMinutes: 10, Status: SummaryClosed},
		{TenantID: testTenantID, ID: 11, EmploymentID: testEmploymentID, YearNo: 2026, MonthNo: 12, SourceVersion: 2, WorkedMinutes: 20, Status: SummaryDraft},
		{TenantID: testTenantID, ID: 12, EmploymentID: testEmploymentID + 1, YearNo: 2026, MonthNo: 12, SourceVersion: 1, WorkedMinutes: 30, Status: SummaryClosed},
		{TenantID: testTenantID + 1, ID: 13, EmploymentID: testEmploymentID, YearNo: 2026, MonthNo: 12, SourceVersion: 100, WorkedMinutes: 40, Status: SummaryClosed},
		{TenantID: testTenantID, ID: 14, EmploymentID: testEmploymentID, YearNo: 2027, MonthNo: 1, SourceVersion: 3, WorkedMinutes: 50, Status: SummaryClosed},
	}
	if err := env.db.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	out, err := env.service.PayrollMonthlyInputs(env.ctx, 2026, 12, []uint64{testEmploymentID})
	value, ok := out[testEmploymentID]
	if err != nil || !ok || len(out) != 1 || value.SummaryID != 11 || value.WorkedMinutes != 20 || value.Status != SummaryDraft || value.SourceVersion != 2 {
		t.Fatalf("payroll attendance = %+v %v", out, err)
	}
}

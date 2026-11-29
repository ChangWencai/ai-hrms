package payroll

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/platform/ids"
)

type payrollAttendanceFunc func(context.Context, int, int, []uint64) (map[uint64]attendance.PayrollMonthlyInput, error)

func (f payrollAttendanceFunc) PayrollMonthlyInputs(ctx context.Context, year, month int, employments []uint64) (map[uint64]attendance.PayrollMonthlyInput, error) {
	return f(ctx, year, month, employments)
}

type payrollPerformanceFunc func(context.Context, []uint64, int, time.Month) (map[uint64]performance.PayrollReviewGrade, error)

func (f payrollPerformanceFunc) PayrollReviewGrades(ctx context.Context, employments []uint64, year int, month time.Month) (map[uint64]performance.PayrollReviewGrade, error) {
	return f(ctx, employments, year, month)
}

func TestRunPersistsExactRuleAndAttendanceInputs(t *testing.T) {
	s, _, ctx := newTestService(t)
	s.attendance = payrollAttendanceFunc(func(_ context.Context, year, month int, ids []uint64) (map[uint64]attendance.PayrollMonthlyInput, error) {
		if year != 2026 || month != 12 || len(ids) != 1 || ids[0] != testEmploymentID {
			t.Fatalf("attendance query = %d-%d for %v", year, month, ids)
		}
		return map[uint64]attendance.PayrollMonthlyInput{testEmploymentID: {SummaryID: 13, SourceVersion: 2, WorkedMinutes: 4800, Status: "draft"}}, nil
	})
	s.SetPerformanceInputReader(payrollPerformanceFunc(func(_ context.Context, employments []uint64, year int, month time.Month) (map[uint64]performance.PayrollReviewGrade, error) {
		if year != 2026 || month != time.December || len(employments) != 1 || employments[0] != testEmploymentID {
			t.Fatalf("performance query = %d-%d for %v", year, month, employments)
		}
		return map[uint64]performance.PayrollReviewGrade{testEmploymentID: {ReviewID: 14, CycleID: 2, Grade: "A"}}, nil
	}))
	structure, err := s.CreateStructure(ctx, CreateStructureInput{Code: "std", Name: "标准薪酬", EffectiveFrom: "2026-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	structureID, _ := ids.Decode(ids.PayStructure, structure.StructureID)
	if _, err := s.ActivateStructure(ctx, structureID); err != nil {
		t.Fatal(err)
	}
	comp, err := s.CreateCompensation(ctx, CreateCompensationInput{EmploymentID: testEmploymentID, StructureID: structureID, ValidFrom: "2026-01-01", Components: []CompensationComponent{{Code: "base", Name: "基础工资", Type: "earning", Amount: "100.00"}}})
	if err != nil {
		t.Fatal(err)
	}
	period, err := s.CreatePeriod(ctx, CreatePeriodInput{Year: 2026, Month: 12})
	if err != nil {
		t.Fatal(err)
	}
	periodID, _ := ids.Decode(ids.PayrollPeriod, period.PeriodID)
	result, err := s.RunCalculation(ctx, RunCalculationInput{PeriodID: periodID})
	if err != nil || result.TotalGross != "100.00" {
		t.Fatalf("run = %+v, %v", result, err)
	}
	runID, _ := ids.Decode(ids.PayrollRun, result.RunID)
	run, err := s.store.RunByID(ctx, testTenantID, runID)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.cipher.Decrypt(run.InputSnapshotCiphertext)
	if err != nil {
		t.Fatal(err)
	}
	var snap calculationSnapshot
	if err := json.Unmarshal(plain, &snap); err != nil || snap.RuleSetID != run.RuleSetID || snap.RuleSetVersion == 0 || !json.Valid(snap.Rules) || snap.CalculatorVersion != run.CalculatorVersion {
		t.Fatalf("rule snapshot = %+v, %v", snap, err)
	}
	rows, err := s.store.RunEmployees(ctx, testTenantID, runID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d %v", len(rows), err)
	}
	plain, err = s.cipher.Decrypt(rows[0].InputSnapshotCiphertext)
	if err != nil {
		t.Fatal(err)
	}
	var employeeSnap calculationEmployeeSnapshot
	compID, _ := ids.Decode(ids.Compensation, comp.CompensationID)
	if err := json.Unmarshal(plain, &employeeSnap); err != nil || employeeSnap.CompensationID != compID || employeeSnap.PayStructureID != structureID || len(employeeSnap.Components) != 1 || employeeSnap.Components[0].Amount != "100.00" || employeeSnap.Attendance == nil || employeeSnap.Attendance.SummaryID != 13 || employeeSnap.Attendance.SourceVersion != 2 {
		t.Fatalf("employee snapshot = %+v, %v", employeeSnap, err)
	}
	if employeeSnap.Performance == nil || employeeSnap.Performance.ReviewID != 14 || employeeSnap.Performance.CycleID != 2 || employeeSnap.Performance.Grade != "A" {
		t.Fatalf("unexpected performance snapshot: %+v", employeeSnap.Performance)
	}
}

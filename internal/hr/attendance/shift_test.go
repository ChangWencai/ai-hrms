package attendance

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

func TestCreateShiftDerivesCrossesMidnightAndWorkMinutes(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	// Day shift: 09:00-18:00 with 60 minutes break.
	day, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "DAY", Name: "白班", StartLocalTime: "09:00", EndLocalTime: "18:00", BreakMinutes: 60,
	})
	if err != nil {
		t.Fatalf("create day shift: %v", err)
	}
	if day.CrossesMidnight {
		t.Fatal("day shift must not cross midnight")
	}
	if day.WorkMinutes != 8*60 {
		t.Fatalf("work minutes = %d", day.WorkMinutes)
	}
	// Night shift: 22:00-06:00 crosses midnight.
	night, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "NIGHT", Name: "夜班", StartLocalTime: "22:00", EndLocalTime: "06:00",
	})
	if err != nil {
		t.Fatalf("create night shift: %v", err)
	}
	if !night.CrossesMidnight {
		t.Fatal("night shift must cross midnight")
	}
	if night.WorkMinutes != 8*60 {
		t.Fatalf("night work minutes = %d", night.WorkMinutes)
	}
	// A seconds component is normalised away.
	normalized, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "FLEX", Name: "弹性班", StartLocalTime: "10:00:00", EndLocalTime: "19:00:00",
	})
	if err != nil {
		t.Fatalf("create flex shift: %v", err)
	}
	if normalized.StartLocalTime != "10:00" || normalized.EndLocalTime != "19:00" {
		t.Fatalf("normalised = %s-%s", normalized.StartLocalTime, normalized.EndLocalTime)
	}
}

func TestCreateShiftValidatesInput(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	cases := []struct {
		name  string
		input CreateShiftInput
	}{
		{name: "missing code", input: CreateShiftInput{Name: "班次", StartLocalTime: "09:00", EndLocalTime: "18:00"}},
		{name: "missing name", input: CreateShiftInput{Code: "X1", StartLocalTime: "09:00", EndLocalTime: "18:00"}},
		{name: "bad start", input: CreateShiftInput{Code: "X2", Name: "班次", StartLocalTime: "25:00", EndLocalTime: "18:00"}},
		{name: "bad end", input: CreateShiftInput{Code: "X3", Name: "班次", StartLocalTime: "09:00", EndLocalTime: "9:75"}},
		{name: "same times", input: CreateShiftInput{Code: "X4", Name: "班次", StartLocalTime: "09:00", EndLocalTime: "09:00"}},
		{name: "break exceeds shift", input: CreateShiftInput{Code: "X5", Name: "班次", StartLocalTime: "09:00", EndLocalTime: "10:00", BreakMinutes: 60}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := environment.service.CreateShift(environment.ctx, testCase.input); !apperr.Is(err, "VALIDATION_FAILED") {
				t.Fatalf("error = %v", err)
			}
		})
	}
	// Duplicate codes are reported as a conflict.
	if _, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "DUP", Name: "班次", StartLocalTime: "09:00", EndLocalTime: "18:00",
	}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if _, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "DUP", Name: "重复", StartLocalTime: "09:00", EndLocalTime: "18:00",
	}); err == nil {
		t.Fatal("duplicate shift code must be rejected")
	}
}

func TestAssignSchedulesCreatesRowsAndIsIdempotent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	shift, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "S1", Name: "早班", StartLocalTime: "08:00", EndLocalTime: "17:00",
	})
	if err != nil {
		t.Fatalf("create shift: %v", err)
	}
	shiftID := mustDecodeID(t, ids.Shift, shift.ShiftID)
	input := AssignSchedulesInput{
		ShiftID: shiftID, EmploymentIDs: []uint64{testEmploymentID},
		FromDate: "2027-06-01", ToDate: "2027-06-03",
	}
	views, err := environment.service.AssignSchedules(environment.ctx, input)
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if len(views) != 3 {
		t.Fatalf("schedules = %d", len(views))
	}
	// Re-assigning the same slot updates instead of creating duplicates.
	again, err := environment.service.AssignSchedules(environment.ctx, input)
	if err != nil {
		t.Fatalf("re-assign: %v", err)
	}
	if len(again) != 3 {
		t.Fatalf("re-assign returned %d", len(again))
	}
	var rows int64
	if err := environment.db.Model(&ShiftSchedule{}).Where("tenant_id = ?", testTenantID).Count(&rows).Error; err != nil {
		t.Fatalf("count schedules: %v", err)
	}
	if rows != 3 {
		t.Fatalf("schedule rows = %d, want 3", rows)
	}
	listed, err := environment.service.ListSchedules(environment.ctx, testEmploymentID, "2027-06-01", "2027-06-03")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 3 || listed[0].WorkDate != "2027-06-01" {
		t.Fatalf("listed = %+v", listed)
	}
}

func TestAssignSchedulesValidatesInput(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	shift, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "S2", Name: "早班", StartLocalTime: "08:00", EndLocalTime: "17:00",
	})
	if err != nil {
		t.Fatalf("create shift: %v", err)
	}
	shiftID := mustDecodeID(t, ids.Shift, shift.ShiftID)
	cases := []struct {
		name  string
		input AssignSchedulesInput
	}{
		{name: "no employments", input: AssignSchedulesInput{ShiftID: shiftID, FromDate: "2027-06-01", ToDate: "2027-06-02"}},
		{name: "bad from date", input: AssignSchedulesInput{ShiftID: shiftID, EmploymentIDs: []uint64{testEmploymentID}, FromDate: "06/01", ToDate: "2027-06-02"}},
		{name: "end before start", input: AssignSchedulesInput{ShiftID: shiftID, EmploymentIDs: []uint64{testEmploymentID}, FromDate: "2027-06-05", ToDate: "2027-06-01"}},
		{name: "range too large", input: AssignSchedulesInput{ShiftID: shiftID, EmploymentIDs: []uint64{testEmploymentID}, FromDate: "2027-01-01", ToDate: "2027-12-31"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := environment.service.AssignSchedules(environment.ctx, testCase.input); !apperr.Is(err, "VALIDATION_FAILED") {
				t.Fatalf("error = %v", err)
			}
		})
	}
	// An unknown shift must be reported as not found.
	if _, err := environment.service.AssignSchedules(environment.ctx, AssignSchedulesInput{
		ShiftID: 999999, EmploymentIDs: []uint64{testEmploymentID}, FromDate: "2027-06-01", ToDate: "2027-06-02",
	}); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("unknown shift error = %v", err)
	}
}

func TestListShiftsFiltersByStatus(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	if _, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "ACT", Name: "在用班次", StartLocalTime: "09:00", EndLocalTime: "18:00",
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	active, err := environment.service.ListShifts(environment.ctx, ShiftActive)
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	if len(active) != 1 {
		t.Fatalf("active = %d", len(active))
	}
	inactive, err := environment.service.ListShifts(environment.ctx, ShiftInactive)
	if err != nil {
		t.Fatalf("list inactive: %v", err)
	}
	if len(inactive) != 0 {
		t.Fatalf("inactive = %d", len(inactive))
	}
}

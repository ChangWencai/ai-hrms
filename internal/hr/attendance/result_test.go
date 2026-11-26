package attendance

import (
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// seedPunch inserts a punch at the given wall-clock time on a date.
func seedPunch(t *testing.T, environment *testEnvironment, at time.Time, punchType string) {
	t.Helper()
	punchID, err := environment.service.store.NewID()
	if err != nil {
		t.Fatalf("new punch id: %v", err)
	}
	record := Punch{
		TenantID: testTenantID, ID: punchID, EmploymentID: testEmploymentID,
		SourceCode: "manual", PunchType: punchType, PunchedAtUTC: at, Timezone: "Asia/Shanghai",
	}
	if err := environment.db.Create(&record).Error; err != nil {
		t.Fatalf("seed punch: %v", err)
	}
}

func TestCalculateDailyNormalDay(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	// 2027-03-01 is a Monday; the default policy works 09:00-18:00 with a break.
	day := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	seedPunch(t, environment, day.Add(9*time.Hour), PunchTypeIn)
	seedPunch(t, environment, day.Add(18*time.Hour), PunchTypeOut)
	view, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-01",
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	if view.Status != ResultNormal {
		t.Fatalf("status = %s (late=%d early=%d)", view.Status, view.LateMinutes, view.EarlyLeaveMinutes)
	}
	if view.ScheduledMinutes != 480 {
		t.Fatalf("scheduled minutes = %d", view.ScheduledMinutes)
	}
	if view.WorkedMinutes != 540 {
		t.Fatalf("worked minutes = %d", view.WorkedMinutes)
	}
	if view.AbsenceMinutes != 0 {
		t.Fatalf("absence minutes = %d", view.AbsenceMinutes)
	}
}

func TestCalculateDailyLateAndEarlyLeave(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	day := time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC)
	seedPunch(t, environment, day.Add(9*time.Hour+30*time.Minute), PunchTypeIn)
	seedPunch(t, environment, day.Add(17*time.Hour), PunchTypeOut)
	view, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-02",
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	if view.LateMinutes != 30 {
		t.Fatalf("late minutes = %d", view.LateMinutes)
	}
	if view.EarlyLeaveMinutes != 60 {
		t.Fatalf("early leave minutes = %d", view.EarlyLeaveMinutes)
	}
	if view.Status != ResultLate {
		t.Fatalf("status = %s", view.Status)
	}
}

func TestCalculateDailyAbsentWithoutPunches(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	view, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-03",
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	if view.Status != ResultAbsent {
		t.Fatalf("status = %s", view.Status)
	}
	if view.AbsenceMinutes != uint32(view.ScheduledMinutes) || view.AbsenceMinutes == 0 {
		t.Fatalf("absence = %d scheduled = %d", view.AbsenceMinutes, view.ScheduledMinutes)
	}
}

func TestCalculateDailyRestDay(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	// 2027-03-06 is a Saturday.
	view, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-06",
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	if view.Status != ResultRestDay {
		t.Fatalf("status = %s", view.Status)
	}
	if view.ScheduledMinutes != 0 || view.AbsenceMinutes != 0 {
		t.Fatalf("rest day scheduled=%d absence=%d", view.ScheduledMinutes, view.AbsenceMinutes)
	}
}

func TestCalculateDailyUsesShiftSchedule(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	shift, err := environment.service.CreateShift(environment.ctx, CreateShiftInput{
		Code: "N1", Name: "夜班", StartLocalTime: "20:00", EndLocalTime: "04:00",
	})
	if err != nil {
		t.Fatalf("create shift: %v", err)
	}
	if _, assignErr := environment.service.AssignSchedules(environment.ctx, AssignSchedulesInput{
		ShiftID: mustDecodeID(t, "shf_", shift.ShiftID), EmploymentIDs: []uint64{testEmploymentID},
		FromDate: "2027-03-08", ToDate: "2027-03-08",
	}); assignErr != nil {
		t.Fatalf("assign: %v", assignErr)
	}
	// A crossing-midnight shift is scheduled on the work date; its window ends on
	// the following day, so the out-punch lives just after midnight and the
	// calculation window is widened to cover the shift.
	day := time.Date(2027, 3, 8, 0, 0, 0, 0, time.UTC)
	seedPunch(t, environment, day.Add(20*time.Hour), PunchTypeIn)
	seedPunch(t, environment, day.Add(28*time.Hour), PunchTypeOut)
	view, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-08",
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	// A crossing-midnight shift schedules 8 hours regardless of the weekday policy.
	if view.ScheduledMinutes != 480 {
		t.Fatalf("scheduled minutes = %d", view.ScheduledMinutes)
	}
	if view.Status != ResultNormal {
		t.Fatalf("status = %s", view.Status)
	}
}

func TestRecalculationKeepsCorrectionHistory(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	day := time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC)
	seedPunch(t, environment, day.Add(9*time.Hour), PunchTypeIn)
	seedPunch(t, environment, day.Add(18*time.Hour), PunchTypeOut)
	first, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-04",
	})
	if err != nil {
		t.Fatalf("first calculate: %v", err)
	}
	second, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
		EmploymentID: testEmploymentID, WorkDate: "2027-03-04",
	})
	if err != nil {
		t.Fatalf("second calculate: %v", err)
	}
	if first.ResultID == second.ResultID {
		t.Fatal("recalculation must create a new correction row")
	}
	if second.CorrectionNo != first.CorrectionNo+1 {
		t.Fatalf("correction = %d, want %d", second.CorrectionNo, first.CorrectionNo+1)
	}
	listed, err := environment.service.ListDailyResults(environment.ctx, testEmploymentID, "2027-03-04", "2027-03-04")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("history rows = %d, want 2", len(listed))
	}
}

func TestCalculateDailyValidatesInput(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	if _, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{EmploymentID: testEmploymentID, WorkDate: "03/01"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("bad date error = %v", err)
	}
	if _, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{WorkDate: "2027-03-01"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("missing employment error = %v", err)
	}
}

func TestCalculateMonthlyAggregatesResults(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	// Monday 2027-03-01 normal, Tuesday late; Wednesday absent.
	day1 := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	seedPunch(t, environment, day1.Add(9*time.Hour), PunchTypeIn)
	seedPunch(t, environment, day1.Add(18*time.Hour), PunchTypeOut)
	day2 := time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC)
	seedPunch(t, environment, day2.Add(9*time.Hour+30*time.Minute), PunchTypeIn)
	seedPunch(t, environment, day2.Add(18*time.Hour), PunchTypeOut)
	for _, date := range []string{"2027-03-01", "2027-03-02", "2027-03-03"} {
		if _, err := environment.service.CalculateDaily(environment.ctx, CalculateDailyInput{
			EmploymentID: testEmploymentID, WorkDate: date,
		}); err != nil {
			t.Fatalf("calculate %s: %v", date, err)
		}
	}
	summaries, err := environment.service.CalculateMonthly(environment.ctx, CalculateMonthlyInput{Year: 2027, Month: 3})
	if err != nil {
		t.Fatalf("calculate monthly: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summaries = %d", len(summaries))
	}
	summary := summaries[0]
	if summary.WorkedMinutes == 0 {
		t.Fatalf("worked minutes = %d", summary.WorkedMinutes)
	}
	// Late day and absent day are exceptions.
	if summary.ExceptionDays != 2 {
		t.Fatalf("exception days = %d", summary.ExceptionDays)
	}
	if summary.Status != SummaryDraft {
		t.Fatalf("status = %s", summary.Status)
	}
	// Recalculation keeps the previous summary and adds a new version.
	again, err := environment.service.CalculateMonthly(environment.ctx, CalculateMonthlyInput{Year: 2027, Month: 3})
	if err != nil {
		t.Fatalf("recalculate: %v", err)
	}
	if len(again) != 1 || again[0].SummaryID == summary.SummaryID {
		t.Fatalf("recalculation must add a version: %+v", again)
	}
}

func TestListMonthlySummariesAndValidation(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	if _, err := environment.service.CalculateMonthly(environment.ctx, CalculateMonthlyInput{Year: 2027, Month: 13}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid month error = %v", err)
	}
	items, err := environment.service.ListMonthlySummaries(environment.ctx, 2027, 4)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d", len(items))
	}
}

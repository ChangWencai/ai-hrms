package performance

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

func TestPayrollReviewGradesScopeAndEligibility(t *testing.T) {
	svc, ctx := newTestService(t)
	const year = 2028 // Leap February exercises the inclusive last-day boundary.
	const first, last = "2028-02-01", "2028-02-29"
	payrollCycle(t, svc, testTenantID, 1, "monthly", CycleClosed, first, last)
	payrollCycle(t, svc, testTenantID, 2, "monthly", CycleOpen, first, last)
	payrollCycle(t, svc, testTenantID, 3, "monthly", CycleClosed, "2028-03-01", "2028-03-31")
	payrollCycle(t, svc, testTenantID, 4, "monthly", CycleClosed, "2028-02-02", last)
	payrollCycle(t, svc, testTenantID, 5, "quarterly", CycleClosed, "2027-12-01", last)
	payrollCycle(t, svc, testTenantID, 6, "monthly", CycleClosed, first, "2028-03-01")
	payrollCycle(t, svc, testTenantID+1, 1, "monthly", CycleClosed, first, last)
	payrollCycle(t, svc, testTenantID+1, 7, "monthly", CycleClosed, first, last)

	payrollReview(t, svc, testTenantID, 1, 1, testEmploymentID, ReviewManager, ReviewAcknowledged, " b ")
	for _, row := range []struct {
		tenantID, id, cycleID, employmentID uint64
		kind, status                        string
	}{
		{testTenantID, 2, 1, testEmploymentID, ReviewSelf, ReviewAcknowledged},
		{testTenantID, 3, 1, testEmploymentID, ReviewPeer, ReviewAcknowledged},
		{testTenantID, 4, 1, testEmploymentID, ReviewManager, ReviewSubmitted},
		{testTenantID, 5, 1, testEmploymentID, ReviewManager, ReviewDraft},
		{testTenantID, 6, 2, testEmploymentID, ReviewManager, ReviewAcknowledged},
		{testTenantID, 7, 3, testEmploymentID, ReviewManager, ReviewAcknowledged},
		{testTenantID, 8, 4, testEmploymentID, ReviewManager, ReviewAcknowledged},
		{testTenantID, 9, 5, testEmploymentID, ReviewManager, ReviewAcknowledged},
		{testTenantID, 10, 6, testEmploymentID, ReviewManager, ReviewAcknowledged},
		{testTenantID, 11, 1, testEmploymentID + 2, ReviewManager, ReviewAcknowledged},
		{testTenantID + 1, 1, 1, testEmploymentID, ReviewManager, ReviewAcknowledged},
		{testTenantID, 12, 7, testEmploymentID, ReviewManager, ReviewAcknowledged},
	} {
		// Ineligible rows deliberately have no grade in the documented alphabet.
		payrollReview(t, svc, row.tenantID, row.id, row.cycleID, row.employmentID, row.kind, row.status, "unknown")
	}
	got, err := svc.PayrollReviewGrades(ctx, []uint64{testEmploymentID, testEmploymentID + 1, testEmploymentID}, year, time.February)
	want := map[uint64]PayrollReviewGrade{testEmploymentID: {ReviewID: 1, CycleID: 1, Grade: "B"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("grades = %+v, %v; want %+v", got, err, want)
	}
	if got, err := svc.PayrollReviewGrades(ctx, nil, year, time.February); err != nil || len(got) != 0 {
		t.Fatalf("empty employment IDs = %+v, %v", got, err)
	}
	if _, err := svc.PayrollReviewGrades(ctx, []uint64{0}, year, time.February); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("zero employment ID = %v", err)
	}
	if _, err := svc.PayrollReviewGrades(ctx, nil, year, time.Month(13)); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid month = %v", err)
	}
	if _, err := svc.PayrollReviewGrades(context.Background(), nil, year, time.February); err == nil {
		t.Fatal("expected verified tenant context to be required even for an empty input")
	}
}

func TestPayrollReviewGradesFailsClosed(t *testing.T) {
	for _, fixture := range []struct {
		name, code, grade string
		sameEmployment    bool
		secondCycle       bool
	}{
		{"two reviewers in one cycle", "PERFORMANCE_PAYROLL_REVIEW_AMBIGUOUS", "A", true, false},
		{"two cycles in the same month", "PERFORMANCE_PAYROLL_REVIEW_AMBIGUOUS", "A", true, true},
		{"unsupported grade", "PERFORMANCE_PAYROLL_GRADE_INVALID", "unknown", false, false},
		{"missing ciphertext", "PERFORMANCE_PAYROLL_GRADE_INVALID", "", false, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			svc, ctx := newTestService(t)
			payrollCycle(t, svc, testTenantID, 1, "monthly", CycleClosed, "2026-12-01", "2026-12-31")
			payrollReview(t, svc, testTenantID, 1, 1, testEmploymentID, ReviewManager, ReviewAcknowledged, "S")
			cycleID, employmentID := uint64(1), testEmploymentID
			if fixture.secondCycle {
				cycleID++
				payrollCycle(t, svc, testTenantID, cycleID, "monthly", CycleClosed, "2026-12-01", "2026-12-31")
			}
			if !fixture.sameEmployment {
				employmentID++
			}
			payrollReview(t, svc, testTenantID, 2, cycleID, employmentID, ReviewManager, ReviewAcknowledged, fixture.grade)
			got, err := svc.PayrollReviewGrades(ctx, []uint64{testEmploymentID, testEmploymentID + 1}, 2026, time.December)
			if got != nil || !apperr.Is(err, fixture.code) {
				t.Fatalf("grades = %+v, %v; want no results and %s", got, err, fixture.code)
			}
		})
	}
}

func payrollCycle(t *testing.T, svc *Service, tenantID, id uint64, kind, status, first, last string) {
	t.Helper()
	startsOn, err := parseDate(first)
	if err != nil {
		t.Fatal(err)
	}
	endsOn, err := parseDate(last)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreateCycle(nil, Cycle{
		TenantID: tenantID, ID: id, Code: strconv.FormatUint(id, 10),
		CycleType: kind, Status: status, StartsOn: startsOn, EndsOn: endsOn,
	}); err != nil {
		t.Fatal(err)
	}
}

func payrollReview(t *testing.T, svc *Service, tenantID, id, cycleID, employmentID uint64, kind, status, grade string) {
	t.Helper()
	var sealed []byte
	if grade != "" {
		var err error
		sealed, err = svc.cipher.EncryptString(grade)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.store.CreateReview(nil, Review{
		TenantID: tenantID, ID: id, CycleID: cycleID, SubjectEmploymentID: employmentID, ReviewerMembershipID: id,
		ReviewType: kind, Status: status, OverallRatingCiphertext: sealed, NarrativeCiphertext: []byte("excluded from projection"),
	}); err != nil {
		t.Fatal(err)
	}
}

package performance

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
)

type scopedReviewDirectory struct {
	stubEmployment
	scope map[uint64]struct{}
}

func (d scopedReviewDirectory) ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error) {
	return d.scope, nil
}

func (d scopedReviewDirectory) PayrollEmployments(context.Context) ([]employee.PayrollEmployment, error) {
	return []employee.PayrollEmployment{
		{EmploymentID: testEmploymentID, EmployeeID: 1},
		{EmploymentID: testEmploymentID + 1, EmployeeID: 2},
	}, nil
}

func TestReviewReadPolicy(t *testing.T) {
	svc, ctx := newTestService(t)
	for _, tc := range []struct {
		name              string
		reviewer, subject uint64
		wantSubject       bool
		wantDenied        bool
	}{
		{"assigned reviewer", testMembershipID, testEmploymentID + 1, false, false},
		{"review subject", testMembershipID + 1, testEmploymentID, true, false},
		{"unrelated member", testMembershipID + 1, testEmploymentID + 1, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			review := Review{ReviewerMembershipID: tc.reviewer, SubjectEmploymentID: tc.subject}
			subject, err := svc.authorizeReviewRead(ctx, review, testMembershipID)
			if tc.wantDenied {
				if !apperr.Is(err, "RESOURCE_NOT_FOUND") {
					t.Fatalf("expected invisible review: %v", err)
				}
			} else if err != nil || subject != tc.wantSubject {
				t.Fatalf("subject=%v, err=%v", subject, err)
			}
		})
	}
}

func TestReviewListParticipantFilter(t *testing.T) {
	svc, ctx := newTestService(t)
	for _, review := range []Review{
		{TenantID: testTenantID, ID: 1, CycleID: 1, ReviewerMembershipID: testMembershipID, SubjectEmploymentID: testEmploymentID + 1},
		{TenantID: testTenantID, ID: 2, CycleID: 1, ReviewerMembershipID: testMembershipID + 1, SubjectEmploymentID: testEmploymentID},
		{TenantID: testTenantID, ID: 3, CycleID: 1, ReviewerMembershipID: testMembershipID + 1, SubjectEmploymentID: testEmploymentID + 1},
		{TenantID: testTenantID + 1, ID: 1, CycleID: 1, ReviewerMembershipID: testMembershipID, SubjectEmploymentID: testEmploymentID},
	} {
		if err := svc.store.CreateReview(nil, review); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := svc.store.Reviews(ctx, testTenantID, 1, 0, testMembershipID, []uint64{testEmploymentID}, "", 100)
	if err != nil || len(rows) != 2 {
		t.Fatalf("participant list: %v, %v", rows, err)
	}
	for _, row := range rows {
		if row.TenantID != testTenantID || row.ID == 3 {
			t.Fatalf("unexpected review in participant list: %v", row)
		}
	}
	rows, err = svc.store.Reviews(ctx, testTenantID, 1, 0, testMembershipID, nil, "", 100)
	if err != nil || len(rows) != 1 || rows[0].ID != 1 || rows[0].TenantID != testTenantID {
		t.Fatalf("reviewer-only list: %v, %v", rows, err)
	}
}

func TestReviewAssignmentRequiresEmployeeScope(t *testing.T) {
	svc, ctx := newTestService(t)
	svc.employment = scopedReviewDirectory{scope: map[uint64]struct{}{2: {}}}
	if err := svc.authorizeReviewerAssignment(ctx, testTenantID, testMembershipID, testMembershipID, testEmploymentID, nil); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("out-of-scope employment: %v", err)
	}
	svc.employment = scopedReviewDirectory{scope: map[uint64]struct{}{1: {}}}
	if err := svc.authorizeReviewerAssignment(ctx, testTenantID, testMembershipID, testMembershipID, testEmploymentID, nil); err != nil {
		t.Fatalf("in-scope employment: %v", err)
	}
	if err := svc.authorizeReviewerAssignment(ctx, testTenantID, testMembershipID, testMembershipID+1, testEmploymentID, nil); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("delegation without tenant scope: %v", err)
	}
}

func TestPerformanceAggregatesRespectEmployeeScope(t *testing.T) {
	svc, ctx := newTestService(t)
	startsOn, _ := parseDate("2026-10-01")
	endsOn, _ := parseDate("2026-12-31")
	if err := svc.store.CreateCycle(nil, Cycle{
		TenantID: testTenantID, ID: 1, Code: "2026Q4", Name: "Q4",
		CycleType: "quarterly", StartsOn: startsOn, EndsOn: endsOn, Status: CycleClosed,
	}); err != nil {
		t.Fatal(err)
	}
	for index, item := range []struct {
		employmentID uint64
		rating       string
	}{
		{employmentID: testEmploymentID, rating: "A"},
		{employmentID: testEmploymentID + 1, rating: "B"},
	} {
		rating, err := svc.cipher.EncryptString(item.rating)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.store.CreateReview(nil, Review{
			TenantID: testTenantID, ID: uint64(index + 1), CycleID: 1,
			SubjectEmploymentID: item.employmentID, Status: ReviewSubmitted,
			OverallRatingCiphertext: rating,
		}); err != nil {
			t.Fatal(err)
		}
	}
	svc.employment = scopedReviewDirectory{scope: map[uint64]struct{}{2: {}}}

	cycles, err := svc.ListCycles(ctx, "")
	if err != nil {
		t.Fatalf("list cycles: %v", err)
	}
	if len(cycles) != 1 || cycles[0].ReviewCount != 1 {
		t.Fatalf("cycle count includes out-of-scope reviews: %+v", cycles)
	}
	distribution, err := svc.CycleDistribution(ctx, 1)
	if err != nil {
		t.Fatalf("cycle distribution: %v", err)
	}
	if distribution.Total != 1 || distribution.Submitted != 1 ||
		distribution.Counts["A"] != 0 || distribution.Counts["B"] != 1 {
		t.Fatalf("distribution includes out-of-scope reviews: %+v", distribution)
	}
}

func TestReviewActionsRequireTheirAssignedParticipant(t *testing.T) {
	svc, ctx := newTestService(t)
	const reviewerID = testMembershipID + 1
	if err := svc.store.CreateReview(nil, Review{
		TenantID: testTenantID, ID: 1, ReviewerMembershipID: reviewerID,
		SubjectEmploymentID: testEmploymentID, Status: ReviewDraft, ReviewType: ReviewManager,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreateGoal(nil, Goal{TenantID: testTenantID, ID: 1, ReviewID: 1, Status: GoalConfirmed}); err != nil {
		t.Fatal(err)
	}
	for name, check := range map[string]func() error{
		"submit":                func() error { _, err := svc.SubmitReview(ctx, 1, SubmitReviewInput{}); return err },
		"goal creation":         func() error { _, err := svc.AddGoal(ctx, 1, AddGoalInput{}); return err },
		"goal update":           func() error { _, err := svc.UpdateGoal(ctx, 1, GoalUpdateInput{}); return err },
		"confirmed goal replay": func() error { _, err := svc.ConfirmGoal(ctx, 1); return err },
		"interview note":        func() error { _, err := svc.AddInterviewNote(ctx, 1, InterviewNoteInput{}); return err },
	} {
		t.Run(name, func(t *testing.T) {
			if err := check(); !apperr.Is(err, "PERMISSION_DENIED") {
				t.Fatalf("expected reviewer-only action: %v", err)
			}
		})
	}
}

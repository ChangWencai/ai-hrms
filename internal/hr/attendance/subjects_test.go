package attendance

import (
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
)

// TestEmploymentForWorkflowSubject covers every attendance approval subject. The
// workflow assignee resolver depends on this mapping; when it returned nothing,
// attendance approvals started blocked with no approver.
func TestEmploymentForWorkflowSubject(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)

	tripStart := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	trip, err := environment.service.SubmitBusinessTrip(environment.ctx, SubmitBusinessTripInput{
		Destination: "北京",
		StartsAt:    tripStart.Format(time.RFC3339),
		EndsAt:      tripStart.Add(6 * time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "subj-trip"})
	if err != nil {
		t.Fatalf("submit trip: %v", err)
	}
	overtime, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		StartsAt: start.Format(time.RFC3339),
		EndsAt:   start.Add(time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "subj-ot"})
	if err != nil {
		t.Fatalf("submit overtime: %v", err)
	}
	adjustment, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		PunchType: PunchTypeIn, PunchAt: start.Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "subj-adj"})
	if err != nil {
		t.Fatalf("submit adjustment: %v", err)
	}

	cases := []struct {
		subjectType string
		encodedID   string
		prefix      string
	}{
		{SubjectOvertimeApplication, overtime.ApplicationID, ids.Overtime},
		{SubjectBusinessTripApplication, trip.ApplicationID, ids.BusinessTrip},
		{SubjectAttendanceAdjustment, adjustment.AdjustmentID, ids.Adjustment},
	}
	for _, testCase := range cases {
		t.Run(testCase.subjectType, func(t *testing.T) {
			subjectID := mustDecodeID(t, testCase.prefix, testCase.encodedID)
			employmentID, handled, err := environment.service.EmploymentForWorkflowSubject(
				environment.ctx, testTenantID, testCase.subjectType, subjectID)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if !handled {
				t.Fatalf("%s must be handled", testCase.subjectType)
			}
			if employmentID != testEmploymentID {
				t.Fatalf("employment = %d, want %d", employmentID, testEmploymentID)
			}
		})
	}

	// Unknown subjects are reported as unhandled so other domains can claim them.
	if _, handled, err := environment.service.EmploymentForWorkflowSubject(
		environment.ctx, testTenantID, "unknown_subject", 1); err != nil || handled {
		t.Fatalf("unknown subject handled=%v err=%v", handled, err)
	}
}

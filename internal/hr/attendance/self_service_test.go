package attendance

import (
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// TestSelfServiceSubmissionsResolveOwnEmployment verifies that self-service
// submissions omit employmentId and still record the requester's employment.
func TestSelfServiceSubmissionsResolveOwnEmployment(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)

	overtime, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		StartsAt: start.Format(time.RFC3339),
		EndsAt:   start.Add(time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "self-ot-1"})
	if err != nil {
		t.Fatalf("self overtime: %v", err)
	}
	if overtime.EmploymentID != ids.Encode(ids.Employment, testEmploymentID) {
		t.Fatalf("overtime employment = %s", overtime.EmploymentID)
	}

	tripStart := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	trip, err := environment.service.SubmitBusinessTrip(environment.ctx, SubmitBusinessTripInput{
		Destination: "上海",
		StartsAt:    tripStart.Format(time.RFC3339),
		EndsAt:      tripStart.Add(12 * time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "self-trip-1"})
	if err != nil {
		t.Fatalf("self trip: %v", err)
	}
	if trip.EmploymentID != ids.Encode(ids.Employment, testEmploymentID) {
		t.Fatalf("trip employment = %s", trip.EmploymentID)
	}

	adjustment, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		PunchType: PunchTypeIn,
		PunchAt:   start.Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "self-adj-1"})
	if err != nil {
		t.Fatalf("self adjustment: %v", err)
	}
	if adjustment.EmploymentID != ids.Encode(ids.Employment, testEmploymentID) {
		t.Fatalf("adjustment employment = %s", adjustment.EmploymentID)
	}
}

// TestSelfServiceSubmissionRejectsForeignEmployment ensures a member cannot
// submit an attendance request for someone else's employment.
func TestSelfServiceSubmissionRejectsForeignEmployment(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		EmploymentID: testEmploymentID + 1,
		StartsAt:     start.Format(time.RFC3339),
		EndsAt:       start.Add(time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "foreign-ot-1"}); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("foreign employment error = %v", err)
	}
}

// TestSelfServiceSubmissionRequiresEmployeeProfile rejects submissions when the
// membership has no linked employee profile.
func TestSelfServiceSubmissionRequiresEmployeeProfile(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	environment.service.identity = stubIdentity{}
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		StartsAt: start.Format(time.RFC3339),
		EndsAt:   start.Add(time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "no-profile-1"}); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("missing profile error = %v", err)
	}
}

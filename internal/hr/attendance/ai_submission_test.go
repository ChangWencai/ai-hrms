package attendance

import (
	"testing"
	"time"
)

func TestCommittedAISubmissionDoesNotTrustHTTPKeys(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)
	const key = "run:123:attendance.adjustment_request.submit:1"
	if _, err := env.service.SubmitAdjustment(env.ctx, SubmitAdjustmentInput{
		PunchType: PunchTypeIn, PunchAt: time.Now().Add(-time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: key}); err != nil {
		t.Fatal(err)
	}
	if id, err := env.service.CommittedAISubmission(env.ctx, testTenantID, testMembershipID, SubjectAttendanceAdjustment, key); err != nil || id != 0 {
		t.Fatalf("ordinary HTTP key reported as committed AI submission: %d, %v", id, err)
	}
}

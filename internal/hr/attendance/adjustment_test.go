package attendance

import (
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
)

func TestSubmitAdjustmentCreatesRequestAndEvent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	punchAt := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	view, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		EmploymentID: testEmploymentID,
		PunchType:    PunchTypeIn,
		PunchAt:      punchAt.Format(time.RFC3339),
		Reason:       "忘记打卡",
	}, RequestMeta{IdempotencyKey: "adj-key-1"})
	if err != nil {
		t.Fatalf("submit adjustment: %v", err)
	}
	if view.Status != AdjustmentPending {
		t.Fatalf("status = %s", view.Status)
	}
	if view.RequestedPunchType != PunchTypeIn {
		t.Fatalf("punch type = %s", view.RequestedPunchType)
	}
	if view.Reason != "忘记打卡" {
		t.Fatalf("reason = %q", view.Reason)
	}
	var queued int64
	if err := environment.db.Model(&outbox.Event{}).
		Where("tenant_id = ? AND event_type = ?", testTenantID, EventAdjustmentSubmitted).
		Count(&queued).Error; err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if queued != 1 {
		t.Fatalf("outbox events = %d", queued)
	}
}

func TestSubmitAdjustmentIsIdempotent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	punchAt := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	input := SubmitAdjustmentInput{
		EmploymentID: testEmploymentID, PunchType: PunchTypeOut, PunchAt: punchAt.Format(time.RFC3339),
	}
	first, err := environment.service.SubmitAdjustment(environment.ctx, input, RequestMeta{IdempotencyKey: "adj-key-2"})
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	replayed, err := environment.service.SubmitAdjustment(environment.ctx, input, RequestMeta{IdempotencyKey: "adj-key-2"})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed.AdjustmentID != first.AdjustmentID {
		t.Fatalf("replay created a new request: %s vs %s", replayed.AdjustmentID, first.AdjustmentID)
	}
}

func TestSubmitAdjustmentValidatesInput(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	past := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	future := time.Now().UTC().Add(48 * time.Hour)
	cases := []struct {
		name  string
		input SubmitAdjustmentInput
		meta  RequestMeta
	}{
		{
			name:  "missing idempotency key",
			input: SubmitAdjustmentInput{EmploymentID: testEmploymentID, PunchType: PunchTypeIn, PunchAt: past.Format(time.RFC3339)},
		},
		{
			name:  "invalid punch type",
			input: SubmitAdjustmentInput{EmploymentID: testEmploymentID, PunchType: "sideways", PunchAt: past.Format(time.RFC3339)},
			meta:  RequestMeta{IdempotencyKey: "adj-key-3"},
		},
		{
			name:  "future punch",
			input: SubmitAdjustmentInput{EmploymentID: testEmploymentID, PunchType: PunchTypeIn, PunchAt: future.Format(time.RFC3339)},
			meta:  RequestMeta{IdempotencyKey: "adj-key-4"},
		},
		{
			name:  "malformed timestamp",
			input: SubmitAdjustmentInput{EmploymentID: testEmploymentID, PunchType: PunchTypeIn, PunchAt: "yesterday"},
			meta:  RequestMeta{IdempotencyKey: "adj-key-5"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := environment.service.SubmitAdjustment(environment.ctx, testCase.input, testCase.meta); !apperr.Is(err, "VALIDATION_FAILED") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestAdjustmentApprovalCreatesPunch(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	punchAt := time.Now().UTC().Add(-4 * time.Hour).Truncate(time.Second)
	view, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		EmploymentID: testEmploymentID, PunchType: PunchTypeIn, PunchAt: punchAt.Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "adj-key-6"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	adjustmentID := mustDecodeID(t, ids.Adjustment, view.AdjustmentID)
	envelope := workflowEnvelope(t, adjustmentID, SubjectAttendanceAdjustment, "completed")
	if err := environment.service.applyWorkflowEvent(environment.ctx, envelope, "completed"); err != nil {
		t.Fatalf("apply completed: %v", err)
	}
	approved, err := environment.service.GetAdjustment(environment.ctx, adjustmentID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if approved.Status != AdjustmentApproved {
		t.Fatalf("status = %s", approved.Status)
	}
	// The approved correction materialises the requested punch.
	var punches int64
	if err := environment.db.Model(&Punch{}).
		Where("tenant_id = ? AND employment_id = ? AND source_code = ?", testTenantID, testEmploymentID, "adjustment").
		Count(&punches).Error; err != nil {
		t.Fatalf("count punches: %v", err)
	}
	if punches != 1 {
		t.Fatalf("materialised punches = %d", punches)
	}
	items, err := environment.service.ListPunches(environment.ctx, testEmploymentID, "", "", 10)
	if err != nil {
		t.Fatalf("list punches: %v", err)
	}
	if len(items) != 1 || items[0].PunchType != PunchTypeIn {
		t.Fatalf("punches = %+v", items)
	}
}

func TestAdjustmentRejectionDoesNotCreatePunch(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	punchAt := time.Now().UTC().Add(-5 * time.Hour).Truncate(time.Second)
	view, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		EmploymentID: testEmploymentID, PunchType: PunchTypeOut, PunchAt: punchAt.Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "adj-key-7"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	adjustmentID := mustDecodeID(t, ids.Adjustment, view.AdjustmentID)
	envelope := workflowEnvelope(t, adjustmentID, SubjectAttendanceAdjustment, "rejected")
	if err := environment.service.applyWorkflowEvent(environment.ctx, envelope, "rejected"); err != nil {
		t.Fatalf("apply rejected: %v", err)
	}
	rejected, err := environment.service.GetAdjustment(environment.ctx, adjustmentID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if rejected.Status != AdjustmentRejected {
		t.Fatalf("status = %s", rejected.Status)
	}
	var punches int64
	if err := environment.db.Model(&Punch{}).Where("tenant_id = ?", testTenantID).Count(&punches).Error; err != nil {
		t.Fatalf("count punches: %v", err)
	}
	if punches != 0 {
		t.Fatalf("rejected correction created %d punches", punches)
	}
}

func TestListAdjustmentsFiltersByStatus(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	punchAt := time.Now().UTC().Add(-6 * time.Hour).Truncate(time.Second)
	if _, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		EmploymentID: testEmploymentID, PunchType: PunchTypeIn, PunchAt: punchAt.Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "adj-key-8"}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	pending, err := environment.service.ListAdjustments(environment.ctx, AdjustmentPending)
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	if len(pending) != 1 {
		t.Fatalf("pending = %d", len(pending))
	}
	approved, err := environment.service.ListAdjustments(environment.ctx, AdjustmentApproved)
	if err != nil {
		t.Fatalf("list approved: %v", err)
	}
	if len(approved) != 0 {
		t.Fatalf("approved = %d", len(approved))
	}
}

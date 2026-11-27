package attendance

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/types"
)

func TestSubmitOvertimeCreatesApplicationAndEvent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	startsAt := time.Date(2027, 3, 1, 19, 0, 0, 0, time.UTC)
	view, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		EmploymentID:     testEmploymentID,
		StartsAt:         startsAt.Format(time.RFC3339),
		EndsAt:           startsAt.Add(3 * time.Hour).Format(time.RFC3339),
		CompensationType: OvertimePay,
		Reason:           "版本发布支持",
	}, RequestMeta{IdempotencyKey: "ot-key-1"})
	if err != nil {
		t.Fatalf("submit overtime: %v", err)
	}
	if view.Status != OvertimeSubmitted {
		t.Fatalf("status = %s", view.Status)
	}
	if view.RequestedMinutes != 180 {
		t.Fatalf("requested minutes = %d", view.RequestedMinutes)
	}
	if view.Reason != "版本发布支持" {
		t.Fatalf("reason = %q", view.Reason)
	}
	if !strings.HasPrefix(view.ApplicationNo, "OT-") {
		t.Fatalf("application no = %s", view.ApplicationNo)
	}
	var queued int64
	if err := environment.db.Model(&outbox.Event{}).
		Where("tenant_id = ? AND event_type = ?", testTenantID, EventOvertimeSubmitted).
		Count(&queued).Error; err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if queued != 1 {
		t.Fatalf("outbox events = %d", queued)
	}
}

func TestSubmitOvertimeIsIdempotent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 3, 2, 20, 0, 0, 0, time.UTC)
	input := SubmitOvertimeInput{
		EmploymentID: testEmploymentID,
		StartsAt:     start.Format(time.RFC3339),
		EndsAt:       start.Add(2 * time.Hour).Format(time.RFC3339),
	}
	first, err := environment.service.SubmitOvertime(environment.ctx, input, RequestMeta{IdempotencyKey: "ot-key-2"})
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	replayed, err := environment.service.SubmitOvertime(environment.ctx, input, RequestMeta{IdempotencyKey: "ot-key-2"})
	if err != nil {
		t.Fatalf("replay submit: %v", err)
	}
	if replayed.ApplicationID != first.ApplicationID {
		t.Fatalf("replay created a new application: %s vs %s", replayed.ApplicationID, first.ApplicationID)
	}
}

func TestSubmitOvertimeValidatesInput(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 3, 3, 18, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		input   SubmitOvertimeInput
		meta    RequestMeta
		wantErr string
	}{
		{
			name: "missing idempotency key",
			input: SubmitOvertimeInput{EmploymentID: testEmploymentID,
				StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(time.Hour).Format(time.RFC3339)},
			wantErr: "VALIDATION_FAILED",
		},
		{
			name: "invalid compensation type",
			input: SubmitOvertimeInput{EmploymentID: testEmploymentID,
				StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(time.Hour).Format(time.RFC3339),
				CompensationType: "voucher"},
			meta:    RequestMeta{IdempotencyKey: "ot-key-3"},
			wantErr: "VALIDATION_FAILED",
		},
		{
			name: "end before start",
			input: SubmitOvertimeInput{EmploymentID: testEmploymentID,
				StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(-time.Hour).Format(time.RFC3339)},
			meta:    RequestMeta{IdempotencyKey: "ot-key-4"},
			wantErr: "VALIDATION_FAILED",
		},
		{
			name: "malformed timestamp",
			input: SubmitOvertimeInput{EmploymentID: testEmploymentID,
				StartsAt: "not-a-time", EndsAt: start.Format(time.RFC3339)},
			meta:    RequestMeta{IdempotencyKey: "ot-key-5"},
			wantErr: "VALIDATION_FAILED",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := environment.service.SubmitOvertime(environment.ctx, testCase.input, testCase.meta); !apperr.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestOvertimeWorkflowApprovalUpdatesStatus(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 3, 4, 19, 0, 0, 0, time.UTC)
	view, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		EmploymentID: testEmploymentID,
		StartsAt:     start.Format(time.RFC3339),
		EndsAt:       start.Add(4 * time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "ot-key-6"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	envelope := workflowEnvelope(t, mustDecodeOvertime(t, view.ApplicationID), "overtime_application", "completed")
	if err := environment.service.applyWorkflowEvent(environment.ctx, envelope, "completed"); err != nil {
		t.Fatalf("apply completed: %v", err)
	}
	approved, err := environment.service.GetOvertime(environment.ctx, mustDecodeOvertime(t, view.ApplicationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if approved.Status != OvertimeApproved {
		t.Fatalf("approved status = %s", approved.Status)
	}
	if approved.ApprovedMinutes == nil || *approved.ApprovedMinutes != 240 {
		t.Fatalf("approved minutes = %v", approved.ApprovedMinutes)
	}
}

func TestListOvertimeFiltersByStatus(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 3, 5, 18, 0, 0, 0, time.UTC)
	if _, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		EmploymentID: testEmploymentID,
		StartsAt:     start.Format(time.RFC3339),
		EndsAt:       start.Add(time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "ot-key-7"}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	items, err := environment.service.ListOvertime(environment.ctx, OvertimeSubmitted)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("submitted items = %d", len(items))
	}
	other, err := environment.service.ListOvertime(environment.ctx, OvertimeApproved)
	if err != nil {
		t.Fatalf("list approved: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("approved items = %d", len(other))
	}
}

// workflowEnvelope builds the event the workflow service publishes for a subject.
func workflowEnvelope(t *testing.T, subjectID uint64, subjectType, eventKind string) messaging.Envelope {
	t.Helper()
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatalf("uuid: %v", err)
	}
	payload := map[string]any{"subjectType": subjectType, "subjectId": ids.Encode(ids.Reference, subjectID)}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return messaging.Envelope{
		TenantID: testTenantID, EventID: eventID,
		Type:   "com.aihr.workflow.instance." + eventKind + ".v1",
		Source: "hrms.workflow",
		Data:   data,
	}
}

func mustDecodeOvertime(t *testing.T, encoded string) uint64 {
	t.Helper()
	decoded, err := ids.Decode(ids.Overtime, encoded)
	if err != nil {
		t.Fatalf("decode overtime id: %v", err)
	}
	return decoded
}

// TestOvertimeTimeOffCreditsCompTimeBalance 验证调休型加班审批通过后
// 真的产出可用余额:否则员工选了调休却拿不到任何假期。
func TestOvertimeTimeOffCreditsCompTimeBalance(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 5, 6, 19, 0, 0, 0, time.UTC)
	view, err := environment.service.SubmitOvertime(environment.ctx, SubmitOvertimeInput{
		EmploymentID:     testEmploymentID,
		StartsAt:         start.Format(time.RFC3339),
		EndsAt:           start.Add(3 * time.Hour).Format(time.RFC3339),
		CompensationType: OvertimeTimeOff,
	}, RequestMeta{IdempotencyKey: "ot-comptime-1"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	envelope := workflowEnvelope(t, mustDecodeOvertime(t, view.ApplicationID), "overtime_application", "completed")
	if err := environment.service.applyWorkflowEvent(environment.ctx, envelope, "completed"); err != nil {
		t.Fatalf("apply completed: %v", err)
	}
	leaveType, err := environment.store.LeaveTypeByCode(environment.ctx, testTenantID, "comp_time")
	if err != nil {
		t.Fatalf("comp_time leave type: %v", err)
	}
	accounts, err := environment.store.LeaveAccountsByEmployment(environment.ctx, testTenantID, testEmploymentID)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	granted := int64(0)
	for _, account := range accounts {
		if account.LeaveTypeID == leaveType.ID {
			granted = account.GrantedMinutes
		}
	}
	if granted != 180 {
		t.Fatalf("comp_time granted = %d, want 180", granted)
	}
}

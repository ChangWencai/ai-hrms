package attendance

import (
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
)

func TestSubmitBusinessTripCreatesApplicationAndEvent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	startsAt := time.Date(2027, 4, 1, 9, 0, 0, 0, time.UTC)
	view, err := environment.service.SubmitBusinessTrip(environment.ctx, SubmitBusinessTripInput{
		EmploymentID: testEmploymentID,
		Destination:  "上海",
		StartsAt:     startsAt.Format(time.RFC3339),
		EndsAt:       startsAt.Add(48 * time.Hour).Format(time.RFC3339),
		Purpose:      "客户现场支持",
	}, RequestMeta{IdempotencyKey: "bt-key-1"})
	if err != nil {
		t.Fatalf("submit trip: %v", err)
	}
	if view.Status != TripSubmitted {
		t.Fatalf("status = %s", view.Status)
	}
	// Destination and purpose are encrypted at rest but decrypted for readers.
	if view.Destination != "上海" || view.Purpose != "客户现场支持" {
		t.Fatalf("destination=%q purpose=%q", view.Destination, view.Purpose)
	}
	if !strings.HasPrefix(view.ApplicationNo, "BT-") {
		t.Fatalf("application no = %s", view.ApplicationNo)
	}
	var queued int64
	if err := environment.db.Model(&outbox.Event{}).
		Where("tenant_id = ? AND event_type = ?", testTenantID, EventBusinessTripSubmitted).
		Count(&queued).Error; err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if queued != 1 {
		t.Fatalf("outbox events = %d", queued)
	}
}

func TestSubmitBusinessTripIsIdempotent(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 4, 2, 8, 0, 0, 0, time.UTC)
	input := SubmitBusinessTripInput{
		EmploymentID: testEmploymentID, Destination: "北京",
		StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(24 * time.Hour).Format(time.RFC3339),
	}
	first, err := environment.service.SubmitBusinessTrip(environment.ctx, input, RequestMeta{IdempotencyKey: "bt-key-2"})
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	replayed, err := environment.service.SubmitBusinessTrip(environment.ctx, input, RequestMeta{IdempotencyKey: "bt-key-2"})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed.ApplicationID != first.ApplicationID {
		t.Fatalf("replay created a new application: %s vs %s", replayed.ApplicationID, first.ApplicationID)
	}
}

func TestSubmitBusinessTripValidatesInput(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 4, 3, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		input SubmitBusinessTripInput
		meta  RequestMeta
	}{
		{
			name: "missing idempotency key",
			input: SubmitBusinessTripInput{EmploymentID: testEmploymentID, Destination: "广州",
				StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(time.Hour).Format(time.RFC3339)},
		},
		{
			name: "missing destination",
			input: SubmitBusinessTripInput{EmploymentID: testEmploymentID,
				StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(time.Hour).Format(time.RFC3339)},
			meta: RequestMeta{IdempotencyKey: "bt-key-3"},
		},
		{
			name: "end before start",
			input: SubmitBusinessTripInput{EmploymentID: testEmploymentID, Destination: "深圳",
				StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(-time.Hour).Format(time.RFC3339)},
			meta: RequestMeta{IdempotencyKey: "bt-key-4"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := environment.service.SubmitBusinessTrip(environment.ctx, testCase.input, testCase.meta); !apperr.Is(err, "VALIDATION_FAILED") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestBusinessTripWorkflowApprovalUpdatesStatus(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 4, 4, 9, 0, 0, 0, time.UTC)
	view, err := environment.service.SubmitBusinessTrip(environment.ctx, SubmitBusinessTripInput{
		EmploymentID: testEmploymentID, Destination: "杭州",
		StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(12 * time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "bt-key-5"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	envelope := workflowEnvelope(t, mustDecodeID(t, ids.BusinessTrip, view.ApplicationID), SubjectBusinessTripApplication, "completed")
	if err := environment.service.applyWorkflowEvent(environment.ctx, envelope, "completed"); err != nil {
		t.Fatalf("apply completed: %v", err)
	}
	approved, err := environment.service.GetBusinessTrip(environment.ctx, mustDecodeID(t, ids.BusinessTrip, view.ApplicationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if approved.Status != TripApproved {
		t.Fatalf("approved status = %s", approved.Status)
	}
	if len(approved.AllowedActions) != 0 {
		t.Fatalf("approved actions = %v", approved.AllowedActions)
	}
}

func TestListBusinessTripsFiltersByStatus(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Date(2027, 4, 5, 9, 0, 0, 0, time.UTC)
	if _, err := environment.service.SubmitBusinessTrip(environment.ctx, SubmitBusinessTripInput{
		EmploymentID: testEmploymentID, Destination: "成都",
		StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(6 * time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "bt-key-6"}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	items, err := environment.service.ListBusinessTrips(environment.ctx, TripSubmitted)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("submitted items = %d", len(items))
	}
	other, err := environment.service.ListBusinessTrips(environment.ctx, TripApproved)
	if err != nil {
		t.Fatalf("list approved: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("approved items = %d", len(other))
	}
}

func mustDecodeID(t *testing.T, prefix, encoded string) uint64 {
	t.Helper()
	decoded, err := ids.Decode(prefix, encoded)
	if err != nil {
		t.Fatalf("decode %s: %v", encoded, err)
	}
	return decoded
}

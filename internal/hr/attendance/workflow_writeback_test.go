package attendance

import (
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/messaging"
)

func (e *testEnvironment) deliverWorkflowEvent(envelope messaging.Envelope) error {
	return e.service.HandleWorkflowEvent(e.ctx, e.boxes, messaging.Message{Envelope: envelope})
}

// TestWorkflowOutcomesUpdateAllAttendanceRequests verifies that approval
// outcomes are written back for every request type the engine can approve,
// not only leave applications.
func TestWorkflowOutcomesUpdateAllAttendanceRequests(t *testing.T) {
	environment := newTestEnvironment(t)
	environment.provision(t)
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)

	tripStart := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	trip, err := environment.service.SubmitBusinessTrip(environment.ctx, SubmitBusinessTripInput{
		Destination: "北京",
		StartsAt:    tripStart.Format(time.RFC3339),
		EndsAt:      tripStart.Add(8 * time.Hour).Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "wb-trip-1"})
	if err != nil {
		t.Fatalf("submit trip: %v", err)
	}
	adjustment, err := environment.service.SubmitAdjustment(environment.ctx, SubmitAdjustmentInput{
		PunchType: PunchTypeIn, PunchAt: start.Format(time.RFC3339),
	}, RequestMeta{IdempotencyKey: "wb-adj-1"})
	if err != nil {
		t.Fatalf("submit adjustment: %v", err)
	}

	// Trip approved through the workflow.
	tripID := mustDecodeID(t, ids.BusinessTrip, trip.ApplicationID)
	if err := environment.deliverWorkflowEvent(workflowEnvelope(t, tripID, SubjectBusinessTripApplication, "completed")); err != nil {
		t.Fatalf("trip completed: %v", err)
	}
	tripAfter, err := environment.service.GetBusinessTrip(environment.ctx, tripID)
	if err != nil {
		t.Fatalf("get trip: %v", err)
	}
	if tripAfter.Status != TripApproved {
		t.Fatalf("trip status = %s", tripAfter.Status)
	}

	// Adjustment rejected through the workflow must not materialise a punch.
	adjustmentID := mustDecodeID(t, ids.Adjustment, adjustment.AdjustmentID)
	if err := environment.deliverWorkflowEvent(workflowEnvelope(t, adjustmentID, SubjectAttendanceAdjustment, "rejected")); err != nil {
		t.Fatalf("adjustment rejected: %v", err)
	}
	adjustmentAfter, err := environment.service.GetAdjustment(environment.ctx, adjustmentID)
	if err != nil {
		t.Fatalf("get adjustment: %v", err)
	}
	if adjustmentAfter.Status != AdjustmentRejected {
		t.Fatalf("adjustment status = %s", adjustmentAfter.Status)
	}
	var punches int64
	if err := environment.db.Model(&Punch{}).Where("tenant_id = ?", testTenantID).Count(&punches).Error; err != nil {
		t.Fatalf("count punches: %v", err)
	}
	if punches != 0 {
		t.Fatalf("rejected adjustment created %d punches", punches)
	}
}

package workflow

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/types"
)

// TestSubmittedEventTypesCoverAttendance documents the trigger contract: every
// attendance submission event must map to a workflow subject, otherwise the
// submission never starts an approval and the request stays unapproved forever.
func TestSubmittedEventTypesCoverAttendance(t *testing.T) {
	cases := map[string]string{
		"com.aihr.attendance.leave_application.submitted.v1":         SubjectLeaveApplication,
		"com.aihr.attendance.overtime_application.submitted.v1":      SubjectOvertimeApplication,
		"com.aihr.attendance.business_trip_application.submitted.v1": SubjectBusinessTripApplication,
		"com.aihr.attendance.attendance_adjustment.submitted.v1":     SubjectAttendanceAdjustment,
		"com.aihr.employee.onboarding_case.submitted.v1":             SubjectOnboardingCase,
		"com.aihr.employee.probation_review.submitted.v1":            SubjectProbationReview,
		"com.aihr.employee.offboarding_case.submitted.v1":            SubjectOffboardingCase,
	}
	for eventType, subjectType := range cases {
		got, ok := submittedEventTypes[eventType]
		if !ok {
			t.Fatalf("submission event %q is not consumed", eventType)
		}
		if got != subjectType {
			t.Fatalf("event %q maps to %q, want %q", eventType, got, subjectType)
		}
	}
	// Every attendance approval subject must have a trigger event.
	attendanceSubjects := []string{
		SubjectLeaveApplication,
		SubjectOvertimeApplication,
		SubjectBusinessTripApplication,
		SubjectAttendanceAdjustment,
	}
	for _, subject := range attendanceSubjects {
		found := false
		for _, mapped := range submittedEventTypes {
			if mapped == subject {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("attendance subject %q has no trigger event", subject)
		}
	}
}

func TestHandleEventRollsBackWorkflowWhenInboxCompletionFails(t *testing.T) {
	env := newWorkflowEnv(t)
	db := env.store.db
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	if err := db.AutoMigrate(inbox.Models()...); err != nil {
		t.Fatal(err)
	}
	boxes, err := inbox.NewStore(db, env.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(submittedPayload{
		SubjectID: ids.Encode(ids.Reference, 1009), RequesterMembershipID: ids.Encode(ids.Membership, 5),
	})
	if err != nil {
		t.Fatal(err)
	}
	message := messaging.Message{Envelope: messaging.Envelope{
		TenantID: 7, EventID: eventID, Source: "hrms.attendance",
		Type: "com.aihr.attendance.leave_application.submitted.v1", Data: payload,
	}}
	if err := db.Exec(`CREATE TRIGGER reject_inbox_completion BEFORE UPDATE OF status ON event_inbox
		BEGIN SELECT RAISE(ABORT, 'inbox completion failed'); END`).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := env.service.HandleEvent(ctx, boxes, message); err == nil {
		t.Fatal("inbox completion failure was not returned")
	}
	checkCounts := func(instances, tasks, actions, events, inboxRows int64) {
		t.Helper()
		for table, want := range map[string]int64{
			"workflow_instances": instances, "workflow_tasks": tasks, "workflow_actions": actions,
			"outbox_events": events, "event_inbox": inboxRows,
		} {
			var count int64
			if err := db.Table(table).Count(&count).Error; err != nil || count != want {
				t.Fatalf("%s count = %d, want %d, error = %v", table, count, want, err)
			}
		}
	}
	checkCounts(0, 0, 0, 0, 0)
	if err := db.Exec("DROP TRIGGER reject_inbox_completion").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := env.service.HandleEvent(ctx, boxes, message); err != nil {
			t.Fatal(err)
		}
	}
	checkCounts(1, 1, 1, 2, 1)
	var row inbox.Record
	if err := db.First(&row).Error; err != nil || row.Status != "processed" || row.ProcessedAt == nil {
		t.Fatalf("inbox record = %+v, error = %v", row, err)
	}
}

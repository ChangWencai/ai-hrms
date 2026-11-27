package workflow

import "testing"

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

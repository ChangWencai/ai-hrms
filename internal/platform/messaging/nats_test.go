package messaging

import "testing"

func TestSanitizeConsumerName(t *testing.T) {
	cases := map[string]string{
		"workflow.submission":       "workflow_submission",
		"attendance.leave_workflow": "attendance_leave_workflow",
		"notification.workflow":     "notification_workflow",
		"employee.lifecycle":        "employee_lifecycle",
		"already-safe_name-1":       "already-safe_name-1",
		"":                          "consumer",
	}
	for input, expected := range cases {
		if got := sanitizeConsumerName(input); got != expected {
			t.Fatalf("sanitizeConsumerName(%q) = %q, want %q", input, got, expected)
		}
	}
	long := ""
	for len(long) < 200 {
		long += "x"
	}
	if len(sanitizeConsumerName(long)) != 128 {
		t.Fatal("names longer than 128 characters must be truncated")
	}
}

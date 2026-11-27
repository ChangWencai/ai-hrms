package workflow

import "testing"

// TestSubjectTypeLabelCoversAttendanceRequests guards the approval UI: every
// subject type that the engine can start must have a Chinese label, otherwise
// approvers see a raw identifier such as "overtime_application".
func TestSubjectTypeLabelCoversAttendanceRequests(t *testing.T) {
	cases := map[string]string{
		SubjectLeaveApplication:        "请假申请",
		SubjectOnboardingCase:          "入职办理",
		SubjectProbationReview:         "转正评价",
		SubjectOffboardingCase:         "离职办理",
		SubjectJobRequisition:          "招聘需求",
		SubjectOvertimeApplication:     "加班申请",
		SubjectBusinessTripApplication: "出差申请",
		SubjectAttendanceAdjustment:    "补卡申请",
	}
	for subjectType, want := range cases {
		if got := subjectTypeLabel(subjectType); got != want {
			t.Fatalf("subjectTypeLabel(%q) = %q, want %q", subjectType, got, want)
		}
	}
	// Every built-in template must also have a label and a human-readable name.
	for subjectType := range builtinTemplates() {
		if subjectTypeLabel(subjectType) == subjectType {
			t.Fatalf("built-in template %q has no display label", subjectType)
		}
		if templateName(subjectType) == subjectType {
			t.Fatalf("built-in template %q has no human-readable name", subjectType)
		}
	}
}

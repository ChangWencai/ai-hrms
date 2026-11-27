package employee

import (
	"context"
	"testing"
)

// recordingDirectory resolves attendance subjects to a real employment and
// reports which subjects were offered.
type recordingDirectory struct {
	employmentID uint64
	offered      []string
}

func (r *recordingDirectory) EmploymentForWorkflowSubject(_ context.Context, _ uint64, subjectType string, _ uint64) (uint64, bool, error) {
	r.offered = append(r.offered, subjectType)
	switch subjectType {
	case "leave_application", "overtime_application", "business_trip_application", "attendance_adjustment":
		return r.employmentID, true, nil
	default:
		return 0, false, nil
	}
}

// TestAttendanceSubjectsAreNotUnknown documents the contract the workflow engine
// relies on: every attendance approval subject is claimed by the attendance
// directory, so assignee resolution is attempted instead of short-circuiting to
// "no qualified approver".
func TestAttendanceSubjectsAreNotUnknown(t *testing.T) {
	service, ctx := newTestService(t)
	directory := &recordingDirectory{employmentID: 8801}
	service.SetAttendanceSubjects(directory)

	subjects := []string{
		"leave_application",
		"overtime_application",
		"business_trip_application",
		"attendance_adjustment",
	}
	for _, subject := range subjects {
		directory.offered = nil
		if _, err := service.ResolveAssignees(ctx, testTenantID, subject, 1, nil, testMembershipID); err != nil {
			t.Fatalf("resolve %s: %v", subject, err)
		}
		if len(directory.offered) != 1 || directory.offered[0] != subject {
			t.Fatalf("%s not offered to attendance directory: %v", subject, directory.offered)
		}
	}
}

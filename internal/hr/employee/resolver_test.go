package employee

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/workflow"
)

// stubAttendanceSubjects maps a fake attendance subject to an employment and
// records the subjects it was asked about.
type stubAttendanceSubjects struct {
	employmentID uint64
	handled      bool
	calls        []string
}

func (s *stubAttendanceSubjects) EmploymentForWorkflowSubject(_ context.Context, _ uint64, subjectType string, _ uint64) (uint64, bool, error) {
	s.calls = append(s.calls, subjectType)
	return s.employmentID, s.handled, nil
}

// TestResolverDelegatesAttendanceSubjects ensures the workflow assignee resolver
// consults the attendance domain for attendance approvals. Without this the
// engine started every attendance approval blocked with no approver.
func TestResolverDelegatesAttendanceSubjects(t *testing.T) {
	service, ctx := newTestService(t)
	directory := &stubAttendanceSubjects{employmentID: 8801, handled: true}
	service.SetAttendanceSubjects(directory)

	nodes := []workflow.NodeDefinition{
		{Code: "hr_approver", AssigneeType: workflow.AssigneePermission, PermissionCode: "attendance.overtime.approve"},
	}
	// No assignment exists for the stub employment, so no approver can be found;
	// the assertion here is that the attendance subject was routed to the resolver
	// instead of being treated as unknown.
	if _, err := service.ResolveAssignees(ctx, testTenantID, "overtime_application", 42, nodes, testMembershipID); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(directory.calls) != 1 || directory.calls[0] != "overtime_application" {
		t.Fatalf("attendance directory calls = %v", directory.calls)
	}

	// Unknown subjects are not claimed by the attendance directory, so the
	// resolver reports no assignees at all.
	unknown := &stubAttendanceSubjects{handled: false}
	service.SetAttendanceSubjects(unknown)
	assignees, err := service.ResolveAssignees(ctx, testTenantID, "unknown_subject", 7, nodes, testMembershipID)
	if err != nil {
		t.Fatalf("resolve unknown: %v", err)
	}
	if assignees != nil {
		t.Fatalf("unknown subject assignees = %+v, want nil", assignees)
	}
	if len(unknown.calls) != 1 {
		t.Fatalf("unknown subject must be offered to the directory once, got %v", unknown.calls)
	}
}

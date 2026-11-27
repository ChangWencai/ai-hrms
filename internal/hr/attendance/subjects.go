package attendance

import (
	"context"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// EmploymentForWorkflowSubject resolves the employment that an attendance
// approval subject belongs to. The workflow assignee resolver uses it to find
// the requester's direct manager and permission holders; attendance subjects
// were previously unresolvable, which left every attendance approval blocked
// with no assignee.
func (s *Service) EmploymentForWorkflowSubject(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (uint64, bool, error) {
	switch subjectType {
	case SubjectLeaveApplication:
		record, err := s.store.LeaveApplicationByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, true, apperr.From(err)
		}
		return record.EmploymentID, true, nil
	case SubjectOvertimeApplication:
		record, err := s.store.OvertimeByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, true, apperr.From(err)
		}
		return record.EmploymentID, true, nil
	case SubjectBusinessTripApplication:
		record, err := s.store.BusinessTripByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, true, apperr.From(err)
		}
		return record.EmploymentID, true, nil
	case SubjectAttendanceAdjustment:
		record, err := s.store.AdjustmentByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, true, apperr.From(err)
		}
		return record.EmploymentID, true, nil
	default:
		return 0, false, nil
	}
}

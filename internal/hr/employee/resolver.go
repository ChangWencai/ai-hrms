package employee

import (
	"context"
	"sort"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

// ResolveAssignees implements workflow.AssigneeResolver for employee lifecycle
// subjects. Assignees are fixed at instance start so later org changes never
// rewrite an already-started approval chain.
func (s *Service) ResolveAssignees(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64, nodes []workflow.NodeDefinition, requesterMembershipID uint64) (map[string]uint64, error) {
	if _, err := s.actor(ctx); err != nil {
		// The consumer runs without a tenant context; resolution only needs the
		// explicit tenant id below.
		_ = err
	}
	employmentID, err := s.employmentForSubject(ctx, tenantID, subjectType, subjectID)
	if err != nil {
		return nil, err
	}
	if employmentID == 0 {
		return nil, nil
	}
	assignment, err := s.currentPrimaryAssignment(ctx, tenantID, employmentID, s.now().UTC())
	if err != nil {
		return map[string]uint64{}, nil
	}
	result := map[string]uint64{}
	for _, node := range nodes {
		switch node.AssigneeType {
		case workflow.AssigneeDirectManager:
			result[node.Code] = s.resolveManager(ctx, tenantID, assignment, requesterMembershipID)
		case workflow.AssigneePermission:
			result[node.Code] = s.resolvePermissionHolder(ctx, tenantID, node.PermissionCode, requesterMembershipID)
		case workflow.AssigneeMembership:
			result[node.Code] = 0
		default:
			result[node.Code] = 0
		}
	}
	return result, nil
}

func (s *Service) employmentForSubject(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (uint64, error) {
	switch subjectType {
	case SubjectOnboarding:
		caseRecord, err := s.store.OnboardingCaseByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, err
		}
		return caseRecord.EmploymentID, nil
	case SubjectProbation:
		review, err := s.store.ProbationReviewByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, err
		}
		return review.EmploymentID, nil
	case SubjectOffboarding:
		caseRecord, err := s.store.OffboardingCaseByID(ctx, tenantID, subjectID)
		if err != nil {
			return 0, err
		}
		return caseRecord.EmploymentID, nil
	default:
		// Attendance approvals (leave, overtime, business trip, punch correction)
		// also need an eligible approver; the attendance domain maps its subjects
		// to the requesting employment so the same resolver logic applies.
		if s.attendanceSubjects != nil {
			employmentID, handled, err := s.attendanceSubjects.EmploymentForWorkflowSubject(ctx, tenantID, subjectType, subjectID)
			if err != nil {
				return 0, err
			}
			if handled {
				return employmentID, nil
			}
		}
		return 0, nil
	}
}

func (s *Service) resolveManager(ctx context.Context, tenantID uint64, assignment JobAssignment, requesterMembershipID uint64) uint64 {
	if assignment.ManagerAssignmentID == nil {
		return 0
	}
	managerAssignment, err := s.store.AssignmentByID(ctx, tenantID, *assignment.ManagerAssignmentID)
	if err != nil {
		return 0
	}
	managerEmployment, err := s.store.EmploymentByID(ctx, tenantID, managerAssignment.EmploymentID)
	if err != nil {
		return 0
	}
	membership, err := s.identity.MemberByEmployeeInTenant(ctx, tenantID, managerEmployment.EmployeeID)
	if err != nil {
		return 0
	}
	if membership.Status != "active" || membership.ID == requesterMembershipID {
		return 0
	}
	return membership.ID
}

func (s *Service) resolvePermissionHolder(ctx context.Context, tenantID uint64, permissionCode string, requesterMembershipID uint64) uint64 {
	if permissionCode == "" {
		return 0
	}
	members, err := s.identity.MembersWithPermissionInTenant(ctx, tenantID, permissionCode)
	if err != nil || len(members) == 0 {
		return 0
	}
	candidates := make([]uint64, 0, len(members))
	for _, member := range members {
		if member.ID == requesterMembershipID {
			continue
		}
		candidates = append(candidates, member.ID)
	}
	if len(candidates) == 0 {
		return 0
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i] < candidates[j] })
	return candidates[0]
}

// CheckAssigneesResolvable reports whether every node can resolve an assignee
// before a case is submitted.
func (s *Service) CheckAssigneesResolvable(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64, requesterMembershipID uint64, template workflow.TemplateDefinition) error {
	assignees, err := s.ResolveAssignees(ctx, tenantID, subjectType, subjectID, template.Nodes, requesterMembershipID)
	if err != nil {
		return err
	}
	for _, node := range template.Nodes {
		if assignees[node.Code] == 0 {
			return apperr.InvalidState.WithDetail("审批人未配置齐全")
		}
	}
	return nil
}

var _ = gorm.ErrRecordNotFound

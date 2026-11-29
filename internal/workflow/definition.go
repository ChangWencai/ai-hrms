package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// Subject types bound to built-in P0 templates.
const (
	SubjectLeaveApplication        = "leave_application"
	SubjectOnboardingCase          = "onboarding_case"
	SubjectProbationReview         = "probation_review"
	SubjectOffboardingCase         = "offboarding_case"
	SubjectJobRequisition          = "job_requisition"
	SubjectOffer                   = "offer"
	SubjectOvertimeApplication     = "overtime_application"
	SubjectBusinessTripApplication = "business_trip_application"
	SubjectAttendanceAdjustment    = "attendance_adjustment"
)

// Assignee resolution types.
const (
	AssigneeDirectManager = "direct_manager"
	AssigneePermission    = "permission"
	AssigneeMembership    = "membership"
)

// NodeDefinition is one sequential approval node.
type NodeDefinition struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	AssigneeType   string `json:"assigneeType"`
	PermissionCode string `json:"permissionCode,omitempty"`
	// MembershipID 用于指派到具体成员(AssigneeMembership);
	// PermissionCode 用于按权限指派(AssigneePermission)。
	MembershipID string `json:"membershipId,omitempty"`
	DueInHours   int    `json:"dueInHours,omitempty"`
}

// TemplateDefinition is the published definition document.
type TemplateDefinition struct {
	Type  string           `json:"type"`
	Nodes []NodeDefinition `json:"nodes"`
}

// Validate checks the template invariants.
func (d TemplateDefinition) Validate() error {
	if len(d.Nodes) == 0 {
		return errors.New("workflow template needs at least one node")
	}
	seen := map[string]struct{}{}
	for _, node := range d.Nodes {
		if node.Code == "" || node.Name == "" {
			return errors.New("workflow node code and name are required")
		}
		if _, duplicate := seen[node.Code]; duplicate {
			return errors.New("workflow node codes must be unique")
		}
		seen[node.Code] = struct{}{}
		switch node.AssigneeType {
		case AssigneeDirectManager:
		case AssigneePermission:
			if node.PermissionCode == "" {
				return errors.New("permission node needs a permission code")
			}
		case AssigneeMembership:
			if node.MembershipID == "" {
				return errors.New("membership node needs a membership identifier")
			}
		default:
			return fmt.Errorf("unsupported assignee type %q", node.AssigneeType)
		}
	}
	return nil
}

// builtinTemplates are the P0 sequential approval templates created for every
// tenant. Node order is the approval order.
func builtinTemplates() map[string]TemplateDefinition {
	return map[string]TemplateDefinition{
		SubjectOffer: {
			Type:  "sequential",
			Nodes: []NodeDefinition{{Code: "hr_approver", Name: "Offer 审批", AssigneeType: AssigneePermission, PermissionCode: offerApprovalPermission, DueInHours: 48}},
		},
		SubjectLeaveApplication: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "direct_manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 48},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "attendance.leave.approve", DueInHours: 48},
			},
		},
		SubjectOvertimeApplication: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "direct_manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 48},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "attendance.overtime.approve", DueInHours: 48},
			},
		},
		SubjectBusinessTripApplication: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "direct_manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 48},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "attendance.trip.approve", DueInHours: 48},
			},
		},
		SubjectAttendanceAdjustment: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "direct_manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 48},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "attendance.adjustment.approve", DueInHours: 48},
			},
		},
		SubjectOnboardingCase: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "hiring_manager", Name: "用人部门负责人审批", AssigneeType: AssigneeDirectManager, DueInHours: 72},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "employee.lifecycle.approve", DueInHours: 72},
			},
		},
		SubjectProbationReview: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "direct_manager", Name: "直属上级评价", AssigneeType: AssigneeDirectManager, DueInHours: 72},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "employee.lifecycle.approve", DueInHours: 72},
			},
		},
		SubjectOffboardingCase: {
			Type: "sequential",
			Nodes: []NodeDefinition{
				{Code: "direct_manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 48},
				{Code: "hr_approver", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "employee.lifecycle.approve", DueInHours: 48},
			},
		},
	}
}

// ProvisionTenant publishes the built-in approval templates for a new tenant.
func (s *Service) ProvisionTenant(ctx context.Context, tx *gorm.DB, bootstrap iam.TenantBootstrap) error {
	for subjectType, template := range builtinTemplates() {
		if err := s.publishBuiltinTemplate(tx, bootstrap.TenantID, bootstrap.OwnerMembershipID, subjectType, template); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) publishBuiltinTemplate(tx *gorm.DB, tenantID, membershipID uint64, subjectType string, template TemplateDefinition) error {
	if err := template.Validate(); err != nil {
		return err
	}
	definitionID, err := s.store.NewID()
	if err != nil {
		return err
	}
	if err := s.store.CreateDefinition(tx, Definition{
		TenantID: tenantID, ID: definitionID, Code: subjectType, Name: templateName(subjectType),
		Status: "active", CreatedByMembershipID: membershipID,
	}); err != nil {
		return err
	}
	versionID, err := s.store.NewID()
	if err != nil {
		return err
	}
	payload, err := json.Marshal(template)
	if err != nil {
		return errors.New("could not encode workflow template")
	}
	now := time.Now().UTC()
	return s.store.CreateVersion(tx, Version{
		TenantID: tenantID, ID: versionID, WorkflowDefinitionID: definitionID, VersionNo: 1,
		DefinitionJSON: payload, PublishedAt: &now, CreatedByMembershipID: membershipID,
	})
}

func templateName(subjectType string) string {
	switch subjectType {
	case SubjectLeaveApplication:
		return "请假审批（直属上级 → 人事）"
	case SubjectOnboardingCase:
		return "入职审批（用人部门负责人 → 人事）"
	case SubjectProbationReview:
		return "转正审批（直属上级 → 人事）"
	case SubjectOffboardingCase:
		return "离职审批（直属上级 → 人事）"
	case SubjectOffer:
		return "Offer 审批"
	case SubjectJobRequisition:
		return "招聘需求审批（用人部门负责人 → 人事）"
	case SubjectOvertimeApplication:
		return "加班审批（直属上级 → 人事）"
	case SubjectBusinessTripApplication:
		return "出差审批（直属上级 → 人事）"
	case SubjectAttendanceAdjustment:
		return "补卡审批（直属上级 → 人事）"
	default:
		return subjectType
	}
}

// TemplateView describes a published template for API consumers.
type TemplateView struct {
	DefinitionID string           `json:"definitionId"`
	Code         string           `json:"code"`
	Name         string           `json:"name"`
	VersionNo    uint32           `json:"versionNo"`
	Nodes        []NodeDefinition `json:"nodes"`
	PublishedAt  *time.Time       `json:"publishedAt,omitempty"`
}

// ListTemplates returns the published templates of the tenant.
func (s *Service) ListTemplates(ctx context.Context) ([]TemplateView, error) {
	actor, err := tenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	definitions, err := s.store.ListDefinitions(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	result := make([]TemplateView, 0, len(definitions))
	for _, definition := range definitions {
		version, versionErr := s.store.LatestPublishedVersion(ctx, actor.TenantID, definition.ID)
		if versionErr != nil {
			continue
		}
		var parsed TemplateDefinition
		if json.Unmarshal(version.DefinitionJSON, &parsed) != nil {
			continue
		}
		result = append(result, TemplateView{
			DefinitionID: ids.Encode(ids.WorkflowDef, definition.ID),
			Code:         definition.Code,
			Name:         definition.Name,
			VersionNo:    version.VersionNo,
			Nodes:        parsed.Nodes,
			PublishedAt:  version.PublishedAt,
		})
	}
	return result, nil
}

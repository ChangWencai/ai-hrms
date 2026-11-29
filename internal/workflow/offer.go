package workflow

import (
	"context"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"gorm.io/gorm"
)

const offerApprovalPermission = string(permission.RecruitmentRequisitionWrite)

// OfferApproverDirectory returns active tenant members with a permission.
type OfferApproverDirectory interface {
	MembersWithPermissionInTenant(context.Context, uint64, string) ([]iam.TenantMembership, error)
}

// SetOfferApproverDirectory wires IAM for offer approval and blocked retries.
func (s *Service) SetOfferApproverDirectory(directory OfferApproverDirectory) {
	s.offerApprovers = directory
}

// StartOfferApproval commits the Workflow instance and Recruitment's link in
// the same transaction. Assignee lookup runs before acquiring the write transaction.
func (s *Service) StartOfferApproval(ctx context.Context, request StartRequest, link func(*gorm.DB, Instance) error) error {
	if request.SubjectType != SubjectOffer || request.TenantID == 0 || request.SubjectID == 0 || request.RequesterMembershipID == 0 || link == nil {
		return apperr.BadRequest
	}
	if err := s.ensureOfferTemplate(ctx, request); err != nil {
		return err
	}
	plan, err := s.prepareStart(ctx, request)
	if err != nil {
		return err
	}
	return s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		instance, _, err := s.startPrepared(ctx, tx, request, plan, nil)
		if err != nil {
			return err
		}
		if instance.StartedByMembershipID == nil || *instance.StartedByMembershipID != request.RequesterMembershipID {
			return apperr.VersionConflict
		}
		return link(tx, instance)
	})
}

// Existing tenants get the default on first use; never replace a tenant template.
func (s *Service) ensureOfferTemplate(ctx context.Context, request StartRequest) error {
	if _, err := s.store.DefinitionByCode(ctx, request.TenantID, SubjectOffer); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return err
	}
	err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return s.publishBuiltinTemplate(tx, request.TenantID, request.RequesterMembershipID, SubjectOffer, builtinTemplates()[SubjectOffer])
	})
	if apperr.Is(err, "WORKFLOW_DEFINITION_EXISTS") {
		_, err = s.store.DefinitionByCode(ctx, request.TenantID, SubjectOffer)
	}
	return err
}

func (s *Service) resolveOfferAssignees(ctx context.Context, tenantID uint64, nodes []NodeDefinition, requesterID uint64) (map[string]uint64, error) {
	if s.offerApprovers == nil {
		return nil, apperr.DependencyUnavailable
	}
	cache := map[string][]iam.TenantMembership{}
	lookup := func(code string) ([]iam.TenantMembership, error) {
		if members, ok := cache[code]; ok {
			return members, nil
		}
		members, err := s.offerApprovers.MembersWithPermissionInTenant(ctx, tenantID, code)
		cache[code] = members
		return members, err
	}
	eligible, err := lookup(offerApprovalPermission)
	if err != nil {
		return nil, err
	}
	taskActors, err := lookup(string(permission.WorkflowTaskAct))
	if err != nil {
		return nil, err
	}
	canAct := memberSet(taskActors)
	result := make(map[string]uint64, len(nodes))
	for _, node := range nodes {
		var required map[uint64]bool
		var assignedID uint64
		switch node.AssigneeType {
		case AssigneePermission:
			members, err := lookup(node.PermissionCode)
			if err != nil {
				return nil, err
			}
			required = memberSet(members)
		case AssigneeMembership:
			assignedID, err = ids.Decode(ids.Membership, node.MembershipID)
			if err != nil {
				continue
			}
		default: // Offers have no employee reporting line.
			continue
		}
		for _, member := range eligible {
			if member.ID == requesterID || !canAct[member.ID] {
				continue
			}
			if (required != nil && required[member.ID]) || assignedID == member.ID {
				result[node.Code] = member.ID
				break
			}
		}
	}
	return result, nil
}

func memberSet(members []iam.TenantMembership) map[uint64]bool {
	set := make(map[uint64]bool, len(members))
	for _, member := range members {
		if member.ID != 0 {
			set[member.ID] = true
		}
	}
	return set
}

// OfferApproval reads the authoritative decision for one tenant's offer workflow.
func (s *Service) OfferApproval(ctx context.Context, tenantID, instanceID uint64) (Instance, error) {
	instance, err := s.store.InstanceByID(ctx, tenantID, instanceID)
	if err == nil && instance.SubjectType != SubjectOffer {
		return Instance{}, apperr.NotFound
	}
	return instance, err
}

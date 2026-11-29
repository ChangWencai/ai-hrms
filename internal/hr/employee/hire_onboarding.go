package employee

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// HireOnboardingInput turns an accepted offer into an onboarding case.
type HireOnboardingInput struct {
	CandidateName string
	DepartmentID  uint64
	PositionID    uint64
	HiredOn       string
	SourceRef     string
}

// HireOnboardingResult reports the created draft records.
type HireOnboardingResult struct {
	CaseID       string
	EmployeeID   uint64
	EmploymentID uint64
}

// CreateOnboardingFromHire creates the draft employee/employment and onboarding
// case for an accepted offer. Recruitment owns the trigger; the employee domain
// owns the created records.
func (s *Service) CreateOnboardingFromHire(ctx context.Context, input HireOnboardingInput) (HireOnboardingResult, error) {
	if _, err := s.actor(ctx); err != nil {
		return HireOnboardingResult{}, err
	}
	entities, err := s.org.ListLegalEntities(ctx)
	if err != nil || len(entities) == 0 {
		return HireOnboardingResult{}, apperr.DependencyUnavailable.WithDetail("企业尚未配置法人主体，无法创建入职单据。")
	}
	legalEntityID, decodeErr := ids.Decode(ids.LegalEntity, entities[0].ID)
	if decodeErr != nil {
		return HireOnboardingResult{}, apperr.Internal
	}
	hiredOn := strings.TrimSpace(input.HiredOn)
	if hiredOn == "" {
		hiredOn = s.now().UTC().Format("2006-01-02")
	}
	if _, parseErr := time.Parse("2006-01-02", hiredOn); parseErr != nil {
		hiredOn = s.now().UTC().Format("2006-01-02")
	}
	name := strings.TrimSpace(input.CandidateName)
	if name == "" {
		name = "待入职员工"
	}
	view, err := s.CreateOnboardingCase(ctx, CreateOnboardingInput{
		NewEmployee:   &CreateEmployeeInput{DisplayName: name, SourceCode: "recruitment"},
		LegalEntityID: legalEntityID,
		DepartmentID:  input.DepartmentID,
		PositionID:    input.PositionID,
		HiredOn:       hiredOn,
		TargetStartOn: hiredOn,
	})
	if err != nil {
		return HireOnboardingResult{}, err
	}
	result := HireOnboardingResult{CaseID: view.CaseID}
	if employeeID, decodeErr := ids.Decode(ids.Employee, view.EmployeeID); decodeErr == nil {
		result.EmployeeID = employeeID
	}
	if employmentID, decodeErr := ids.Decode(ids.Employment, view.EmploymentID); decodeErr == nil {
		result.EmploymentID = employmentID
	}
	return result, nil
}

const provisionHireOperation = "employee.onboarding.provision_hire"

// ProvisionOnboardingFromHire commits a draft and its tenant/candidate source
// key together. A replay returns the original references even when the offer
// has been redelivered by another worker or the organization has changed.
func (s *Service) ProvisionOnboardingFromHire(ctx context.Context, tenantID, membershipID uint64, input HireOnboardingInput) (HireOnboardingResult, error) {
	if s.hireIdempotency == nil || s.hireMemberships == nil {
		return HireOnboardingResult{}, apperr.DependencyUnavailable
	}
	candidateID, err := ids.Decode(ids.Candidate, input.SourceRef)
	if err != nil {
		return HireOnboardingResult{}, err
	}
	if tenantID == 0 || membershipID == 0 {
		return HireOnboardingResult{}, apperr.PermissionDenied
	}
	ok, err := s.hireMemberships.MembershipExists(ctx, tenantID, membershipID)
	if err != nil {
		return HireOnboardingResult{}, err
	}
	if !ok {
		return HireOnboardingResult{}, apperr.PermissionDenied
	}
	source := ids.Encode(ids.Candidate, candidateID)
	draftInput, targetStartOn, prepareErr := s.prepareHireDraft(ctx, tenantID, input)
	var draft onboardingDraft
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, err := s.hireIdempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID: tenantID, ActorMembershipID: membershipID, OperationCode: provisionHireOperation,
			Key: source, RequestHash: idempotency.HashRequest([]byte(source)),
		})
		if err != nil {
			return err
		}
		if reservation.Replay {
			draft, err = loadHireDraft(tx, tenantID, reservation.RefID)
			return err
		}
		if prepareErr != nil {
			return prepareErr
		}
		draft, err = s.createOnboardingDraft(ctx, tx, tenantID, membershipID, draftInput, targetStartOn, true)
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.RecordService(ctx, tx, tenantID, membershipID, audit.Event{
				ActionCode: provisionHireOperation, ResourceType: "onboarding_case", ResourceID: draft.caseID,
			}); err != nil {
				return err
			}
		}
		return s.hireIdempotency.CompleteDurable(ctx, tx, tenantID, reservation.RecordID, 201, "onboarding_case", draft.caseID)
	})
	if err != nil {
		return HireOnboardingResult{}, apperr.From(err)
	}
	return HireOnboardingResult{CaseID: ids.Encode(ids.OnboardingCase, draft.caseID), EmployeeID: draft.employeeID, EmploymentID: draft.employmentID}, nil
}

func (s *Service) prepareHireDraft(ctx context.Context, tenantID uint64, input HireOnboardingInput) (CreateOnboardingInput, time.Time, error) {
	entities, err := s.org.ListLegalEntitiesForTenant(ctx, tenantID)
	if err != nil {
		return CreateOnboardingInput{}, time.Time{}, err
	}
	var entityID uint64
	for _, entity := range entities {
		if entity.Status == "active" {
			entityID, err = ids.Decode(ids.LegalEntity, entity.ID)
			if err != nil {
				return CreateOnboardingInput{}, time.Time{}, err
			}
			break
		}
	}
	if entityID == 0 {
		return CreateOnboardingInput{}, time.Time{}, apperr.DependencyUnavailable.WithDetail("企业尚未配置法人主体，无法创建入职单据。")
	}
	name := strings.TrimSpace(input.CandidateName)
	if name == "" {
		name = "待入职员工"
	}
	draft := CreateOnboardingInput{
		NewEmployee:   &CreateEmployeeInput{DisplayName: name, SourceCode: "recruitment"},
		LegalEntityID: entityID, DepartmentID: input.DepartmentID, PositionID: input.PositionID,
		TargetStartOn: input.HiredOn,
	}
	date, err := s.onboardingDate(draft)
	if err != nil {
		return CreateOnboardingInput{}, time.Time{}, err
	}
	err = s.validateEmploymentOrg(ctx, tenantID, CreateEmploymentInput{LegalEntityID: entityID, DepartmentID: input.DepartmentID, PositionID: input.PositionID})
	return draft, date, err
}

func loadHireDraft(tx *gorm.DB, tenantID, caseID uint64) (onboardingDraft, error) {
	var record OnboardingCase
	if err := tx.Where("tenant_id = ? AND id = ?", tenantID, caseID).First(&record).Error; err != nil {
		return onboardingDraft{}, err
	}
	var employment Employment
	if err := tx.Where("tenant_id = ? AND id = ?", tenantID, record.EmploymentID).First(&employment).Error; err != nil {
		return onboardingDraft{}, err
	}
	return onboardingDraft{caseID: record.ID, employeeID: employment.EmployeeID, employmentID: employment.ID}, nil
}

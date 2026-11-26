package employee

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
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

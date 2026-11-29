package payroll

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

func TestCompensationAndStatutoryEmploymentScope(t *testing.T) {
	svc, directory, ctx := newTestService(t)
	structure, err := svc.CreateStructure(ctx, CreateStructureInput{Code: "scope", Name: "标准薪酬", EffectiveFrom: "2026-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	structureID, err := ids.Decode(ids.PayStructure, structure.StructureID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateStructure(ctx, structureID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRegionalRule(ctx, CreateRegionalRuleInput{
		RegionCode: "310100", RuleCode: "social_insurance", Parameters: validParameters(), EffectiveFrom: "2026-01-01",
	}); err != nil {
		t.Fatal(err)
	}

	createCompensation := func(employmentID uint64, date string) error {
		_, err := svc.CreateCompensation(ctx, CreateCompensationInput{
			EmploymentID: employmentID, StructureID: structureID, ValidFrom: date,
			Components: []CompensationComponent{{Code: "base", Name: "基本工资", Type: "earning", Amount: "12000.00"}},
		})
		return err
	}
	setProfile := func(employmentID uint64, date string) error {
		_, err := svc.SetStatutoryProfile(ctx, SetStatutoryProfileInput{
			EmploymentID: employmentID, RegionCode: "310100", BaseAmount: "12000.00", ValidFrom: date,
		})
		return err
	}
	for _, employmentID := range []uint64{testEmploymentID, otherEmployment} {
		if err := createCompensation(employmentID, "2026-01-01"); err != nil {
			t.Fatal(err)
		}
		if err := setProfile(employmentID, "2026-01-01"); err != nil {
			t.Fatal(err)
		}
	}

	operations := []struct {
		name string
		run  func(uint64) error
	}{
		{"create compensation", func(id uint64) error { return createCompensation(id, "2026-02-01") }},
		{"list compensation", func(id uint64) error { _, err := svc.ListCompensation(ctx, id); return err }},
		{"set statutory profile", func(id uint64) error { return setProfile(id, "2026-02-01") }},
		{"get statutory profile", func(id uint64) error {
			_, err := svc.GetStatutoryProfile(ctx, id, "2026-03-01")
			return err
		}},
		{"calculate contributions", func(id uint64) error {
			_, err := svc.CalculateContributions(ctx, CalculateContributionsInput{EmploymentID: id, Year: 2026, Month: 3})
			return err
		}},
	}
	for _, fixture := range []struct {
		name  string
		scope map[uint64]struct{}
		id    uint64
		allow bool
	}{
		{"employee in scope", map[uint64]struct{}{1: {}}, testEmploymentID, true},
		{"employee outside scope", map[uint64]struct{}{1: {}}, otherEmployment, false},
		{"empty scope", map[uint64]struct{}{}, testEmploymentID, false},
		{"employment absent from tenant", nil, 999999, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			directory.scope = fixture.scope
			for _, operation := range operations {
				t.Run(operation.name, func(t *testing.T) {
					err := operation.run(fixture.id)
					if fixture.allow && err != nil || !fixture.allow && !apperr.Is(err, "RESOURCE_NOT_FOUND") {
						t.Fatalf("allowed=%v, got %v", fixture.allow, err)
					}
				})
			}
		})
	}

	directory.scope = nil
	history, err := svc.ListCompensation(ctx, otherEmployment)
	if err != nil || len(history) != 1 || history[0].ValidTo != nil {
		t.Fatalf("out-of-scope compensation history changed: %+v, %v", history, err)
	}
	profile, err := svc.GetStatutoryProfile(ctx, otherEmployment, "2026-03-01")
	if err != nil || profile.ValidFrom != "2026-01-01" {
		t.Fatalf("out-of-scope statutory profile changed: %+v, %v", profile, err)
	}
}

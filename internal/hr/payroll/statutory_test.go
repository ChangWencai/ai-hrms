package payroll

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
)

func validParameters() ContributionParameters {
	return ContributionParameters{
		BaseMin: "5000.00", BaseMax: "35000.00",
		Pension:      ContributionRate{Employee: "0.08", Employer: "0.16"},
		Medical:      ContributionRate{Employee: "0.02", Employer: "0.09"},
		Unemployment: ContributionRate{Employee: "0.005", Employer: "0.005"},
		HousingFund:  ContributionRate{Employee: "0.07", Employer: "0.07"},
	}
}

func TestCreateRegionalRuleVersions(t *testing.T) {
	service, _, ctx := newTestService(t)
	first, err := service.CreateRegionalRule(ctx, CreateRegionalRuleInput{
		RegionCode: "310100", RuleCode: "social_insurance",
		Parameters: validParameters(), EffectiveFrom: "2026-01-01",
	})
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}
	if first.VersionNo != 1 || first.Status != RuleActive {
		t.Fatalf("rule = %+v", first)
	}
	second, err := service.CreateRegionalRule(ctx, CreateRegionalRuleInput{
		RegionCode: "310100", RuleCode: "social_insurance",
		Parameters: validParameters(), EffectiveFrom: "2026-07-01",
	})
	if err != nil {
		t.Fatalf("create second rule: %v", err)
	}
	if second.VersionNo != first.VersionNo+1 {
		t.Fatalf("version = %d, want %d", second.VersionNo, first.VersionNo+1)
	}
	listed, err := service.ListRegionalRules(ctx, "310100")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("rules = %d", len(listed))
	}
}

func TestCreateRegionalRuleValidatesParameters(t *testing.T) {
	service, _, ctx := newTestService(t)
	cases := []struct {
		name   string
		mutate func(*ContributionParameters)
	}{
		{name: "max below min", mutate: func(p *ContributionParameters) { p.BaseMax = "1000.00" }},
		{name: "negative min", mutate: func(p *ContributionParameters) { p.BaseMin = "-1.00" }},
		{name: "rate above one", mutate: func(p *ContributionParameters) { p.Pension.Employee = "1.50" }},
		{name: "malformed rate", mutate: func(p *ContributionParameters) { p.Medical.Employer = "abc" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			parameters := validParameters()
			testCase.mutate(&parameters)
			if _, err := service.CreateRegionalRule(ctx, CreateRegionalRuleInput{
				RegionCode: "310100", RuleCode: "social_insurance", Parameters: parameters, EffectiveFrom: "2026-01-01",
			}); !apperr.Is(err, "VALIDATION_FAILED") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestStatutoryProfileAndContributions(t *testing.T) {
	service, _, ctx := newTestService(t)
	if _, err := service.CreateRegionalRule(ctx, CreateRegionalRuleInput{
		RegionCode: "310100", RuleCode: "social_insurance",
		Parameters: validParameters(), EffectiveFrom: "2026-01-01",
	}); err != nil {
		t.Fatalf("create rule: %v", err)
	}
	profile, err := service.SetStatutoryProfile(ctx, SetStatutoryProfileInput{
		EmploymentID: testEmploymentID, RegionCode: "310100",
		BaseAmount: "20000.00", HousingBase: "20000.00", ValidFrom: "2026-01-01",
	})
	if err != nil {
		t.Fatalf("set profile: %v", err)
	}
	if profile.BaseAmount != "20000.00" {
		t.Fatalf("base amount = %q", profile.BaseAmount)
	}
	result, err := service.CalculateContributions(ctx, CalculateContributionsInput{
		EmploymentID: testEmploymentID, Year: 2026, Month: 3,
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	if len(result.Items) != 4 {
		t.Fatalf("items = %d", len(result.Items))
	}
	// Pension: 20000 * 0.08 = 1600 employee, 20000 * 0.16 = 3200 employer.
	pension := result.Items[0]
	if pension.Item != "pension" || pension.EmployeeAmount != "1600.00" || pension.EmployerAmount != "3200.00" {
		t.Fatalf("pension = %+v", pension)
	}
	// Employee total: 1600 + 400 + 100 + 1400 = 3500.
	if result.EmployeeTotal != "3500.00" {
		t.Fatalf("employee total = %s", result.EmployeeTotal)
	}
	// Employer total: 3200 + 1800 + 100 + 1400 = 6500.
	if result.EmployerTotal != "6500.00" {
		t.Fatalf("employer total = %s", result.EmployerTotal)
	}
}

func TestContributionBaseIsClampedToRegionRange(t *testing.T) {
	service, _, ctx := newTestService(t)
	if _, err := service.CreateRegionalRule(ctx, CreateRegionalRuleInput{
		RegionCode: "310100", RuleCode: "social_insurance",
		Parameters: validParameters(), EffectiveFrom: "2026-01-01",
	}); err != nil {
		t.Fatalf("create rule: %v", err)
	}
	// A base below the region minimum is raised to the minimum.
	if _, err := service.SetStatutoryProfile(ctx, SetStatutoryProfileInput{
		EmploymentID: testEmploymentID, RegionCode: "310100",
		BaseAmount: "1000.00", ValidFrom: "2026-01-01",
	}); err != nil {
		t.Fatalf("set profile: %v", err)
	}
	result, err := service.CalculateContributions(ctx, CalculateContributionsInput{
		EmploymentID: testEmploymentID, Year: 2026, Month: 3,
	})
	if err != nil {
		t.Fatalf("calculate: %v", err)
	}
	if result.Items[0].Base != "5000.00" {
		t.Fatalf("clamped base = %s", result.Items[0].Base)
	}
	if result.EmployeeTotal != "875.00" {
		t.Fatalf("employee total = %s", result.EmployeeTotal)
	}
}

func TestStatutoryProfileMissingRule(t *testing.T) {
	service, _, ctx := newTestService(t)
	if _, err := service.SetStatutoryProfile(ctx, SetStatutoryProfileInput{
		EmploymentID: testEmploymentID, RegionCode: "999999",
		BaseAmount: "10000.00", ValidFrom: "2026-01-01",
	}); err != nil {
		t.Fatalf("set profile: %v", err)
	}
	if _, err := service.CalculateContributions(ctx, CalculateContributionsInput{
		EmploymentID: testEmploymentID, Year: 2026, Month: 3,
	}); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("missing rule error = %v", err)
	}
	if _, err := service.CalculateContributions(ctx, CalculateContributionsInput{EmploymentID: 999999, Year: 2026, Month: 3}); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("missing profile error = %v", err)
	}
}

package payroll

import (
	"context"
	"encoding/json"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// defaultRuleSetCode is the code of the rule set created for every tenant.
const defaultRuleSetCode = "default"

// ProvisionTenant creates the default payroll rule set so the first calculation
// has a rule set to reference (payroll_runs.rule_set_id is NOT NULL with a
// foreign key to payroll_rule_sets).
func (s *Service) ProvisionTenant(ctx context.Context, tx *gorm.DB, bootstrap iam.TenantBootstrap) error {
	_, err := s.ensureDefaultRuleSet(ctx, tx, bootstrap.TenantID)
	return err
}

// ensureDefaultRuleSet returns the tenant's active rule set, creating the default
// one when it is missing. It is idempotent and used both by provisioning and by
// the first calculation for tenants created before provisioning existed.
func (s *Service) ensureDefaultRuleSet(ctx context.Context, tx *gorm.DB, tenantID uint64) (RuleSet, error) {
	existing, found, err := s.store.ActiveRuleSet(ctx, tx, tenantID)
	if err != nil {
		return RuleSet{}, err
	}
	if found {
		return existing, nil
	}
	id, err := s.store.NewID()
	if err != nil {
		return RuleSet{}, err
	}
	rules, marshalErr := json.Marshal(map[string]any{
		"incomeTax":      "progressive",
		"socialSecurity": "statutory",
		"rounding":       "half_up",
	})
	if marshalErr != nil {
		return RuleSet{}, marshalErr
	}
	record := RuleSet{
		TenantID: tenantID, ID: id, Code: defaultRuleSetCode, VersionNo: 1,
		RulesJSON: rules, Status: RuleSetActive,
	}
	if createErr := s.store.CreateRuleSet(tx, record); createErr != nil {
		if store.IsDuplicate(createErr) {
			// Another request created it first; read it back.
			created, nowFound, lookupErr := s.store.ActiveRuleSet(ctx, tx, tenantID)
			if lookupErr != nil {
				return RuleSet{}, lookupErr
			}
			if nowFound {
				return created, nil
			}
		}
		return RuleSet{}, createErr
	}
	return record, nil
}

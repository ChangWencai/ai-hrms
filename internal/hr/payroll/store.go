package payroll

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store provides tenant-scoped payroll persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a payroll store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("payroll store requires a database and ID generator")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// NewID allocates an internal identifier.
func (s *Store) NewID() (uint64, error) { return s.nextID() }

// DB exposes the database for transaction composition inside the domain.
func (s *Store) DB() *gorm.DB { return s.db }

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// CreateStructure inserts a pay structure version.
func (s *Store) CreateStructure(tx *gorm.DB, record PayStructure) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create pay structure")
	}
	return nil
}

// Structures lists pay structures newest first.
func (s *Store) Structures(ctx context.Context, tenantID uint64, status string) ([]PayStructure, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []PayStructure
	if err := query.Order("code ASC, version_no DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list pay structures")
	}
	return records, nil
}

// StructureByID loads one pay structure.
func (s *Store) StructureByID(ctx context.Context, tenantID, id uint64) (PayStructure, error) {
	var record PayStructure
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PayStructure{}, apperr.NotFound
	}
	if err != nil {
		return PayStructure{}, errors.New("could not read pay structure")
	}
	return record, nil
}

// LatestStructureVersion returns the highest version of a structure code.
func (s *Store) LatestStructureVersion(ctx context.Context, tenantID uint64, code string) (PayStructure, bool, error) {
	var record PayStructure
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND code = ?", tenantID, code).
		Order("version_no DESC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PayStructure{}, false, nil
	}
	if err != nil {
		return PayStructure{}, false, errors.New("could not read pay structure version")
	}
	return record, true, nil
}

// ActivateStructure marks one structure active.
func (s *Store) ActivateStructure(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&PayStructure{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not activate pay structure")
	}
	return nil
}

// ---------------------------------------------------------------- compensation

// CreateCompensation inserts a compensation record.
func (s *Store) CreateCompensation(tx *gorm.DB, record CompensationRecord) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create compensation record")
	}
	return nil
}

// CompensationForEmployment lists compensation records of one employment.
func (s *Store) CompensationForEmployment(ctx context.Context, tenantID, employmentID uint64) ([]CompensationRecord, error) {
	var records []CompensationRecord
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).
		Order("valid_from DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list compensation records")
	}
	return records, nil
}

// ActiveCompensation loads all active compensation records of a tenant.
func (s *Store) ActiveCompensation(ctx context.Context, tenantID uint64) ([]CompensationRecord, error) {
	var records []CompensationRecord
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ?", tenantID, CompensationActive).
		Order("employment_id ASC, valid_from DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list compensation records")
	}
	return records, nil
}

// ClosePreviousCompensation closes open records before a new validity start.
func (s *Store) ClosePreviousCompensation(tx *gorm.DB, tenantID, employmentID uint64, before time.Time, validTo time.Time) error {
	result := s.conn(tx).Model(&CompensationRecord{}).
		Where("tenant_id = ? AND employment_id = ? AND valid_to IS NULL AND valid_from < ?", tenantID, employmentID, before).
		Updates(map[string]any{"valid_to": validTo})
	if result.Error != nil {
		return errors.New("could not close previous compensation record")
	}
	return nil
}

// ---------------------------------------------------------------- periods

// CreatePeriod inserts a payroll period.
func (s *Store) CreatePeriod(tx *gorm.DB, record Period) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create payroll period")
	}
	return nil
}

// Periods lists payroll periods newest first.
func (s *Store) Periods(ctx context.Context, tenantID uint64) ([]Period, error) {
	var records []Period
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).
		Order("year_no DESC, month_no DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list payroll periods")
	}
	return records, nil
}

// PeriodByID loads one period.
func (s *Store) PeriodByID(ctx context.Context, tenantID, id uint64) (Period, error) {
	return s.period(s.db.WithContext(ctx), tenantID, id)
}

// PeriodByIDTx loads one period inside a transaction.
func (s *Store) PeriodByIDTx(tx *gorm.DB, tenantID, id uint64) (Period, error) {
	return s.period(tx, tenantID, id)
}

func (s *Store) period(db *gorm.DB, tenantID, id uint64) (Period, error) {
	var record Period
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Period{}, apperr.NotFound
	}
	if err != nil {
		return Period{}, errors.New("could not read payroll period")
	}
	return record, nil
}

// PeriodByMonth loads a period by year and month.
func (s *Store) PeriodByMonth(ctx context.Context, tenantID uint64, year int, month int) (Period, bool, error) {
	var record Period
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND year_no = ? AND month_no = ?", tenantID, year, month).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Period{}, false, nil
	}
	if err != nil {
		return Period{}, false, errors.New("could not read payroll period")
	}
	return record, true, nil
}

// UpdatePeriod applies a partial update.
func (s *Store) UpdatePeriod(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Period{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update payroll period")
	}
	return nil
}

// ---------------------------------------------------------------- runs

// NextRunNo returns the next run number for a period.
// NextRunNo reserves the next run number for a period. The period row is locked
// first so two concurrent calculations cannot pick the same number and collide on
// uq_payroll_run_number. SQLite has a single writer and skips the row lock.
func (s *Store) NextRunNo(ctx context.Context, tx *gorm.DB, tenantID, periodID uint64) (uint32, error) {
	if tx != nil && tx.Name() == "mysql" {
		var locked Period
		if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, periodID).First(&locked).Error; err != nil {
			return 0, errors.New("could not lock payroll period")
		}
	}
	var latest uint32
	if err := s.conn(tx).WithContext(ctx).Model(&Run{}).
		Where("tenant_id = ? AND payroll_period_id = ?", tenantID, periodID).
		Select("COALESCE(MAX(run_no), 0)").Scan(&latest).Error; err != nil {
		return 0, errors.New("could not read payroll run number")
	}
	return latest + 1, nil
}

// CreateRun inserts a payroll run.
func (s *Store) CreateRun(tx *gorm.DB, record Run) error {
	return s.conn(tx).Create(&record).Error
}

// UpdateRun applies a partial update.
func (s *Store) UpdateRun(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Run{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update payroll run")
	}
	return nil
}

// RunByID loads one run.
func (s *Store) RunByID(ctx context.Context, tenantID, id uint64) (Run, error) {
	var record Run
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Run{}, apperr.NotFound
	}
	if err != nil {
		return Run{}, errors.New("could not read payroll run")
	}
	return record, nil
}

// RunsByPeriod lists runs of a period.
func (s *Store) RunsByPeriod(ctx context.Context, tenantID, periodID uint64) ([]Run, error) {
	var records []Run
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND payroll_period_id = ?", tenantID, periodID).
		Order("run_no DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list payroll runs")
	}
	return records, nil
}

// RunEmployees lists calculated employees of a run.
func (s *Store) RunEmployees(ctx context.Context, tenantID, runID uint64) ([]RunEmployee, error) {
	return s.RunEmployeesTx(ctx, nil, tenantID, runID)
}

// RunEmployeesTx lists calculated employees inside a transaction.
func (s *Store) RunEmployeesTx(ctx context.Context, tx *gorm.DB, tenantID, runID uint64) ([]RunEmployee, error) {
	var records []RunEmployee
	if err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND payroll_run_id = ?", tenantID, runID).
		Order("id ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list payroll run employees")
	}
	return records, nil
}

// CreateRunEmployee inserts one calculated employee.
func (s *Store) CreateRunEmployee(tx *gorm.DB, record RunEmployee) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create payroll run employee")
	}
	return nil
}

// CreateRunEmployees inserts run employees in batches. Payroll runs touch every
// enrolled employee, so per-row inserts make the transaction O(n) round trips.
func (s *Store) CreateRunEmployees(tx *gorm.DB, records []RunEmployee) error {
	if len(records) == 0 {
		return nil
	}
	if err := s.conn(tx).CreateInBatches(&records, 200).Error; err != nil {
		return errors.New("could not create payroll run employees")
	}
	return nil
}

// CreateResultItems inserts result items.
func (s *Store) CreateResultItems(tx *gorm.DB, rows []ResultItem) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.conn(tx).Create(&rows).Error; err != nil {
		return errors.New("could not create payroll result items")
	}
	return nil
}

// ResultItemsByEmployees loads result items of several employees.
func (s *Store) ResultItemsByEmployees(ctx context.Context, tenantID uint64, employeeIDs []uint64) (map[uint64][]ResultItem, error) {
	result := map[uint64][]ResultItem{}
	if len(employeeIDs) == 0 {
		return result, nil
	}
	var records []ResultItem
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND payroll_run_employee_id IN ?", tenantID, employeeIDs).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list payroll result items")
	}
	for _, record := range records {
		result[record.PayrollRunEmployeeID] = append(result[record.PayrollRunEmployeeID], record)
	}
	return result, nil
}

// ---------------------------------------------------------------- payslips

// CreatePayslips inserts payslips in batches for one payroll run.
func (s *Store) CreatePayslips(tx *gorm.DB, records []Payslip) error {
	if len(records) == 0 {
		return nil
	}
	if err := s.conn(tx).CreateInBatches(&records, 200).Error; err != nil {
		return errors.New("could not create payslips")
	}
	return nil
}

// CreatePayslip inserts a payslip.
func (s *Store) CreatePayslip(tx *gorm.DB, record Payslip) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create payslip")
	}
	return nil
}

// PayslipByID loads one payslip.
func (s *Store) PayslipByID(ctx context.Context, tenantID, id uint64) (Payslip, error) {
	var record Payslip
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Payslip{}, apperr.NotFound
	}
	if err != nil {
		return Payslip{}, errors.New("could not read payslip")
	}
	return record, nil
}

// PayslipByRunEmployee loads the payslip of one run employee.
func (s *Store) PayslipByRunEmployee(ctx context.Context, tenantID, runEmployeeID uint64) (Payslip, bool, error) {
	var record Payslip
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND payroll_run_employee_id = ?", tenantID, runEmployeeID).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Payslip{}, false, nil
	}
	if err != nil {
		return Payslip{}, false, errors.New("could not read payslip")
	}
	return record, true, nil
}

// RunEmployeeByID loads one run employee.
func (s *Store) RunEmployeeByID(ctx context.Context, tenantID, id uint64) (RunEmployee, error) {
	var record RunEmployee
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RunEmployee{}, apperr.NotFound
	}
	if err != nil {
		return RunEmployee{}, errors.New("could not read payroll run employee")
	}
	return record, nil
}

// PublishPayslips publishes every payslip of a run.
func (s *Store) PublishPayslips(tx *gorm.DB, tenantID uint64, runEmployeeIDs []uint64, at time.Time) error {
	if len(runEmployeeIDs) == 0 {
		return nil
	}
	result := s.conn(tx).Model(&Payslip{}).
		Where("tenant_id = ? AND payroll_run_employee_id IN ?", tenantID, runEmployeeIDs).
		Updates(map[string]any{"status": PayslipPublished, "published_at": at})
	if result.Error != nil {
		return errors.New("could not publish payslips")
	}
	return nil
}

// PayslipsByEmployments lists published payslips of the given employments.
func (s *Store) PayslipsByEmployments(ctx context.Context, tenantID uint64, employmentIDs []uint64) ([]Payslip, []RunEmployee, error) {
	if len(employmentIDs) == 0 {
		return nil, nil, nil
	}
	var employees []RunEmployee
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id IN ?", tenantID, employmentIDs).
		Order("calculated_at DESC").Find(&employees).Error; err != nil {
		return nil, nil, errors.New("could not list payslip employees")
	}
	employeeIDs := make([]uint64, 0, len(employees))
	for _, employee := range employees {
		employeeIDs = append(employeeIDs, employee.ID)
	}
	var payslips []Payslip
	if len(employeeIDs) > 0 {
		if err := s.db.WithContext(ctx).
			Where("tenant_id = ? AND payroll_run_employee_id IN ? AND status = ?", tenantID, employeeIDs, PayslipPublished).
			Find(&payslips).Error; err != nil {
			return nil, nil, errors.New("could not list payslips")
		}
	}
	return payslips, employees, nil
}

// MarkPayslipViewed records the first view.
func (s *Store) MarkPayslipViewed(tx *gorm.DB, tenantID, id uint64, at time.Time) error {
	result := s.conn(tx).Model(&Payslip{}).
		Where("tenant_id = ? AND id = ? AND viewed_at IS NULL", tenantID, id).
		Updates(map[string]any{"viewed_at": at})
	if result.Error != nil {
		return errors.New("could not update payslip view")
	}
	return nil
}

// ActiveRuleSet returns the tenant's active rule set, if any.
func (s *Store) ActiveRuleSet(ctx context.Context, tx *gorm.DB, tenantID uint64) (RuleSet, bool, error) {
	var record RuleSet
	err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND status = ?", tenantID, RuleSetActive).
		Order("version_no DESC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RuleSet{}, false, nil
	}
	if err != nil {
		return RuleSet{}, false, errors.New("could not read payroll rule set")
	}
	return record, true, nil
}

// CreateRuleSet inserts a rule set.
func (s *Store) CreateRuleSet(tx *gorm.DB, record RuleSet) error {
	return s.conn(tx).Create(&record).Error
}

// NextRuleVersion returns the next version number for a region rule.
func (s *Store) NextRuleVersion(tx *gorm.DB, tenantID uint64, regionCode, ruleCode string) (uint32, error) {
	var latest int64
	if err := s.conn(tx).Model(&RegionalContributionRule{}).
		Where("tenant_id = ? AND region_code = ? AND rule_code = ?", tenantID, regionCode, ruleCode).
		Select("COALESCE(MAX(version_no), 0)").Scan(&latest).Error; err != nil {
		return 0, errors.New("could not read contribution rule version")
	}
	if latest < 0 {
		latest = 0
	}
	return uint32(latest) + 1, nil
}

// CreateRegionalRule inserts a contribution rule version.
func (s *Store) CreateRegionalRule(tx *gorm.DB, record RegionalContributionRule) error {
	return s.conn(tx).Create(&record).Error
}

// RegionalRules lists contribution rules, optionally filtered by region.
func (s *Store) RegionalRules(ctx context.Context, tenantID uint64, regionCode string, limit int) ([]RegionalContributionRule, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(regionCode) != "" {
		query = query.Where("region_code = ?", regionCode)
	}
	var records []RegionalContributionRule
	if err := query.Order("region_code ASC, rule_code ASC, version_no DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list contribution rules")
	}
	return records, nil
}

// EffectiveRegionalRule returns the rule effective on a date for a region.
func (s *Store) EffectiveRegionalRule(ctx context.Context, tenantID uint64, regionCode string, onDate time.Time) (RegionalContributionRule, error) {
	var record RegionalContributionRule
	query := s.db.WithContext(ctx).Where("tenant_id = ? AND region_code = ? AND status = ?", tenantID, regionCode, RuleActive).
		Where("effective_from <= ?", onDate).
		Where("(effective_to IS NULL OR effective_to >= ?)", onDate).
		Order("version_no DESC")
	err := query.First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RegionalContributionRule{}, apperr.NotFound
	}
	if err != nil {
		return RegionalContributionRule{}, errors.New("could not read contribution rule")
	}
	return record, nil
}

// CreateStatutoryProfile inserts a statutory profile.
func (s *Store) CreateStatutoryProfile(tx *gorm.DB, record EmployeeStatutoryProfile) error {
	return s.conn(tx).Create(&record).Error
}

// StatutoryProfileOn returns the profile effective on a date for an employment.
func (s *Store) StatutoryProfileOn(ctx context.Context, tenantID, employmentID uint64, onDate time.Time) (EmployeeStatutoryProfile, error) {
	var record EmployeeStatutoryProfile
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).
		Where("valid_from <= ?", onDate).
		Where("(valid_to IS NULL OR valid_to >= ?)", onDate).
		Order("valid_from DESC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return EmployeeStatutoryProfile{}, apperr.NotFound
	}
	if err != nil {
		return EmployeeStatutoryProfile{}, errors.New("could not read statutory profile")
	}
	return record, nil
}

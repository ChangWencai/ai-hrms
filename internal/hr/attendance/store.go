package attendance

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store provides tenant-scoped attendance persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds an attendance store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("attendance store requires a database and ID generator")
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

func lockForUpdate(db *gorm.DB) clause.Locking {
	if db != nil && db.Name() == "sqlite" {
		return clause.Locking{}
	}
	return clause.Locking{Strength: "UPDATE"}
}

// ---------------------------------------------------------------- leave types

// CreateLeaveType inserts a leave type.
func (s *Store) CreateLeaveType(tx *gorm.DB, record LeaveType) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		// A unique violation means another request created the same code
		// concurrently; report a conflict instead of a server error.
		if store.IsDuplicate(err) {
			return apperr.New(409, "LEAVE_TYPE_CODE_EXISTS", "Leave type exists", "假种代码已存在。")
		}
		return errors.New("could not create leave type")
	}
	return nil
}

// LeaveTypeByID loads a leave type.
func (s *Store) LeaveTypeByID(ctx context.Context, tenantID, id uint64) (LeaveType, error) {
	var record LeaveType
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveType{}, apperr.NotFound
	}
	if err != nil {
		return LeaveType{}, errors.New("could not read leave type")
	}
	return record, nil
}

// LeaveTypeByCode loads a leave type by its tenant-unique code.
func (s *Store) LeaveTypeByCode(ctx context.Context, tenantID uint64, code string) (LeaveType, error) {
	return s.leaveTypeByCode(s.db.WithContext(ctx), tenantID, code)
}

// LeaveTypes lists the tenant leave types in code order.
func (s *Store) LeaveTypes(ctx context.Context, tenantID uint64, includeInactive bool) ([]LeaveType, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if !includeInactive {
		query = query.Where("status = ?", "active")
	}
	var records []LeaveType
	if err := query.Order("code ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list leave types")
	}
	return records, nil
}

// UpdateLeaveType applies a partial update.
func (s *Store) UpdateLeaveType(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&LeaveType{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update leave type")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- leave accounts

// CreateLeaveAccount inserts a leave account.
func (s *Store) CreateLeaveAccount(tx *gorm.DB, record LeaveAccount) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create leave account")
	}
	return nil
}

// LockLeaveAccount loads and locks one account by id.
func (s *Store) LockLeaveAccount(tx *gorm.DB, tenantID, id uint64) (LeaveAccount, error) {
	var record LeaveAccount
	err := tx.Clauses(lockForUpdate(tx)).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveAccount{}, apperr.NotFound
	}
	if err != nil {
		return LeaveAccount{}, errors.New("could not read leave account")
	}
	return record, nil
}

// LeaveAccountByID loads one account without a write lock.
func (s *Store) LeaveAccountByID(ctx context.Context, tenantID, id uint64) (LeaveAccount, error) {
	var record LeaveAccount
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveAccount{}, apperr.NotFound
	}
	if err != nil {
		return LeaveAccount{}, errors.New("could not read leave account")
	}
	return record, nil
}

// LockLeaveAccountFor locks the account that covers the given date.
func (s *Store) LockLeaveAccountFor(tx *gorm.DB, tenantID, employmentID, leaveTypeID uint64, on time.Time) (LeaveAccount, error) {
	var record LeaveAccount
	err := tx.Clauses(lockForUpdate(tx)).
		Where(
			"tenant_id = ? AND employment_id = ? AND leave_type_id = ? AND period_start <= ? AND (period_end IS NULL OR period_end >= ?)",
			tenantID, employmentID, leaveTypeID, on, on,
		).
		Order("period_start DESC").
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveAccount{}, apperr.NotFound
	}
	if err != nil {
		return LeaveAccount{}, errors.New("could not read leave account")
	}
	return record, nil
}

// LeaveAccountCovering loads the account covering the given date without a
// write lock. It is used by read-only previews.
func (s *Store) LeaveAccountCovering(ctx context.Context, tenantID, employmentID, leaveTypeID uint64, on time.Time) (LeaveAccount, error) {
	var record LeaveAccount
	err := s.db.WithContext(ctx).
		Where(
			"tenant_id = ? AND employment_id = ? AND leave_type_id = ? AND period_start <= ? AND (period_end IS NULL OR period_end >= ?)",
			tenantID, employmentID, leaveTypeID, on, on,
		).
		Order("period_start DESC").
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveAccount{}, apperr.NotFound
	}
	if err != nil {
		return LeaveAccount{}, errors.New("could not read leave account")
	}
	return record, nil
}

// LeaveAccountsByEmployment lists the accounts of one employment.
func (s *Store) LeaveAccountsByEmployment(ctx context.Context, tenantID, employmentID uint64) ([]LeaveAccount, error) {
	var records []LeaveAccount
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).
		Order("period_start DESC, id ASC").
		Find(&records).Error
	if err != nil {
		return nil, errors.New("could not list leave accounts")
	}
	return records, nil
}

// LeaveAccountsByEmployments lists accounts for several employments at once.
func (s *Store) LeaveAccountsByEmployments(ctx context.Context, tenantID uint64, employmentIDs []uint64) ([]LeaveAccount, error) {
	if len(employmentIDs) == 0 {
		return nil, nil
	}
	var records []LeaveAccount
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id IN ?", tenantID, employmentIDs).
		Order("employment_id ASC, period_start DESC").
		Find(&records).Error
	if err != nil {
		return nil, errors.New("could not list leave accounts")
	}
	return records, nil
}

// UpdateLeaveAccount applies a partial update.
func (s *Store) UpdateLeaveAccount(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&LeaveAccount{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update leave account")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- ledger

// CreateLedgerEntry appends one balance movement.
func (s *Store) CreateLedgerEntry(tx *gorm.DB, record LeaveLedgerEntry) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not append leave ledger entry")
	}
	return nil
}

// LedgerEntryByKey reports whether an idempotent movement was already applied.
func (s *Store) LedgerEntryByKey(ctx context.Context, tenantID uint64, key string) (LeaveLedgerEntry, bool, error) {
	return s.ledgerEntryByKey(s.db.WithContext(ctx), tenantID, key)
}

// LedgerEntries lists the movements of one account in append order.
func (s *Store) LedgerEntries(ctx context.Context, tenantID, accountID uint64, limit int) ([]LeaveLedgerEntry, error) {
	var records []LeaveLedgerEntry
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND leave_account_id = ?", tenantID, accountID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&records).Error
	if err != nil {
		return nil, errors.New("could not list leave ledger entries")
	}
	return records, nil
}

// ---------------------------------------------------------------- applications

// CreateLeaveApplication inserts an application.
func (s *Store) CreateLeaveApplication(tx *gorm.DB, record LeaveApplication) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create leave application")
	}
	return nil
}

// LeaveApplicationByID loads an application.
func (s *Store) LeaveApplicationByID(ctx context.Context, tenantID, id uint64) (LeaveApplication, error) {
	return s.leaveApplication(s.db.WithContext(ctx), tenantID, id)
}

// LeaveApplicationByIDTx loads an application inside a transaction.
func (s *Store) LeaveApplicationByIDTx(tx *gorm.DB, tenantID, id uint64) (LeaveApplication, error) {
	return s.leaveApplication(tx, tenantID, id)
}

func (s *Store) leaveApplication(db *gorm.DB, tenantID, id uint64) (LeaveApplication, error) {
	var record LeaveApplication
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveApplication{}, apperr.NotFound
	}
	if err != nil {
		return LeaveApplication{}, errors.New("could not read leave application")
	}
	return record, nil
}

// UpdateLeaveApplication applies a partial update.
func (s *Store) UpdateLeaveApplication(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&LeaveApplication{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update leave application")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// LeaveApplicationFilter narrows the application list.
type LeaveApplicationFilter struct {
	EmploymentIDs []uint64
	Statuses      []string
	From          *time.Time
	To            *time.Time
	Limit         int
}

// LeaveApplications lists applications matching the filter.
func (s *Store) LeaveApplications(ctx context.Context, tenantID uint64, filter LeaveApplicationFilter) ([]LeaveApplication, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if len(filter.EmploymentIDs) > 0 {
		query = query.Where("employment_id IN ?", filter.EmploymentIDs)
	}
	if len(filter.Statuses) > 0 {
		query = query.Where("status IN ?", filter.Statuses)
	}
	if filter.From != nil {
		query = query.Where("ends_at_utc >= ?", *filter.From)
	}
	if filter.To != nil {
		query = query.Where("starts_at_utc <= ?", *filter.To)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var records []LeaveApplication
	if err := query.Order("starts_at_utc DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list leave applications")
	}
	return records, nil
}

// OverlappingApplication reports whether an active application overlaps the
// period for the same employment.
func (s *Store) OverlappingApplication(ctx context.Context, tx *gorm.DB, tenantID, employmentID uint64, startsAt, endsAt time.Time) (bool, error) {
	db := s.conn(tx).WithContext(ctx)
	var count int64
	err := db.Model(&LeaveApplication{}).
		Where("tenant_id = ? AND employment_id = ? AND status IN ?", tenantID, employmentID, []string{LeaveSubmitted, LeavePendingApproval, LeaveApproved, LeaveBlocked}).
		Where("starts_at_utc < ? AND ends_at_utc > ?", endsAt, startsAt).
		Count(&count).Error
	if err != nil {
		return false, errors.New("could not check overlapping leave applications")
	}
	return count > 0, nil
}

// CreateSegments inserts the work-date split of one application.
func (s *Store) CreateSegments(tx *gorm.DB, records []LeaveApplicationSegment) error {
	if len(records) == 0 {
		return nil
	}
	if err := s.conn(tx).Create(&records).Error; err != nil {
		return errors.New("could not create leave application segments")
	}
	return nil
}

// SegmentsByApplication lists the date split of one application.
func (s *Store) SegmentsByApplication(ctx context.Context, tenantID, applicationID uint64) ([]LeaveApplicationSegment, error) {
	var records []LeaveApplicationSegment
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND leave_application_id = ?", tenantID, applicationID).
		Order("work_date ASC").
		Find(&records).Error
	if err != nil {
		return nil, errors.New("could not list leave application segments")
	}
	return records, nil
}

// ---------------------------------------------------------------- policies

// CreatePolicy inserts an attendance policy.
func (s *Store) CreatePolicy(tx *gorm.DB, record AttendancePolicy) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create attendance policy")
	}
	return nil
}

// PolicyByID loads an attendance policy.
func (s *Store) PolicyByID(ctx context.Context, tenantID, id uint64) (AttendancePolicy, error) {
	var record AttendancePolicy
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AttendancePolicy{}, apperr.NotFound
	}
	if err != nil {
		return AttendancePolicy{}, errors.New("could not read attendance policy")
	}
	return record, nil
}

// Policies lists the tenant attendance policies in code order.
func (s *Store) Policies(ctx context.Context, tenantID uint64) ([]AttendancePolicy, error) {
	return s.policies(s.db.WithContext(ctx), tenantID)
}

// CreatePolicyVersion inserts a published policy version.
func (s *Store) CreatePolicyVersion(tx *gorm.DB, record AttendancePolicyVersion) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create attendance policy version")
	}
	return nil
}

// PolicyVersionByID loads a policy version.
func (s *Store) PolicyVersionByID(ctx context.Context, tenantID, id uint64) (AttendancePolicyVersion, error) {
	var record AttendancePolicyVersion
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AttendancePolicyVersion{}, apperr.NotFound
	}
	if err != nil {
		return AttendancePolicyVersion{}, errors.New("could not read attendance policy version")
	}
	return record, nil
}

// LatestPolicyVersionFor returns the version effective on the given date.
func (s *Store) LatestPolicyVersionFor(ctx context.Context, tenantID, policyID uint64, on time.Time) (AttendancePolicyVersion, error) {
	return s.latestPolicyVersionFor(s.db.WithContext(ctx), tenantID, policyID, on)
}

// PolicyVersions lists all published versions of a policy.
func (s *Store) PolicyVersions(ctx context.Context, tenantID, policyID uint64) ([]AttendancePolicyVersion, error) {
	var records []AttendancePolicyVersion
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND policy_id = ?", tenantID, policyID).
		Order("version_no DESC").
		Find(&records).Error
	if err != nil {
		return nil, errors.New("could not list attendance policy versions")
	}
	return records, nil
}

// Transaction-aware variants: callers inside a local transaction must use these
// so the read participates in the same connection instead of opening another.

// leaveTypeByCode is the shared implementation.
func (s *Store) leaveTypeByCode(db *gorm.DB, tenantID uint64, code string) (LeaveType, error) {
	var record LeaveType
	err := db.Where("tenant_id = ? AND code = ?", tenantID, code).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LeaveType{}, apperr.NotFound
	}
	if err != nil {
		return LeaveType{}, errors.New("could not read leave type")
	}
	return record, nil
}

// LeaveTypeByCodeTx loads a leave type inside a transaction.
func (s *Store) LeaveTypeByCodeTx(tx *gorm.DB, tenantID uint64, code string) (LeaveType, error) {
	return s.leaveTypeByCode(tx, tenantID, code)
}

func (s *Store) policies(db *gorm.DB, tenantID uint64) ([]AttendancePolicy, error) {
	var records []AttendancePolicy
	if err := db.Where("tenant_id = ?", tenantID).Order("code ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list attendance policies")
	}
	return records, nil
}

// PoliciesTx lists policies inside a transaction.
func (s *Store) PoliciesTx(tx *gorm.DB, tenantID uint64) ([]AttendancePolicy, error) {
	return s.policies(tx, tenantID)
}

func (s *Store) latestPolicyVersionFor(db *gorm.DB, tenantID, policyID uint64, on time.Time) (AttendancePolicyVersion, error) {
	var record AttendancePolicyVersion
	err := db.
		Where(
			"tenant_id = ? AND policy_id = ? AND published_at IS NOT NULL AND effective_from <= ? AND (effective_to IS NULL OR effective_to >= ?)",
			tenantID, policyID, on, on,
		).
		Order("version_no DESC").
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AttendancePolicyVersion{}, apperr.NotFound
	}
	if err != nil {
		return AttendancePolicyVersion{}, errors.New("could not read effective attendance policy version")
	}
	return record, nil
}

// LatestPolicyVersionForTx returns the effective version inside a transaction.
func (s *Store) LatestPolicyVersionForTx(tx *gorm.DB, tenantID, policyID uint64, on time.Time) (AttendancePolicyVersion, error) {
	return s.latestPolicyVersionFor(tx, tenantID, policyID, on)
}

func (s *Store) ledgerEntryByKey(db *gorm.DB, tenantID uint64, key string) (LeaveLedgerEntry, bool, error) {
	var record LeaveLedgerEntry
	err := db.Where("tenant_id = ? AND idempotency_key = ?", tenantID, key).First(&record).Error
	switch {
	case err == nil:
		return record, true, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return LeaveLedgerEntry{}, false, nil
	default:
		return LeaveLedgerEntry{}, false, errors.New("could not read leave ledger entry")
	}
}

// LedgerEntryByKeyTx checks the idempotency key inside a transaction.
func (s *Store) LedgerEntryByKeyTx(tx *gorm.DB, tenantID uint64, key string) (LeaveLedgerEntry, bool, error) {
	return s.ledgerEntryByKey(tx, tenantID, key)
}

// CreateOvertime inserts an overtime application.
func (s *Store) CreateOvertime(tx *gorm.DB, record OvertimeApplication) error {
	return s.conn(tx).Create(&record).Error
}

// OvertimeByID loads one overtime application.
func (s *Store) OvertimeByID(ctx context.Context, tenantID, id uint64) (OvertimeApplication, error) {
	var record OvertimeApplication
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return OvertimeApplication{}, apperr.NotFound
	}
	if err != nil {
		return OvertimeApplication{}, errors.New("could not read overtime application")
	}
	return record, nil
}

// OvertimeApplications lists overtime applications filtered by status.
func (s *Store) OvertimeApplications(ctx context.Context, tenantID uint64, status string, limit int) ([]OvertimeApplication, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(status) != "" {
		query = query.Where("status = ?", status)
	}
	var records []OvertimeApplication
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list overtime applications")
	}
	return records, nil
}

// UpdateOvertime applies a partial update to an overtime application.
func (s *Store) UpdateOvertime(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	return s.conn(tx).Model(&OvertimeApplication{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error
}

// OvertimeByIDTx loads one overtime application inside a caller transaction.
func (s *Store) OvertimeByIDTx(tx *gorm.DB, tenantID, id uint64) (OvertimeApplication, error) {
	var record OvertimeApplication
	err := s.conn(tx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return OvertimeApplication{}, apperr.NotFound
	}
	if err != nil {
		return OvertimeApplication{}, errors.New("could not read overtime application")
	}
	return record, nil
}

// CreateBusinessTrip inserts a trip application.
func (s *Store) CreateBusinessTrip(tx *gorm.DB, record BusinessTripApplication) error {
	return s.conn(tx).Create(&record).Error
}

// BusinessTripByID loads one trip application.
func (s *Store) BusinessTripByID(ctx context.Context, tenantID, id uint64) (BusinessTripApplication, error) {
	var record BusinessTripApplication
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BusinessTripApplication{}, apperr.NotFound
	}
	if err != nil {
		return BusinessTripApplication{}, errors.New("could not read business trip application")
	}
	return record, nil
}

// BusinessTripByIDTx loads one trip application inside a caller transaction.
func (s *Store) BusinessTripByIDTx(tx *gorm.DB, tenantID, id uint64) (BusinessTripApplication, error) {
	var record BusinessTripApplication
	err := s.conn(tx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BusinessTripApplication{}, apperr.NotFound
	}
	if err != nil {
		return BusinessTripApplication{}, errors.New("could not read business trip application")
	}
	return record, nil
}

// BusinessTrips lists trip applications filtered by status.
func (s *Store) BusinessTrips(ctx context.Context, tenantID uint64, status string, limit int) ([]BusinessTripApplication, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(status) != "" {
		query = query.Where("status = ?", status)
	}
	var records []BusinessTripApplication
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list business trip applications")
	}
	return records, nil
}

// UpdateBusinessTrip applies a partial update to a trip application.
func (s *Store) UpdateBusinessTrip(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	return s.conn(tx).Model(&BusinessTripApplication{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error
}

// CreateAdjustment inserts a punch correction request.
func (s *Store) CreateAdjustment(tx *gorm.DB, record AttendanceAdjustment) error {
	return s.conn(tx).Create(&record).Error
}

// AdjustmentByID loads one correction request.
func (s *Store) AdjustmentByID(ctx context.Context, tenantID, id uint64) (AttendanceAdjustment, error) {
	var record AttendanceAdjustment
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AttendanceAdjustment{}, apperr.NotFound
	}
	if err != nil {
		return AttendanceAdjustment{}, errors.New("could not read attendance adjustment")
	}
	return record, nil
}

// AdjustmentByIDTx loads one correction request inside a caller transaction.
func (s *Store) AdjustmentByIDTx(tx *gorm.DB, tenantID, id uint64) (AttendanceAdjustment, error) {
	var record AttendanceAdjustment
	err := s.conn(tx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AttendanceAdjustment{}, apperr.NotFound
	}
	if err != nil {
		return AttendanceAdjustment{}, errors.New("could not read attendance adjustment")
	}
	return record, nil
}

// Adjustments lists correction requests filtered by status.
func (s *Store) Adjustments(ctx context.Context, tenantID uint64, status string, limit int) ([]AttendanceAdjustment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(status) != "" {
		query = query.Where("status = ?", status)
	}
	var records []AttendanceAdjustment
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list attendance adjustments")
	}
	return records, nil
}

// UpdateAdjustment applies a partial update to a correction request.
func (s *Store) UpdateAdjustment(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	return s.conn(tx).Model(&AttendanceAdjustment{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error
}

// CreatePunch inserts an attendance punch.
func (s *Store) CreatePunch(tx *gorm.DB, record Punch) error {
	return s.conn(tx).Create(&record).Error
}

// PunchByID loads one punch scoped to the tenant.
func (s *Store) PunchByID(ctx context.Context, tenantID, id uint64) (Punch, error) {
	var record Punch
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Punch{}, apperr.NotFound
	}
	if err != nil {
		return Punch{}, apperr.Internal
	}
	return record, nil
}

// PunchBySourceEvent loads one punch by its idempotent source event id.
func (s *Store) PunchBySourceEvent(ctx context.Context, tenantID uint64, sourceCode, sourceEventID string) (Punch, error) {
	return s.PunchBySourceEventTx(s.db.WithContext(ctx), tenantID, sourceCode, sourceEventID)
}

// PunchBySourceEventTx is PunchBySourceEvent bound to an existing transaction.
// Callers inside a business transaction must use it, because with a single
// pooled connection (embedded test database) a second connection would block.
func (s *Store) PunchBySourceEventTx(tx *gorm.DB, tenantID uint64, sourceCode, sourceEventID string) (Punch, error) {
	var record Punch
	err := s.conn(tx).
		Where("tenant_id = ? AND source_code = ? AND source_event_id = ?", tenantID, sourceCode, sourceEventID).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Punch{}, apperr.NotFound
	}
	if err != nil {
		return Punch{}, apperr.Internal
	}
	return record, nil
}

// CreateShift inserts a shift definition.
func (s *Store) CreateShift(tx *gorm.DB, record Shift) error {
	return s.conn(tx).Create(&record).Error
}

// ShiftByID loads one shift.
func (s *Store) ShiftByID(ctx context.Context, tenantID, id uint64) (Shift, error) {
	var record Shift
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Shift{}, apperr.NotFound
	}
	if err != nil {
		return Shift{}, errors.New("could not read shift")
	}
	return record, nil
}

// Shifts lists shift definitions filtered by status.
func (s *Store) Shifts(ctx context.Context, tenantID uint64, status string, limit int) ([]Shift, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(status) != "" {
		query = query.Where("status = ?", status)
	}
	var records []Shift
	if err := query.Order("code ASC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list shifts")
	}
	return records, nil
}

// UpsertSchedule inserts a schedule row, replacing the shift for an existing slot.
func (s *Store) UpsertSchedule(tx *gorm.DB, record ShiftSchedule) error {
	conn := s.conn(tx)
	var existing ShiftSchedule
	err := conn.Where("tenant_id = ? AND employment_id = ? AND work_date = ? AND schedule_slot = ?",
		record.TenantID, record.EmploymentID, record.WorkDate, record.ScheduleSlot).First(&existing).Error
	if err == nil {
		return conn.Model(&ShiftSchedule{}).Where("tenant_id = ? AND id = ?", existing.TenantID, existing.ID).
			Updates(map[string]any{"shift_id": record.ShiftID, "status": record.Status,
				"assigned_by_membership_id": record.AssignedByMembershipID}).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New("could not read shift schedule")
	}
	return conn.Create(&record).Error
}

// Schedules lists schedule rows for a date range.
func (s *Store) Schedules(ctx context.Context, tenantID, employmentID uint64, fromDate, toExclusive time.Time) ([]ShiftSchedule, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ? AND work_date >= ? AND work_date < ?", tenantID, fromDate, toExclusive)
	if employmentID != 0 {
		query = query.Where("employment_id = ?", employmentID)
	}
	var records []ShiftSchedule
	if err := query.Order("work_date ASC").Limit(2000).Find(&records).Error; err != nil {
		return nil, errors.New("could not list shift schedules")
	}
	return records, nil
}

// PunchesForRangeTx lists punches for an employment inside [from, to).
func (s *Store) PunchesForRangeTx(tx *gorm.DB, tenantID, employmentID uint64, from, to time.Time) ([]Punch, error) {
	var records []Punch
	if err := s.conn(tx).Where("tenant_id = ? AND employment_id = ? AND punched_at_utc >= ? AND punched_at_utc < ?",
		tenantID, employmentID, from, to).Order("punched_at_utc ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list punches")
	}
	return records, nil
}

// ScheduleForDayTx loads the primary schedule for one employment-day.
func (s *Store) ScheduleForDayTx(tx *gorm.DB, tenantID, employmentID uint64, workDate time.Time) (ShiftSchedule, bool, error) {
	var record ShiftSchedule
	err := s.conn(tx).Where("tenant_id = ? AND employment_id = ? AND work_date = ? AND schedule_slot = ?",
		tenantID, employmentID, workDate, ScheduleSlotPrimary).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ShiftSchedule{}, false, nil
	}
	if err != nil {
		return ShiftSchedule{}, false, errors.New("could not read shift schedule")
	}
	return record, true, nil
}

// ShiftForScheduleTx loads the shift referenced by a schedule.
func (s *Store) ShiftForScheduleTx(tx *gorm.DB, tenantID uint64, schedule ShiftSchedule, hasSchedule bool) (Shift, bool, error) {
	if !hasSchedule {
		return Shift{}, false, nil
	}
	var record Shift
	err := s.conn(tx).Where("tenant_id = ? AND id = ?", tenantID, schedule.ShiftID).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Shift{}, false, nil
	}
	if err != nil {
		return Shift{}, false, errors.New("could not read shift")
	}
	return record, true, nil
}

// NextCorrectionNoTx returns the next correction number for an employment-day.
// The aggregate is scanned as int64 because MAX over an empty set yields NULL
// (mapped to -1 here), which cannot be scanned into an unsigned type.
func (s *Store) NextCorrectionNoTx(tx *gorm.DB, tenantID, employmentID uint64, workDate time.Time) (uint32, error) {
	var latest int64 = -1
	if err := s.conn(tx).Model(&AttendanceDailyResult{}).
		Where("tenant_id = ? AND employment_id = ? AND work_date = ?", tenantID, employmentID, workDate).
		Select("COALESCE(MAX(correction_no), -1)").Scan(&latest).Error; err != nil {
		return 0, errors.New("could not read correction number")
	}
	if latest < 0 {
		return 0, nil
	}
	return uint32(latest) + 1, nil
}

// CreateDailyResult inserts a daily result.
func (s *Store) CreateDailyResult(tx *gorm.DB, record AttendanceDailyResult) error {
	return s.conn(tx).Create(&record).Error
}

// DailyResults lists daily results in [from, to), optionally for one employment.
func (s *Store) DailyResults(ctx context.Context, tenantID, employmentID uint64, from, to time.Time) ([]AttendanceDailyResult, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ? AND work_date >= ? AND work_date < ?", tenantID, from, to)
	if employmentID != 0 {
		query = query.Where("employment_id = ?", employmentID)
	}
	var records []AttendanceDailyResult
	if err := query.Order("work_date ASC, correction_no ASC").Limit(5000).Find(&records).Error; err != nil {
		return nil, errors.New("could not list daily results")
	}
	return records, nil
}

// OvertimeByRange lists overtime applications overlapping a month.
func (s *Store) OvertimeByRange(ctx context.Context, tenantID uint64, from, to time.Time) ([]OvertimeApplication, error) {
	var records []OvertimeApplication
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND starts_at_utc >= ? AND starts_at_utc < ?",
		tenantID, from, to).Find(&records).Error; err != nil {
		return nil, errors.New("could not list overtime applications")
	}
	return records, nil
}

// LeaveMinutesByRange sums approved leave minutes per employment inside a month.
func (s *Store) LeaveMinutesByRange(ctx context.Context, tenantID uint64, from, to time.Time) (map[uint64]uint32, error) {
	type row struct {
		EmploymentID uint64
		Minutes      int64
	}
	var rows []row
	if err := s.db.WithContext(ctx).Model(&LeaveApplication{}).
		Select("employment_id, COALESCE(SUM(requested_minutes), 0) AS minutes").
		Where("tenant_id = ? AND status = ? AND starts_at_utc >= ? AND starts_at_utc < ?", tenantID, LeaveApproved, from, to).
		Group("employment_id").Scan(&rows).Error; err != nil {
		return nil, errors.New("could not aggregate leave minutes")
	}
	result := make(map[uint64]uint32, len(rows))
	for _, item := range rows {
		result[item.EmploymentID] = uint32(item.Minutes)
	}
	return result, nil
}

// NextSummaryVersion returns the next source version for a monthly summary.
func (s *Store) NextSummaryVersion(ctx context.Context, tenantID, employmentID uint64, year, month int) (uint32, error) {
	var latest int64
	if err := s.db.WithContext(ctx).Model(&AttendanceMonthlySummary{}).
		Where("tenant_id = ? AND employment_id = ? AND year_no = ? AND month_no = ?", tenantID, employmentID, year, month).
		Select("COALESCE(MAX(source_version), 0)").Scan(&latest).Error; err != nil {
		return 0, errors.New("could not read summary version")
	}
	if latest < 0 {
		latest = 0
	}
	return uint32(latest) + 1, nil
}

// CreateMonthlySummary inserts a monthly summary.
func (s *Store) CreateMonthlySummary(ctx context.Context, record AttendanceMonthlySummary) error {
	if err := s.db.WithContext(ctx).Create(&record).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "SUMMARY_VERSION_CONFLICT", "Summary conflict", "月度汇总正在被其他请求处理，请稍后重试。")
		}
		return errors.New("could not create monthly summary")
	}
	return nil
}

// MonthlySummaries lists monthly summaries for a period.
func (s *Store) MonthlySummaries(ctx context.Context, tenantID uint64, year, month int) ([]AttendanceMonthlySummary, error) {
	var records []AttendanceMonthlySummary
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND year_no = ? AND month_no = ?", tenantID, year, month).
		Order("employment_id ASC, source_version DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list monthly summaries")
	}
	return records, nil
}

// isRetryableWriteError reports whether a write failed for a reason that a retry
// can resolve. Number allocation from an aggregate (MAX(...)+1) races with other
// writers: the loser either hits the unique index or, when both transactions hold
// locks, a deadlock or lock-wait timeout. All three are transient.
func isRetryableWriteError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{
		"duplicate entry",
		"unique constraint failed",
		"duplicate key",
		"deadlock",
		"lock wait timeout",
		"database is locked",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

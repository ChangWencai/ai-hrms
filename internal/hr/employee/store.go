package employee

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

// Store provides tenant-scoped employee persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds an employee store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("employee store requires a database and ID generator")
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

// ---------------------------------------------------------------- employees

// CreateEmployee inserts an employee.
func (s *Store) CreateEmployee(tx *gorm.DB, employee Employee) error {
	if err := s.conn(tx).Create(&employee).Error; err != nil {
		return errors.New("could not create employee")
	}
	return nil
}

// EmployeeByID loads an employee.
func (s *Store) EmployeeByID(ctx context.Context, tenantID, id uint64) (Employee, error) {
	var employee Employee
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Employee{}, apperr.NotFound
	}
	if err != nil {
		return Employee{}, errors.New("could not read employee")
	}
	return employee, nil
}

// EmployeeByIDTx loads an employee inside a caller-owned transaction so
// uncommitted rows created earlier in the same transaction are visible.
func (s *Store) EmployeeByIDTx(tx *gorm.DB, tenantID, id uint64) (Employee, error) {
	var employee Employee
	err := s.conn(tx).WithContext(context.Background()).
		Where("tenant_id = ? AND id = ?", tenantID, id).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Employee{}, apperr.NotFound
	}
	if err != nil {
		return Employee{}, errors.New("could not read employee")
	}
	return employee, nil
}

// EmployeesByIDs loads multiple employees.
func (s *Store) EmployeesByIDs(ctx context.Context, tenantID uint64, ids []uint64) (map[uint64]Employee, error) {
	result := map[uint64]Employee{}
	if len(ids) == 0 {
		return result, nil
	}
	var employees []Employee
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&employees).Error; err != nil {
		return nil, errors.New("could not read employees")
	}
	for _, employee := range employees {
		result[employee.ID] = employee
	}
	return result, nil
}

// UpdateEmployee updates editable employee fields and bumps the version.
func (s *Store) UpdateEmployee(tx *gorm.DB, tenantID, id uint64, updates map[string]any, expectedVersion uint64) error {
	current, err := s.EmployeeByID(context.Background(), tenantID, id)
	if err != nil {
		return err
	}
	if expectedVersion != 0 && current.Version != expectedVersion {
		return apperr.VersionConflict
	}
	updates["version"] = current.Version + 1
	// Guard the version inside the UPDATE so concurrent callers cannot both win
	// after passing the read-time check above.
	query := s.conn(tx).Model(&Employee{}).Where("tenant_id = ? AND id = ?", tenantID, id)
	if expectedVersion != 0 {
		query = query.Where("version = ?", expectedVersion)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return errors.New("could not update employee")
	}
	if result.RowsAffected == 0 {
		if expectedVersion != 0 {
			return apperr.VersionConflict
		}
		return apperr.NotFound
	}
	return nil
}

// EmployeeByWorkEmailHash finds an employee by the work email lookup hash.
func (s *Store) EmployeeByWorkEmailHash(ctx context.Context, tenantID uint64, hash []byte) (Employee, error) {
	var employee Employee
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND work_email_lookup_hash = ?", tenantID, hash).
		First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Employee{}, apperr.NotFound
	}
	if err != nil {
		return Employee{}, errors.New("could not read employee")
	}
	return employee, nil
}

// ---------------------------------------------------------------- private profiles

// UpsertPrivateProfile creates or updates the encrypted profile.
func (s *Store) UpsertPrivateProfile(tx *gorm.DB, profile PrivateProfile) error {
	conn := s.conn(tx)
	var existing PrivateProfile
	err := conn.Where("tenant_id = ? AND employee_id = ?", profile.TenantID, profile.EmployeeID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if profile.ID == 0 {
			id, idErr := s.nextID()
			if idErr != nil {
				return errors.New("could not allocate profile ID")
			}
			profile.ID = id
		}
		if createErr := conn.Create(&profile).Error; createErr != nil {
			return errors.New("could not create private profile")
		}
		return nil
	}
	if err != nil {
		return errors.New("could not read private profile")
	}
	if updateErr := conn.Model(&PrivateProfile{}).
		Where("tenant_id = ? AND id = ?", existing.TenantID, existing.ID).
		Updates(map[string]any{
			"phone_ciphertext":             profile.PhoneCiphertext,
			"phone_lookup_hash":            profile.PhoneLookupHash,
			"personal_email_ciphertext":    profile.PersonalEmailCiphertext,
			"personal_email_lookup_hash":   profile.PersonalEmailLookupHash,
			"national_id_ciphertext":       profile.NationalIDCiphertext,
			"national_id_lookup_hash":      profile.NationalIDLookupHash,
			"address_ciphertext":           profile.AddressCiphertext,
			"emergency_contact_ciphertext": profile.EmergencyContactCiphertext,
		}).Error; updateErr != nil {
		return errors.New("could not update private profile")
	}
	return nil
}

// PrivateProfile loads the encrypted profile.
func (s *Store) PrivateProfile(ctx context.Context, tenantID, employeeID uint64) (PrivateProfile, error) {
	var profile PrivateProfile
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employee_id = ?", tenantID, employeeID).
		First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PrivateProfile{}, apperr.NotFound
	}
	if err != nil {
		return PrivateProfile{}, errors.New("could not read private profile")
	}
	return profile, nil
}

// ---------------------------------------------------------------- employments

// CreateEmployment inserts an employment.
func (s *Store) CreateEmployment(tx *gorm.DB, employment Employment) error {
	if err := s.conn(tx).Create(&employment).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "EMPLOYMENT_NUMBER_EXISTS", "Employment number exists", "工号已存在。")
		}
		return errors.New("could not create employment")
	}
	return nil
}

// EmploymentByID loads an employment.
func (s *Store) EmploymentByID(ctx context.Context, tenantID, id uint64) (Employment, error) {
	var employment Employment
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&employment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Employment{}, apperr.NotFound
	}
	if err != nil {
		return Employment{}, errors.New("could not read employment")
	}
	return employment, nil
}

// LockEmployment loads an employment with a write lock.
func (s *Store) LockEmployment(tx *gorm.DB, tenantID, id uint64) (Employment, error) {
	var employment Employment
	err := s.conn(tx).Clauses(lockForUpdate(tx)).
		Where("tenant_id = ? AND id = ?", tenantID, id).First(&employment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Employment{}, apperr.NotFound
	}
	if err != nil {
		return Employment{}, errors.New("could not lock employment")
	}
	return employment, nil
}

// EmploymentsForEmployee lists an employee's employments.
func (s *Store) EmploymentsForEmployee(ctx context.Context, tenantID, employeeID uint64) ([]Employment, error) {
	var employments []Employment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employee_id = ?", tenantID, employeeID).
		Order("hired_on ASC, id ASC").Find(&employments).Error; err != nil {
		return nil, errors.New("could not list employments")
	}
	return employments, nil
}

// EmploymentIDsByTenant lists employment identifiers in a tenant, newest first.
func (s *Store) EmploymentIDsByTenant(ctx context.Context, tenantID uint64, limit int) ([]uint64, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	var ids []uint64
	if err := s.db.WithContext(ctx).Model(&Employment{}).
		Where("tenant_id = ?", tenantID).Order("id DESC").Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return nil, errors.New("could not list employments")
	}
	return ids, nil
}

// EmploymentsByIDs loads multiple employments.
func (s *Store) EmploymentsByIDs(ctx context.Context, tenantID uint64, ids []uint64) (map[uint64]Employment, error) {
	result := map[uint64]Employment{}
	if len(ids) == 0 {
		return result, nil
	}
	var employments []Employment
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&employments).Error; err != nil {
		return nil, errors.New("could not read employments")
	}
	for _, employment := range employments {
		result[employment.ID] = employment
	}
	return result, nil
}

// EmploymentsByEmployeeIDs lists employments for a set of employees.
func (s *Store) EmploymentsByEmployeeIDs(ctx context.Context, tenantID uint64, employeeIDs []uint64) ([]Employment, error) {
	if len(employeeIDs) == 0 {
		return nil, nil
	}
	var employments []Employment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employee_id IN ?", tenantID, employeeIDs).
		Order("employee_id ASC, hired_on ASC, id ASC").Find(&employments).Error; err != nil {
		return nil, errors.New("could not list employments")
	}
	return employments, nil
}

// UpdateEmployment updates employment fields.
func (s *Store) UpdateEmployment(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Employment{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update employment")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- job assignments

// CreateAssignment inserts a job assignment.
func (s *Store) CreateAssignment(tx *gorm.DB, assignment JobAssignment) error {
	if err := s.conn(tx).Create(&assignment).Error; err != nil {
		return errors.New("could not create job assignment")
	}
	return nil
}

// AssignmentsForEmployment lists assignments ordered by validity.
func (s *Store) AssignmentsForEmployment(ctx context.Context, tenantID, employmentID uint64) ([]JobAssignment, error) {
	return s.assignmentsForEmployment(s.db.WithContext(ctx), tenantID, employmentID)
}

// AssignmentsForEmploymentTx reads assignments through the caller's transaction.
func (s *Store) AssignmentsForEmploymentTx(tx *gorm.DB, tenantID, employmentID uint64) ([]JobAssignment, error) {
	return s.assignmentsForEmployment(tx, tenantID, employmentID)
}

func (s *Store) assignmentsForEmployment(db *gorm.DB, tenantID, employmentID uint64) ([]JobAssignment, error) {
	var assignments []JobAssignment
	if err := s.conn(db).
		Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).
		Order("valid_from ASC, id ASC").Find(&assignments).Error; err != nil {
		return nil, errors.New("could not list job assignments")
	}
	return assignments, nil
}

// AssignmentsForEmployments lists assignments for many employments.
func (s *Store) AssignmentsForEmployments(ctx context.Context, tenantID uint64, employmentIDs []uint64) (map[uint64][]JobAssignment, error) {
	result := map[uint64][]JobAssignment{}
	if len(employmentIDs) == 0 {
		return result, nil
	}
	var assignments []JobAssignment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id IN ?", tenantID, employmentIDs).
		Order("valid_from ASC, id ASC").Find(&assignments).Error; err != nil {
		return nil, errors.New("could not read job assignments")
	}
	for _, assignment := range assignments {
		result[assignment.EmploymentID] = append(result[assignment.EmploymentID], assignment)
	}
	return result, nil
}

// AssignmentByID loads a job assignment.
func (s *Store) AssignmentByID(ctx context.Context, tenantID, id uint64) (JobAssignment, error) {
	var assignment JobAssignment
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&assignment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return JobAssignment{}, apperr.NotFound
	}
	if err != nil {
		return JobAssignment{}, errors.New("could not read job assignment")
	}
	return assignment, nil
}

// OverlappingPrimaryAssignment finds an overlapping primary assignment.
func (s *Store) OverlappingPrimaryAssignment(ctx context.Context, tenantID, employmentID, excludeID uint64, from time.Time, to *time.Time) (JobAssignment, error) {
	query := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id = ? AND is_primary = ?", tenantID, employmentID, true)
	if excludeID != 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if to == nil {
		query = query.Where("(valid_to IS NULL OR valid_to > ?)", from)
	} else {
		query = query.Where("valid_from < ? AND (valid_to IS NULL OR valid_to > ?)", *to, from)
	}
	var assignment JobAssignment
	err := query.First(&assignment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return JobAssignment{}, apperr.NotFound
	}
	if err != nil {
		return JobAssignment{}, errors.New("could not read overlapping assignment")
	}
	return assignment, nil
}

// UpdateAssignmentFields updates editable assignment fields during case drafts.
func (s *Store) UpdateAssignmentFields(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	updates["version"] = gorm.Expr("version + 1")
	result := s.conn(tx).Model(&JobAssignment{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update job assignment")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// CloseAssignment ends an assignment's validity.
func (s *Store) CloseAssignment(tx *gorm.DB, tenantID, id uint64, validTo time.Time) error {
	result := s.conn(tx).Model(&JobAssignment{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]any{"valid_to": validTo, "version": gorm.Expr("version + 1")})
	if result.Error != nil {
		return errors.New("could not close job assignment")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// UpdateAssignmentManager sets the manager assignment reference.
func (s *Store) UpdateAssignmentManager(tx *gorm.DB, tenantID, id uint64, managerAssignmentID *uint64) error {
	result := s.conn(tx).Model(&JobAssignment{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]any{"manager_assignment_id": managerAssignmentID, "version": gorm.Expr("version + 1")})
	if result.Error != nil {
		return errors.New("could not update assignment manager")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// AssignmentsByDepartment lists current assignments in departments.
func (s *Store) AssignmentsByDepartment(ctx context.Context, tenantID uint64, departmentIDs []uint64, on time.Time) ([]JobAssignment, error) {
	var assignments []JobAssignment
	query := s.db.WithContext(ctx).
		Where("tenant_id = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)", tenantID, on, on)
	if len(departmentIDs) > 0 {
		query = query.Where("department_id IN ?", departmentIDs)
	}
	if err := query.Find(&assignments).Error; err != nil {
		return nil, errors.New("could not list department assignments")
	}
	return assignments, nil
}

// ---------------------------------------------------------------- employment events

// CreateEmploymentEvent appends a lifecycle event.
func (s *Store) CreateEmploymentEvent(tx *gorm.DB, event EmploymentEvent) error {
	if err := s.conn(tx).Create(&event).Error; err != nil {
		return errors.New("could not record employment event")
	}
	return nil
}

// EmploymentEvents lists lifecycle events of an employment.
func (s *Store) EmploymentEvents(ctx context.Context, tenantID, employmentID uint64) ([]EmploymentEvent, error) {
	var events []EmploymentEvent
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).
		Order("effective_on ASC, created_at ASC").Find(&events).Error; err != nil {
		return nil, errors.New("could not list employment events")
	}
	return events, nil
}

// ---------------------------------------------------------------- onboarding cases

// CreateOnboardingCase inserts a case.
func (s *Store) CreateOnboardingCase(tx *gorm.DB, caseRecord OnboardingCase) error {
	if err := s.conn(tx).Create(&caseRecord).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "ONBOARDING_CASE_EXISTS", "Onboarding case exists", "该用工关系已存在入职办理。")
		}
		return errors.New("could not create onboarding case")
	}
	return nil
}

// OnboardingCaseByID loads a case.
func (s *Store) OnboardingCaseByID(ctx context.Context, tenantID, id uint64) (OnboardingCase, error) {
	var caseRecord OnboardingCase
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&caseRecord).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return OnboardingCase{}, apperr.NotFound
	}
	if err != nil {
		return OnboardingCase{}, errors.New("could not read onboarding case")
	}
	return caseRecord, nil
}

// OnboardingCaseByEmployment loads the case bound to an employment.
func (s *Store) OnboardingCaseByEmployment(ctx context.Context, tenantID, employmentID uint64) (OnboardingCase, error) {
	var caseRecord OnboardingCase
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).First(&caseRecord).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return OnboardingCase{}, apperr.NotFound
	}
	if err != nil {
		return OnboardingCase{}, errors.New("could not read onboarding case")
	}
	return caseRecord, nil
}

// OnboardingCases lists cases filtered by status.
func (s *Store) OnboardingCases(ctx context.Context, tenantID uint64, status string, limit int) ([]OnboardingCase, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var cases []OnboardingCase
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&cases).Error; err != nil {
		return nil, errors.New("could not list onboarding cases")
	}
	return cases, nil
}

// UpdateOnboardingCase updates mutable case fields.
func (s *Store) UpdateOnboardingCase(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&OnboardingCase{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update onboarding case")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// CreateOnboardingTask inserts a checklist task.
func (s *Store) CreateOnboardingTask(tx *gorm.DB, task OnboardingTask) error {
	if err := s.conn(tx).Create(&task).Error; err != nil {
		return errors.New("could not create onboarding task")
	}
	return nil
}

// OnboardingTasks lists checklist tasks of a case.
func (s *Store) OnboardingTasks(ctx context.Context, tenantID, caseID uint64) ([]OnboardingTask, error) {
	var tasks []OnboardingTask
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND onboarding_case_id = ?", tenantID, caseID).
		Order("task_code ASC").Find(&tasks).Error; err != nil {
		return nil, errors.New("could not list onboarding tasks")
	}
	return tasks, nil
}

// ---------------------------------------------------------------- probation

// CreateProbationReview inserts a review.
func (s *Store) CreateProbationReview(tx *gorm.DB, review ProbationReview) error {
	if err := s.conn(tx).Create(&review).Error; err != nil {
		return errors.New("could not create probation review")
	}
	return nil
}

// ProbationReviewByID loads a review.
func (s *Store) ProbationReviewByID(ctx context.Context, tenantID, id uint64) (ProbationReview, error) {
	var review ProbationReview
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ProbationReview{}, apperr.NotFound
	}
	if err != nil {
		return ProbationReview{}, errors.New("could not read probation review")
	}
	return review, nil
}

// ProbationReviews lists reviews.
func (s *Store) ProbationReviews(ctx context.Context, tenantID uint64, status string, limit int) ([]ProbationReview, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var reviews []ProbationReview
	if err := query.Order("due_on ASC, id ASC").Limit(limit).Find(&reviews).Error; err != nil {
		return nil, errors.New("could not list probation reviews")
	}
	return reviews, nil
}

// UpdateProbationReview updates a review.
func (s *Store) UpdateProbationReview(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&ProbationReview{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update probation review")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- offboarding

// CreateOffboardingCase inserts an exit case.
func (s *Store) CreateOffboardingCase(tx *gorm.DB, caseRecord OffboardingCase) error {
	if err := s.conn(tx).Create(&caseRecord).Error; err != nil {
		return errors.New("could not create offboarding case")
	}
	return nil
}

// OffboardingCaseByID loads an exit case.
func (s *Store) OffboardingCaseByID(ctx context.Context, tenantID, id uint64) (OffboardingCase, error) {
	var caseRecord OffboardingCase
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&caseRecord).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return OffboardingCase{}, apperr.NotFound
	}
	if err != nil {
		return OffboardingCase{}, errors.New("could not read offboarding case")
	}
	return caseRecord, nil
}

// LockOffboardingCase loads an exit case for a transactional update.
func (s *Store) LockOffboardingCase(tx *gorm.DB, tenantID, id uint64) (OffboardingCase, error) {
	var caseRecord OffboardingCase
	err := s.conn(tx).Clauses(lockForUpdate(tx)).Where("tenant_id = ? AND id = ?", tenantID, id).First(&caseRecord).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return OffboardingCase{}, apperr.NotFound
	}
	if err != nil {
		return OffboardingCase{}, errors.New("could not lock offboarding case")
	}
	return caseRecord, nil
}

// OffboardingCases lists exit cases.
func (s *Store) OffboardingCases(ctx context.Context, tenantID uint64, status string, limit int) ([]OffboardingCase, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var cases []OffboardingCase
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&cases).Error; err != nil {
		return nil, errors.New("could not list offboarding cases")
	}
	return cases, nil
}

// UpdateOffboardingCase updates an exit case.
func (s *Store) UpdateOffboardingCase(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	updates["version"] = gorm.Expr("version + 1")
	result := s.conn(tx).Model(&OffboardingCase{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update offboarding case")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

var _ = time.Now

// CreateCertificateRequest inserts a certificate request.
func (s *Store) CreateCertificateRequest(tx *gorm.DB, record CertificateRequest) error {
	return s.conn(tx).Create(&record).Error
}

// CertificateRequestByID loads one certificate request.
func (s *Store) CertificateRequestByID(ctx context.Context, tenantID, id uint64) (CertificateRequest, error) {
	var record CertificateRequest
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CertificateRequest{}, apperr.NotFound
	}
	if err != nil {
		return CertificateRequest{}, errors.New("could not read certificate request")
	}
	return record, nil
}

// CertificateRequests lists certificate requests for the given employments.
func (s *Store) CertificateRequests(ctx context.Context, tenantID uint64, employmentIDs []uint64, status string, limit int) ([]CertificateRequest, error) {
	if len(employmentIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ? AND employment_id IN ?", tenantID, employmentIDs)
	if strings.TrimSpace(status) != "" {
		query = query.Where("status = ?", status)
	}
	var records []CertificateRequest
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list certificate requests")
	}
	return records, nil
}

// UpdateCertificateRequest applies a partial update to a certificate request.
func (s *Store) UpdateCertificateRequest(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	return s.conn(tx).Model(&CertificateRequest{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error
}

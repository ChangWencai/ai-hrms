package org

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// Store provides tenant-scoped organization persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds an organization store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("organization store requires a database and ID generator")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// NewID allocates an internal identifier.
func (s *Store) NewID() (uint64, error) { return s.nextID() }

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// ---------------------------------------------------------------- legal entities

// CreateLegalEntity inserts a legal entity.
func (s *Store) CreateLegalEntity(tx *gorm.DB, entity LegalEntity) error {
	if err := s.conn(tx).Create(&entity).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "LEGAL_ENTITY_CODE_EXISTS", "Legal entity code exists", "法人主体编码已存在。")
		}
		return errors.New("could not create legal entity")
	}
	return nil
}

// LegalEntityByID loads a legal entity.
func (s *Store) LegalEntityByID(ctx context.Context, tenantID, id uint64) (LegalEntity, error) {
	var entity LegalEntity
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&entity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return LegalEntity{}, apperr.NotFound
	}
	if err != nil {
		return LegalEntity{}, errors.New("could not read legal entity")
	}
	return entity, nil
}

// ListLegalEntities lists legal entities ordered by creation.
func (s *Store) ListLegalEntities(ctx context.Context, tenantID uint64) ([]LegalEntity, error) {
	var entities []LegalEntity
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("created_at ASC, id ASC").Find(&entities).Error; err != nil {
		return nil, errors.New("could not list legal entities")
	}
	return entities, nil
}

// UpdateLegalEntity updates the editable profile of a legal entity.
func (s *Store) UpdateLegalEntity(tx *gorm.DB, tenantID, id uint64, name, status, countryCode string) error {
	updates := map[string]any{}
	if strings.TrimSpace(name) != "" {
		updates["name"] = name
	}
	if status != "" {
		updates["status"] = status
	}
	if countryCode != "" {
		updates["country_code"] = countryCode
	}
	if len(updates) == 0 {
		return nil
	}
	result := s.conn(tx).Model(&LegalEntity{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update legal entity")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- departments

// CreateDepartment inserts a department.
func (s *Store) CreateDepartment(tx *gorm.DB, department Department) error {
	if err := s.conn(tx).Create(&department).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "DEPARTMENT_CODE_EXISTS", "Department code exists", "部门编码已存在。")
		}
		return errors.New("could not create department")
	}
	return nil
}

// DepartmentByID loads a department.
func (s *Store) DepartmentByID(ctx context.Context, tenantID, id uint64) (Department, error) {
	var department Department
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&department).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Department{}, apperr.NotFound
	}
	if err != nil {
		return Department{}, errors.New("could not read department")
	}
	return department, nil
}

// DepartmentsForTenant lists all departments of a tenant.
func (s *Store) DepartmentsForTenant(ctx context.Context, tenantID uint64) ([]Department, error) {
	var departments []Department
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("sort_order ASC, created_at ASC, id ASC").
		Find(&departments).Error; err != nil {
		return nil, errors.New("could not list departments")
	}
	return departments, nil
}

// UpdateDepartment applies mutable department fields and bumps the version.
func (s *Store) UpdateDepartment(tx *gorm.DB, tenantID, id uint64, updates map[string]any, expectedVersion uint64) error {
	conn := s.conn(tx)
	current, err := s.DepartmentByID(context.Background(), tenantID, id)
	if err != nil {
		return err
	}
	if expectedVersion != 0 && current.Version != expectedVersion {
		return apperr.VersionConflict
	}
	updates["version"] = current.Version + 1
	// The version guard must be part of the UPDATE itself: validating the version
	// with a separate read lets concurrent requests pass the check and both win.
	query := conn.Model(&Department{}).Where("tenant_id = ? AND id = ?", tenantID, id)
	if expectedVersion != 0 {
		query = query.Where("version = ?", expectedVersion)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return errors.New("could not update department")
	}
	if result.RowsAffected == 0 {
		if expectedVersion != 0 {
			return apperr.VersionConflict
		}
		return apperr.NotFound
	}
	return nil
}

// DepartmentChildren returns direct children of a department.
func (s *Store) DepartmentChildren(ctx context.Context, tenantID uint64, parentID *uint64) ([]Department, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if parentID == nil {
		query = query.Where("parent_id IS NULL")
	} else {
		query = query.Where("parent_id = ?", *parentID)
	}
	var departments []Department
	if err := query.Order("sort_order ASC, id ASC").Find(&departments).Error; err != nil {
		return nil, errors.New("could not list department children")
	}
	return departments, nil
}

// ---------------------------------------------------------------- job levels

// CreateJobLevel inserts a job level.
func (s *Store) CreateJobLevel(tx *gorm.DB, level JobLevel) error {
	if err := s.conn(tx).Create(&level).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "JOB_LEVEL_CODE_EXISTS", "Job level code exists", "职级编码已存在。")
		}
		return errors.New("could not create job level")
	}
	return nil
}

// JobLevelByID loads a job level.
func (s *Store) JobLevelByID(ctx context.Context, tenantID, id uint64) (JobLevel, error) {
	var level JobLevel
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&level).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return JobLevel{}, apperr.NotFound
	}
	if err != nil {
		return JobLevel{}, errors.New("could not read job level")
	}
	return level, nil
}

// ListJobLevels lists job levels ordered by rank.
func (s *Store) ListJobLevels(ctx context.Context, tenantID uint64) ([]JobLevel, error) {
	var levels []JobLevel
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("rank_order ASC, code ASC").Find(&levels).Error; err != nil {
		return nil, errors.New("could not list job levels")
	}
	return levels, nil
}

// UpdateJobLevel updates a job level.
func (s *Store) UpdateJobLevel(tx *gorm.DB, tenantID, id uint64, name string, rankOrder *int, status string) error {
	updates := map[string]any{}
	if strings.TrimSpace(name) != "" {
		updates["name"] = name
	}
	if rankOrder != nil {
		updates["rank_order"] = *rankOrder
	}
	if status != "" {
		updates["status"] = status
	}
	if len(updates) == 0 {
		return nil
	}
	result := s.conn(tx).Model(&JobLevel{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update job level")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- positions

// CreatePosition inserts a position.
func (s *Store) CreatePosition(tx *gorm.DB, position Position) error {
	if err := s.conn(tx).Create(&position).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "POSITION_CODE_EXISTS", "Position code exists", "岗位编码已存在。")
		}
		return errors.New("could not create position")
	}
	return nil
}

// PositionByID loads a position.
func (s *Store) PositionByID(ctx context.Context, tenantID, id uint64) (Position, error) {
	var position Position
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&position).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Position{}, apperr.NotFound
	}
	if err != nil {
		return Position{}, errors.New("could not read position")
	}
	return position, nil
}

// ListPositions lists positions with optional filters.
func (s *Store) ListPositions(ctx context.Context, tenantID uint64, departmentID *uint64, status string) ([]Position, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if departmentID != nil {
		query = query.Where("department_id = ?", *departmentID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var positions []Position
	if err := query.Order("code ASC").Find(&positions).Error; err != nil {
		return nil, errors.New("could not list positions")
	}
	return positions, nil
}

// UpdatePosition applies mutable position fields and bumps the version.
func (s *Store) UpdatePosition(tx *gorm.DB, tenantID, id uint64, updates map[string]any, expectedVersion uint64) error {
	current, err := s.PositionByID(context.Background(), tenantID, id)
	if err != nil {
		return err
	}
	if expectedVersion != 0 && current.Version != expectedVersion {
		return apperr.VersionConflict
	}
	updates["version"] = current.Version + 1
	// Guard the version inside the UPDATE so concurrent callers cannot both win
	// after passing the read-time check above.
	query := s.conn(tx).Model(&Position{}).Where("tenant_id = ? AND id = ?", tenantID, id)
	if expectedVersion != 0 {
		query = query.Where("version = ?", expectedVersion)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return errors.New("could not update position")
	}
	if result.RowsAffected == 0 {
		if expectedVersion != 0 {
			return apperr.VersionConflict
		}
		return apperr.NotFound
	}
	return nil
}

// CountPositionsInDepartment counts active positions bound to a department.
func (s *Store) CountPositionsInDepartment(ctx context.Context, tenantID, departmentID uint64) (int64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Position{}).
		Where("tenant_id = ? AND department_id = ? AND status = ?", tenantID, departmentID, StatusActive).
		Count(&count).Error; err != nil {
		return 0, errors.New("could not count department positions")
	}
	return count, nil
}

var _ = time.Now

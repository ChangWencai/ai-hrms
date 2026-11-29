package org

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

var codePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$")

// Options configures the organization service.
type Options struct {
	Store *Store
	Audit *audit.Store
}

// Service implements organization use cases.
type Service struct {
	store *Store
	audit *audit.Store
}

// NewService builds the organization service.
func NewService(options Options) (*Service, error) {
	if options.Store == nil {
		return nil, errors.New("organization store is required")
	}
	return &Service{store: options.Store, audit: options.Audit}, nil
}

// Store exposes the organization store to sibling domains.
func (s *Service) Store() *Store { return s.store }

// DepartmentView is the public representation of a department.
type DepartmentView struct {
	ID        string   `json:"id"`
	ParentID  string   `json:"parentId,omitempty"`
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	SortOrder int      `json:"sortOrder"`
	Status    string   `json:"status"`
	ValidFrom string   `json:"validFrom"`
	ValidTo   string   `json:"validTo,omitempty"`
	Version   uint64   `json:"version"`
	Path      []string `json:"path"`
}

// PositionView is the public representation of a position.
type PositionView struct {
	ID                string `json:"id"`
	Code              string `json:"code"`
	Title             string `json:"title"`
	Description       string `json:"description,omitempty"`
	DepartmentID      string `json:"departmentId,omitempty"`
	DefaultJobLevelID string `json:"defaultJobLevelId,omitempty"`
	Status            string `json:"status"`
	Version           uint64 `json:"version"`
}

// JobLevelView is the public representation of a job level.
type JobLevelView struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	RankOrder int    `json:"rankOrder"`
	Status    string `json:"status"`
}

// LegalEntityView is the public representation of a legal entity.
type LegalEntityView struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	CountryCode string `json:"countryCode"`
	Status      string `json:"status"`
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

// ---------------------------------------------------------------- legal entities

// ListLegalEntities lists tenant legal entities.
func (s *Service) ListLegalEntities(ctx context.Context) ([]LegalEntityView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	return s.ListLegalEntitiesForTenant(ctx, actor.TenantID)
}

// ListLegalEntitiesForTenant resolves legal entities for an internal tenant operation.
func (s *Service) ListLegalEntitiesForTenant(ctx context.Context, tenantID uint64) ([]LegalEntityView, error) {
	entities, err := s.store.ListLegalEntities(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	result := make([]LegalEntityView, 0, len(entities))
	for _, entity := range entities {
		result = append(result, legalEntityView(entity))
	}
	return result, nil
}

func legalEntityView(entity LegalEntity) LegalEntityView {
	return LegalEntityView{
		ID:          ids.Encode(ids.LegalEntity, entity.ID),
		Code:        entity.Code,
		Name:        entity.Name,
		CountryCode: entity.CountryCode,
		Status:      entity.Status,
	}
}

// CreateLegalEntityInput creates a legal entity.
type CreateLegalEntityInput struct {
	Code        string
	Name        string
	CountryCode string
}

// CreateLegalEntity creates a tenant legal entity.
func (s *Service) CreateLegalEntity(ctx context.Context, input CreateLegalEntityInput) (LegalEntityView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LegalEntityView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if !codePattern.MatchString(code) {
		return LegalEntityView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "编码需以字母或数字开头，仅含字母、数字、下划线和短横线。"})
	}
	if len([]rune(name)) < 2 || len([]rune(name)) > 255 {
		return LegalEntityView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "LENGTH", Message: "法人主体名称长度需在 2 到 255 个字符之间。"})
	}
	country := strings.TrimSpace(input.CountryCode)
	if country == "" {
		country = "CN"
	}
	if len(country) != 2 {
		return LegalEntityView{}, apperr.Validation(apperr.FieldError{Field: "countryCode", Code: "INVALID_COUNTRY", Message: "国家/地区代码需为两位字母。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return LegalEntityView{}, apperr.Internal
	}
	entity := LegalEntity{TenantID: actor.TenantID, ID: id, Code: code, Name: name, CountryCode: country, Status: StatusActive}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateLegalEntity(tx, entity); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "org.legal_entity.create", "legal_entity", id)
	})
	if err != nil {
		return LegalEntityView{}, apperr.From(err)
	}
	return legalEntityView(entity), nil
}

// UpdateLegalEntityInput updates a legal entity profile.
type UpdateLegalEntityInput struct {
	Name        string
	Status      string
	CountryCode string
}

// UpdateLegalEntity updates a legal entity profile.
func (s *Service) UpdateLegalEntity(ctx context.Context, entityID uint64, input UpdateLegalEntityInput) (LegalEntityView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LegalEntityView{}, err
	}
	if status := input.Status; status != "" && !validStatus(status) {
		return LegalEntityView{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_STATUS", Message: "状态仅支持 active、inactive 或 archived。"})
	}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateLegalEntity(tx, actor.TenantID, entityID, strings.TrimSpace(input.Name), input.Status, strings.TrimSpace(input.CountryCode)); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "org.legal_entity.update", "legal_entity", entityID)
	})
	if err != nil {
		return LegalEntityView{}, apperr.From(err)
	}
	entity, err := s.store.LegalEntityByID(ctx, actor.TenantID, entityID)
	if err != nil {
		return LegalEntityView{}, err
	}
	return legalEntityView(entity), nil
}

// Department loads a department for sibling domains.
func (s *Service) Department(ctx context.Context, tenantID, id uint64) (Department, error) {
	return s.store.DepartmentByID(ctx, tenantID, id)
}

// Position loads a position for sibling domains.
func (s *Service) Position(ctx context.Context, tenantID, id uint64) (Position, error) {
	return s.store.PositionByID(ctx, tenantID, id)
}

// JobLevel loads a job level for sibling domains.
func (s *Service) JobLevel(ctx context.Context, tenantID, id uint64) (JobLevel, error) {
	return s.store.JobLevelByID(ctx, tenantID, id)
}

// LegalEntity loads a legal entity for sibling domains.
func (s *Service) LegalEntity(ctx context.Context, tenantID, id uint64) (LegalEntity, error) {
	return s.store.LegalEntityByID(ctx, tenantID, id)
}

// ---------------------------------------------------------------- departments

// ListDepartments returns the department tree as a flat list with paths.
func (s *Service) ListDepartments(ctx context.Context) ([]DepartmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	departments, err := s.store.DepartmentsForTenant(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	byID := make(map[uint64]Department, len(departments))
	for _, department := range departments {
		byID[department.ID] = department
	}
	result := make([]DepartmentView, 0, len(departments))
	for _, department := range departments {
		result = append(result, departmentView(department, byID))
	}
	return result, nil
}

func departmentView(department Department, byID map[uint64]Department) DepartmentView {
	view := DepartmentView{
		ID:        ids.Encode(ids.Department, department.ID),
		Code:      department.Code,
		Name:      department.Name,
		SortOrder: department.SortOrder,
		Status:    department.Status,
		ValidFrom: department.ValidFrom.Format("2006-01-02"),
		Version:   department.Version,
		Path:      []string{department.Name},
	}
	if department.ParentID != nil {
		view.ParentID = ids.Encode(ids.Department, *department.ParentID)
	}
	// Build the ancestor path without trusting client input.
	path := []string{}
	seen := map[uint64]struct{}{department.ID: {}}
	current := department.ParentID
	for current != nil {
		parent, ok := byID[*current]
		if !ok {
			break
		}
		path = append([]string{parent.Name}, path...)
		if _, duplicate := seen[parent.ID]; duplicate {
			break
		}
		seen[parent.ID] = struct{}{}
		current = parent.ParentID
	}
	view.Path = append(append([]string{}, path...), department.Name)
	if department.ValidTo != nil {
		view.ValidTo = department.ValidTo.Format("2006-01-02")
	}
	return view
}

// CreateDepartmentInput creates a department.
type CreateDepartmentInput struct {
	ParentID  uint64
	Code      string
	Name      string
	SortOrder *int
	ValidFrom string
}

// CreateDepartment creates a department node.
func (s *Service) CreateDepartment(ctx context.Context, input CreateDepartmentInput) (DepartmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DepartmentView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if !codePattern.MatchString(code) {
		return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "部门编码格式不正确。"})
	}
	if len([]rune(name)) < 1 || len([]rune(name)) > 128 {
		return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "LENGTH", Message: "部门名称长度需在 1 到 128 个字符之间。"})
	}
	validFrom := time.Now().UTC()
	if strings.TrimSpace(input.ValidFrom) != "" {
		parsed, parseErr := time.Parse("2006-01-02", strings.TrimSpace(input.ValidFrom))
		if parseErr != nil {
			return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "INVALID_DATE", Message: "生效日期需为 YYYY-MM-DD。"})
		}
		validFrom = parsed.UTC()
	}
	if input.ParentID != 0 {
		parent, parentErr := s.store.DepartmentByID(ctx, actor.TenantID, input.ParentID)
		if parentErr != nil {
			return DepartmentView{}, parentErr
		}
		if parent.Status != StatusActive {
			return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "parentId", Code: "PARENT_INACTIVE", Message: "上级部门已停用。"})
		}
	}
	id, err := s.store.NewID()
	if err != nil {
		return DepartmentView{}, apperr.Internal
	}
	sortOrder := 0
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	department := Department{
		TenantID:  actor.TenantID,
		ID:        id,
		Code:      code,
		Name:      name,
		SortOrder: sortOrder,
		Status:    StatusActive,
		ValidFrom: validFrom,
		Version:   1,
	}
	if input.ParentID != 0 {
		parentID := input.ParentID
		department.ParentID = &parentID
	}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateDepartment(tx, department); createErr != nil {
			if store.IsDuplicate(createErr) {
				// Concurrent creation with the same code: report a conflict rather than
				// leaking a unique-constraint error as a server failure.
				return apperr.New(409, "DEPARTMENT_CODE_EXISTS", "Department exists", "部门编码已存在。")
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "org.department.create", "department", id)
	})
	if err != nil {
		return DepartmentView{}, apperr.From(err)
	}
	byID := map[uint64]Department{department.ID: department}
	if department.ParentID != nil {
		parent, parentErr := s.store.DepartmentByID(ctx, actor.TenantID, *department.ParentID)
		if parentErr == nil {
			byID[parent.ID] = parent
		}
	}
	return departmentView(department, byID), nil
}

// UpdateDepartmentInput updates a department.
type UpdateDepartmentInput struct {
	Name            string
	ParentID        *uint64
	ParentIDSet     bool
	SortOrder       *int
	Status          string
	ExpectedVersion uint64
}

// UpdateDepartment updates a department and enforces acyclic parents.
func (s *Service) UpdateDepartment(ctx context.Context, departmentID uint64, input UpdateDepartmentInput) (DepartmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DepartmentView{}, err
	}
	current, err := s.store.DepartmentByID(ctx, actor.TenantID, departmentID)
	if err != nil {
		return DepartmentView{}, err
	}
	updates := map[string]any{}
	if strings.TrimSpace(input.Name) != "" {
		updates["name"] = strings.TrimSpace(input.Name)
	}
	if input.SortOrder != nil {
		updates["sort_order"] = *input.SortOrder
	}
	if input.Status != "" {
		if !validStatus(input.Status) {
			return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_STATUS", Message: "状态仅支持 active、inactive 或 archived。"})
		}
		updates["status"] = input.Status
	}
	if input.ParentIDSet {
		if input.ParentID != nil {
			if *input.ParentID == departmentID {
				return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "parentId", Code: "SELF_PARENT", Message: "部门不能作为自己的上级。"})
			}
			if _, parentErr := s.store.DepartmentByID(ctx, actor.TenantID, *input.ParentID); parentErr != nil {
				return DepartmentView{}, parentErr
			}
			if cycleErr := s.detectCycle(ctx, actor.TenantID, departmentID, *input.ParentID); cycleErr != nil {
				return DepartmentView{}, cycleErr
			}
			updates["parent_id"] = *input.ParentID
		} else {
			updates["parent_id"] = nil
		}
	}
	if len(updates) == 0 {
		return DepartmentView{}, apperr.Validation(apperr.FieldError{Field: "body", Code: "NO_CHANGES", Message: "没有可更新的字段。"})
	}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateDepartment(tx, actor.TenantID, departmentID, updates, input.ExpectedVersion); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "org.department.update", "department", departmentID)
	})
	if err != nil {
		return DepartmentView{}, apperr.From(err)
	}
	if current.ID == 0 {
		return DepartmentView{}, apperr.NotFound
	}
	departments, err := s.store.DepartmentsForTenant(ctx, actor.TenantID)
	if err != nil {
		return DepartmentView{}, err
	}
	byID := make(map[uint64]Department, len(departments))
	for _, department := range departments {
		byID[department.ID] = department
	}
	return departmentView(byID[departmentID], byID), nil
}

func (s *Service) detectCycle(ctx context.Context, tenantID, departmentID, newParentID uint64) error {
	current := newParentID
	for steps := 0; steps < 256; steps++ {
		if current == departmentID {
			return apperr.Validation(apperr.FieldError{Field: "parentId", Code: "DEPARTMENT_CYCLE", Message: "部门层级不能形成循环。"})
		}
		parent, err := s.store.DepartmentByID(ctx, tenantID, current)
		if err != nil {
			// A missing ancestor ends the chain; the parent itself was validated.
			return nil
		}
		if parent.ParentID == nil {
			return nil
		}
		current = *parent.ParentID
	}
	return apperr.Validation(apperr.FieldError{Field: "parentId", Code: "DEPARTMENT_CYCLE", Message: "部门层级过深。"})
}

// DescendantDepartmentIDs returns a department and all of its descendants.
func (s *Service) DescendantDepartmentIDs(ctx context.Context, rootID uint64) ([]uint64, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	return s.DescendantDepartmentIDsForTenant(ctx, actor.TenantID, rootID)
}

// DescendantDepartmentIDsForTenant resolves descendants for an explicit tenant.
func (s *Service) DescendantDepartmentIDsForTenant(ctx context.Context, tenantID, rootID uint64) ([]uint64, error) {
	departments, err := s.store.DepartmentsForTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	children := map[uint64][]uint64{}
	for _, department := range departments {
		if department.ParentID != nil {
			children[*department.ParentID] = append(children[*department.ParentID], department.ID)
		}
	}
	result := []uint64{}
	queue := []uint64{rootID}
	seen := map[uint64]struct{}{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if _, duplicate := seen[current]; duplicate {
			continue
		}
		seen[current] = struct{}{}
		result = append(result, current)
		queue = append(queue, children[current]...)
	}
	return result, nil
}

// ---------------------------------------------------------------- job levels

// ListJobLevels lists tenant job levels.
func (s *Service) ListJobLevels(ctx context.Context) ([]JobLevelView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	levels, err := s.store.ListJobLevels(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	result := make([]JobLevelView, 0, len(levels))
	for _, level := range levels {
		result = append(result, JobLevelView{
			ID:        ids.Encode(ids.JobLevel, level.ID),
			Code:      level.Code,
			Name:      level.Name,
			RankOrder: level.RankOrder,
			Status:    level.Status,
		})
	}
	return result, nil
}

// CreateJobLevelInput creates a job level.
type CreateJobLevelInput struct {
	Code      string
	Name      string
	RankOrder *int
}

// CreateJobLevel creates a job level.
func (s *Service) CreateJobLevel(ctx context.Context, input CreateJobLevelInput) (JobLevelView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return JobLevelView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if !codePattern.MatchString(code) {
		return JobLevelView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "职级编码格式不正确。"})
	}
	if len([]rune(name)) == 0 || len([]rune(name)) > 128 {
		return JobLevelView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "LENGTH", Message: "职级名称长度需在 1 到 128 个字符之间。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return JobLevelView{}, apperr.Internal
	}
	rankOrder := 0
	if input.RankOrder != nil {
		rankOrder = *input.RankOrder
	}
	level := JobLevel{TenantID: actor.TenantID, ID: id, Code: code, Name: name, RankOrder: rankOrder, Status: StatusActive}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateJobLevel(tx, level); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "org.job_level.create", "job_level", id)
	})
	if err != nil {
		return JobLevelView{}, apperr.From(err)
	}
	return JobLevelView{ID: ids.Encode(ids.JobLevel, id), Code: code, Name: name, RankOrder: rankOrder, Status: StatusActive}, nil
}

// UpdateJobLevelInput updates a job level.
type UpdateJobLevelInput struct {
	Name      string
	RankOrder *int
	Status    string
}

// UpdateJobLevel updates a job level.
func (s *Service) UpdateJobLevel(ctx context.Context, levelID uint64, input UpdateJobLevelInput) (JobLevelView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return JobLevelView{}, err
	}
	if input.Status != "" && !validStatus(input.Status) {
		return JobLevelView{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_STATUS", Message: "状态仅支持 active、inactive 或 archived。"})
	}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateJobLevel(tx, actor.TenantID, levelID, strings.TrimSpace(input.Name), input.RankOrder, input.Status); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "org.job_level.update", "job_level", levelID)
	})
	if err != nil {
		return JobLevelView{}, apperr.From(err)
	}
	level, err := s.store.JobLevelByID(ctx, actor.TenantID, levelID)
	if err != nil {
		return JobLevelView{}, err
	}
	return JobLevelView{ID: ids.Encode(ids.JobLevel, level.ID), Code: level.Code, Name: level.Name, RankOrder: level.RankOrder, Status: level.Status}, nil
}

// ---------------------------------------------------------------- positions

// ListPositions lists tenant positions.
func (s *Service) ListPositions(ctx context.Context, departmentID *uint64, status string) ([]PositionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	positions, err := s.store.ListPositions(ctx, actor.TenantID, departmentID, status)
	if err != nil {
		return nil, err
	}
	result := make([]PositionView, 0, len(positions))
	for _, position := range positions {
		result = append(result, positionView(position))
	}
	return result, nil
}

func positionView(position Position) PositionView {
	view := PositionView{
		ID:      ids.Encode(ids.Position, position.ID),
		Code:    position.Code,
		Title:   position.Title,
		Status:  position.Status,
		Version: position.Version,
	}
	if position.DepartmentID != nil {
		view.DepartmentID = ids.Encode(ids.Department, *position.DepartmentID)
	}
	if position.DefaultJobLevelID != nil {
		view.DefaultJobLevelID = ids.Encode(ids.JobLevel, *position.DefaultJobLevelID)
	}
	if position.Description != nil {
		view.Description = *position.Description
	}
	return view
}

// CreatePositionInput creates a position.
type CreatePositionInput struct {
	Code              string
	Title             string
	Description       string
	DepartmentID      uint64
	DefaultJobLevelID uint64
}

// CreatePosition creates a catalog position.
func (s *Service) CreatePosition(ctx context.Context, input CreatePositionInput) (PositionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PositionView{}, err
	}
	code := strings.TrimSpace(input.Code)
	title := strings.TrimSpace(input.Title)
	if !codePattern.MatchString(code) {
		return PositionView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "岗位编码格式不正确。"})
	}
	if len([]rune(title)) == 0 || len([]rune(title)) > 128 {
		return PositionView{}, apperr.Validation(apperr.FieldError{Field: "title", Code: "LENGTH", Message: "岗位名称长度需在 1 到 128 个字符之间。"})
	}
	if input.DepartmentID != 0 {
		if _, departmentErr := s.store.DepartmentByID(ctx, actor.TenantID, input.DepartmentID); departmentErr != nil {
			return PositionView{}, departmentErr
		}
	}
	if input.DefaultJobLevelID != 0 {
		if _, levelErr := s.store.JobLevelByID(ctx, actor.TenantID, input.DefaultJobLevelID); levelErr != nil {
			return PositionView{}, levelErr
		}
	}
	id, err := s.store.NewID()
	if err != nil {
		return PositionView{}, apperr.Internal
	}
	position := Position{TenantID: actor.TenantID, ID: id, Code: code, Title: title, Status: StatusActive, Version: 1}
	if input.Description != "" {
		description := strings.TrimSpace(input.Description)
		position.Description = &description
	}
	if input.DepartmentID != 0 {
		departmentID := input.DepartmentID
		position.DepartmentID = &departmentID
	}
	if input.DefaultJobLevelID != 0 {
		levelID := input.DefaultJobLevelID
		position.DefaultJobLevelID = &levelID
	}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreatePosition(tx, position); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "org.position.create", "position", id)
	})
	if err != nil {
		return PositionView{}, apperr.From(err)
	}
	return positionView(position), nil
}

// UpdatePositionInput updates a position.
type UpdatePositionInput struct {
	Title             string
	Description       *string
	DepartmentID      *uint64
	DepartmentIDSet   bool
	DefaultJobLevelID *uint64
	JobLevelIDSet     bool
	Status            string
	ExpectedVersion   uint64
}

// UpdatePosition updates a catalog position.
func (s *Service) UpdatePosition(ctx context.Context, positionID uint64, input UpdatePositionInput) (PositionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PositionView{}, err
	}
	if _, err := s.store.PositionByID(ctx, actor.TenantID, positionID); err != nil {
		return PositionView{}, err
	}
	updates := map[string]any{}
	if strings.TrimSpace(input.Title) != "" {
		updates["title"] = strings.TrimSpace(input.Title)
	}
	if input.Description != nil {
		updates["description"] = strings.TrimSpace(*input.Description)
	}
	if input.Status != "" {
		if !validStatus(input.Status) {
			return PositionView{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_STATUS", Message: "状态仅支持 active、inactive 或 archived。"})
		}
		updates["status"] = input.Status
	}
	if input.DepartmentIDSet {
		if input.DepartmentID != nil {
			if _, departmentErr := s.store.DepartmentByID(ctx, actor.TenantID, *input.DepartmentID); departmentErr != nil {
				return PositionView{}, departmentErr
			}
			updates["department_id"] = *input.DepartmentID
		} else {
			updates["department_id"] = nil
		}
	}
	if input.JobLevelIDSet {
		if input.DefaultJobLevelID != nil {
			if _, levelErr := s.store.JobLevelByID(ctx, actor.TenantID, *input.DefaultJobLevelID); levelErr != nil {
				return PositionView{}, levelErr
			}
			updates["default_job_level_id"] = *input.DefaultJobLevelID
		} else {
			updates["default_job_level_id"] = nil
		}
	}
	if len(updates) == 0 {
		return PositionView{}, apperr.Validation(apperr.FieldError{Field: "body", Code: "NO_CHANGES", Message: "没有可更新的字段。"})
	}
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdatePosition(tx, actor.TenantID, positionID, updates, input.ExpectedVersion); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "org.position.update", "position", positionID)
	})
	if err != nil {
		return PositionView{}, apperr.From(err)
	}
	position, err := s.store.PositionByID(ctx, actor.TenantID, positionID)
	if err != nil {
		return PositionView{}, err
	}
	return positionView(position), nil
}

// ---------------------------------------------------------------- provisioning

// ProvisionTenant creates the default legal entity for a new tenant.
func (s *Service) ProvisionTenant(ctx context.Context, tx *gorm.DB, bootstrap iam.TenantBootstrap) error {
	id, err := s.store.NewID()
	if err != nil {
		return err
	}
	entity := LegalEntity{
		TenantID:    bootstrap.TenantID,
		ID:          id,
		Code:        "LEGAL-01",
		Name:        bootstrap.TenantName,
		CountryCode: "CN",
		Status:      StatusActive,
	}
	return s.store.CreateLegalEntity(tx, entity)
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

func validStatus(status string) bool {
	switch status {
	case StatusActive, StatusInactive, StatusArchived:
		return true
	default:
		return false
	}
}

// SortedDepartmentIDs returns sorted ids for stable responses.
func SortedDepartmentIDs(values []uint64) []uint64 {
	sorted := append([]uint64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted
}

var _ = fmt.Sprintf

// DepartmentDetail returns one department with its parent reference.
func (s *Service) DepartmentDetail(ctx context.Context, departmentID uint64) (DepartmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DepartmentView{}, err
	}
	department, err := s.store.DepartmentByID(ctx, actor.TenantID, departmentID)
	if err != nil {
		return DepartmentView{}, apperr.From(err)
	}
	byID := map[uint64]Department{department.ID: department}
	if department.ParentID != nil {
		if parent, parentErr := s.store.DepartmentByID(ctx, actor.TenantID, *department.ParentID); parentErr == nil {
			byID[parent.ID] = parent
		}
	}
	return departmentView(department, byID), nil
}

// PositionDetail returns one position.
func (s *Service) PositionDetail(ctx context.Context, positionID uint64) (PositionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PositionView{}, err
	}
	position, err := s.store.PositionByID(ctx, actor.TenantID, positionID)
	if err != nil {
		return PositionView{}, apperr.From(err)
	}
	return positionView(position), nil
}

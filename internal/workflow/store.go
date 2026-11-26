package workflow

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// Store provides tenant-scoped workflow persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a workflow store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("workflow store requires a database and ID generator")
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

// CreateDefinition inserts a definition.
func (s *Store) CreateDefinition(tx *gorm.DB, definition Definition) error {
	if err := s.conn(tx).Create(&definition).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "WORKFLOW_DEFINITION_EXISTS", "Workflow definition exists", "流程定义编码已存在。")
		}
		return errors.New("could not create workflow definition")
	}
	return nil
}

// DefinitionByCode loads a definition by stable code.
func (s *Store) DefinitionByCode(ctx context.Context, tenantID uint64, code string) (Definition, error) {
	var definition Definition
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND code = ?", tenantID, code).First(&definition).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Definition{}, apperr.NotFound
	}
	if err != nil {
		return Definition{}, errors.New("could not read workflow definition")
	}
	return definition, nil
}

// ListDefinitions lists tenant workflow definitions.
func (s *Store) ListDefinitions(ctx context.Context, tenantID uint64) ([]Definition, error) {
	var definitions []Definition
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("code ASC").Find(&definitions).Error; err != nil {
		return nil, errors.New("could not list workflow definitions")
	}
	return definitions, nil
}

// DeleteInstance removes a blocked instance that never bound a version.
func (s *Store) DeleteInstance(tx *gorm.DB, tenantID, id uint64) error {
	if err := s.conn(tx).Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&Instance{}).Error; err != nil {
		return errors.New("could not delete workflow instance")
	}
	return nil
}

// CreateVersion inserts a published version.
func (s *Store) CreateVersion(tx *gorm.DB, version Version) error {
	if err := s.conn(tx).Create(&version).Error; err != nil {
		return errors.New("could not create workflow version")
	}
	return nil
}

// LatestPublishedVersion returns the newest published version of a definition.
func (s *Store) LatestPublishedVersion(ctx context.Context, tenantID, definitionID uint64) (Version, error) {
	var version Version
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND workflow_definition_id = ? AND published_at IS NOT NULL", tenantID, definitionID).
		Order("version_no DESC").
		First(&version).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Version{}, apperr.New(409, "WORKFLOW_TEMPLATE_MISSING", "Workflow template missing", "没有已发布的流程模板。")
	}
	if err != nil {
		return Version{}, errors.New("could not read workflow version")
	}
	return version, nil
}

// VersionByID loads a version.
func (s *Store) VersionByID(ctx context.Context, tenantID, versionID uint64) (Version, error) {
	var version Version
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, versionID).First(&version).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Version{}, apperr.NotFound
	}
	if err != nil {
		return Version{}, errors.New("could not read workflow version")
	}
	return version, nil
}

// MaxVersionNo returns the highest version number of a definition.
func (s *Store) MaxVersionNo(tx *gorm.DB, tenantID, definitionID uint64) (uint32, error) {
	var maxVersion *uint32
	if err := s.conn(tx).Model(&Version{}).
		Where("tenant_id = ? AND workflow_definition_id = ?", tenantID, definitionID).
		Select("MAX(version_no)").
		Scan(&maxVersion).Error; err != nil {
		return 0, errors.New("could not read workflow version number")
	}
	if maxVersion == nil {
		return 0, nil
	}
	return *maxVersion, nil
}

// CreateInstance inserts an instance.
func (s *Store) CreateInstance(tx *gorm.DB, instance Instance) error {
	if err := s.conn(tx).Create(&instance).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "WORKFLOW_INSTANCE_EXISTS", "Workflow instance exists", "该单据已存在流程实例。")
		}
		return errors.New("could not create workflow instance")
	}
	return nil
}

// InstanceBySubject loads the instance bound to a business subject.
func (s *Store) InstanceBySubject(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (Instance, error) {
	var instance Instance
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND subject_type = ? AND subject_id = ?", tenantID, subjectType, subjectID).
		Order("created_at DESC").
		First(&instance).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Instance{}, apperr.NotFound
	}
	if err != nil {
		return Instance{}, errors.New("could not read workflow instance")
	}
	return instance, nil
}

// InstanceByID loads an instance.
func (s *Store) InstanceByID(ctx context.Context, tenantID, id uint64) (Instance, error) {
	var instance Instance
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&instance).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Instance{}, apperr.NotFound
	}
	if err != nil {
		return Instance{}, errors.New("could not read workflow instance")
	}
	return instance, nil
}

// LockInstance loads an instance row with a write lock inside a transaction.
func (s *Store) LockInstance(tx *gorm.DB, tenantID, id uint64) (Instance, error) {
	var instance Instance
	err := s.conn(tx).Clauses(lockForUpdate(tx)).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&instance).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Instance{}, apperr.NotFound
	}
	if err != nil {
		return Instance{}, errors.New("could not lock workflow instance")
	}
	return instance, nil
}

// UpdateInstance updates instance fields with a version guard.
func (s *Store) UpdateInstance(tx *gorm.DB, tenantID, id, expectedVersion uint64, updates map[string]any) error {
	updates["version"] = expectedVersion + 1
	result := s.conn(tx).Model(&Instance{}).
		Where("tenant_id = ? AND id = ? AND version = ?", tenantID, id, expectedVersion).
		Updates(updates)
	if result.Error != nil {
		return errors.New("could not update workflow instance")
	}
	if result.RowsAffected == 0 {
		return apperr.VersionConflict.WithDetail("流程状态已被其他操作修改，请刷新后重试。")
	}
	return nil
}

// CreateTask inserts a task.
func (s *Store) CreateTask(tx *gorm.DB, task Task) error {
	if err := s.conn(tx).Create(&task).Error; err != nil {
		return errors.New("could not create workflow task")
	}
	return nil
}

// TaskByID loads a task.
func (s *Store) TaskByID(ctx context.Context, tenantID, id uint64) (Task, error) {
	var task Task
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Task{}, apperr.NotFound
	}
	if err != nil {
		return Task{}, errors.New("could not read workflow task")
	}
	return task, nil
}

// LockTask loads a task with a write lock inside a transaction.
func (s *Store) LockTask(tx *gorm.DB, tenantID, id uint64) (Task, error) {
	var task Task
	err := s.conn(tx).Clauses(lockForUpdate(tx)).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Task{}, apperr.NotFound
	}
	if err != nil {
		return Task{}, errors.New("could not lock workflow task")
	}
	return task, nil
}

// UpdateTask updates a task with a version guard.
func (s *Store) UpdateTask(tx *gorm.DB, tenantID, id, expectedVersion uint64, updates map[string]any) error {
	updates["version"] = expectedVersion + 1
	result := s.conn(tx).Model(&Task{}).
		Where("tenant_id = ? AND id = ? AND version = ?", tenantID, id, expectedVersion).
		Updates(updates)
	if result.Error != nil {
		return errors.New("could not update workflow task")
	}
	if result.RowsAffected == 0 {
		return apperr.VersionConflict.WithDetail("待办已被其他人处理，请刷新任务。")
	}
	return nil
}

// CancelPendingTasks cancels every pending task of an instance.
func (s *Store) CancelPendingTasks(tx *gorm.DB, tenantID, instanceID uint64, at time.Time) error {
	if err := s.conn(tx).Model(&Task{}).
		Where("tenant_id = ? AND workflow_instance_id = ? AND status = ?", tenantID, instanceID, TaskPending).
		Updates(map[string]any{"status": TaskCancelled, "completed_at": at}).Error; err != nil {
		return errors.New("could not cancel pending tasks")
	}
	return nil
}

// PendingTasksForInstance lists pending tasks of an instance.
func (s *Store) PendingTasksForInstance(ctx context.Context, tenantID, instanceID uint64) ([]Task, error) {
	var tasks []Task
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND workflow_instance_id = ? AND status = ?", tenantID, instanceID, TaskPending).
		Order("created_at ASC").
		Find(&tasks).Error; err != nil {
		return nil, errors.New("could not list pending tasks")
	}
	return tasks, nil
}

// TasksForInstance lists all tasks of an instance.
func (s *Store) TasksForInstance(ctx context.Context, tenantID, instanceID uint64) ([]Task, error) {
	var tasks []Task
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND workflow_instance_id = ?", tenantID, instanceID).
		Order("created_at ASC, id ASC").
		Find(&tasks).Error; err != nil {
		return nil, errors.New("could not list workflow tasks")
	}
	return tasks, nil
}

// CreateAction appends an action record.
func (s *Store) CreateAction(tx *gorm.DB, action Action) error {
	if err := s.conn(tx).Create(&action).Error; err != nil {
		return errors.New("could not record workflow action")
	}
	return nil
}

// ActionsForInstance lists the action timeline.
func (s *Store) ActionsForInstance(ctx context.Context, tenantID, instanceID uint64) ([]Action, error) {
	var actions []Action
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND workflow_instance_id = ?", tenantID, instanceID).
		Order("acted_at ASC, id ASC").
		Find(&actions).Error; err != nil {
		return nil, errors.New("could not list workflow actions")
	}
	return actions, nil
}

// PendingTasksForAssignee lists a member's pending tasks.
func (s *Store) PendingTasksForAssignee(ctx context.Context, tenantID, membershipID uint64, status string, limit int) ([]Task, error) {
	query := s.db.WithContext(ctx).
		Where("tenant_id = ? AND assignee_membership_id = ?", tenantID, membershipID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var tasks []Task
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&tasks).Error; err != nil {
		return nil, errors.New("could not list assignee tasks")
	}
	return tasks, nil
}

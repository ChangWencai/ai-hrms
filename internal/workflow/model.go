// Package workflow owns versioned sequential approval definitions, instances,
// assignee-fixed tasks and the audit-grade action log. Business domains start
// instances asynchronously and consume terminal instance events.
package workflow

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Instance status values.
const (
	InstanceRunning   = "running"
	InstanceCompleted = "completed"
	InstanceRejected  = "rejected"
	InstanceCancelled = "cancelled"
	InstanceBlocked   = "blocked"
)

// Task status values.
const (
	TaskPending   = "pending"
	TaskApproved  = "approved"
	TaskRejected  = "rejected"
	TaskCancelled = "cancelled"
)

// Action codes.
const (
	ActionApprove = "approve"
	ActionReject  = "reject"
	ActionCancel  = "cancel"
	ActionStart   = "start"
	ActionBlocked = "blocked"
)

// Definition is a versioned approval template.
type Definition struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_workflow_definitions_code,priority:1"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code                  string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_workflow_definitions_code,priority:2"`
	Name                  string    `gorm:"column:name;size:128;not null"`
	Description           *string   `gorm:"column:description;type:text"`
	Status                string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedByMembershipID uint64    `gorm:"column:created_by_membership_id;not null"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Definition) TableName() string { return "workflow_definitions" }

// Version is an immutable published definition snapshot.
type Version struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_workflow_version,priority:1"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	WorkflowDefinitionID  uint64     `gorm:"column:workflow_definition_id;not null;uniqueIndex:uq_workflow_version,priority:2"`
	VersionNo             uint32     `gorm:"column:version_no;not null;uniqueIndex:uq_workflow_version,priority:3"`
	DefinitionJSON        types.JSON `gorm:"column:definition_json;type:text;not null"`
	PublishedAt           *time.Time `gorm:"column:published_at"`
	CreatedByMembershipID uint64     `gorm:"column:created_by_membership_id;not null"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Version) TableName() string { return "workflow_versions" }

// Instance is one running or finished approval process.
type Instance struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	WorkflowVersionID     uint64     `gorm:"column:workflow_version_id;not null"`
	SubjectType           string     `gorm:"column:subject_type;size:48;not null"`
	SubjectID             uint64     `gorm:"column:subject_id;not null"`
	Status                string     `gorm:"column:status;size:24;not null;default:running"`
	CurrentNodeCode       *string    `gorm:"column:current_node_code;size:64"`
	VariablesCiphertext   []byte     `gorm:"column:variables_ciphertext;type:mediumblob"`
	Version               uint64     `gorm:"column:version;not null;default:1"`
	StartedByMembershipID *uint64    `gorm:"column:started_by_membership_id"`
	StartedAt             time.Time  `gorm:"column:started_at;not null"`
	CompletedAt           *time.Time `gorm:"column:completed_at"`
	DeadlineAt            *time.Time `gorm:"column:deadline_at"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Instance) TableName() string { return "workflow_instances" }

// Task is a single assignee's approval work item.
type Task struct {
	TenantID             uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                   uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	WorkflowInstanceID   uint64     `gorm:"column:workflow_instance_id;not null"`
	NodeCode             string     `gorm:"column:node_code;size:64;not null"`
	TaskType             string     `gorm:"column:task_type;size:32;not null"`
	AssigneeMembershipID *uint64    `gorm:"column:assignee_membership_id"`
	AssigneeRoleID       *uint64    `gorm:"column:assignee_role_id"`
	Status               string     `gorm:"column:status;size:24;not null;default:pending"`
	Version              uint64     `gorm:"column:version;not null;default:1"`
	DueAt                *time.Time `gorm:"column:due_at"`
	ClaimedAt            *time.Time `gorm:"column:claimed_at"`
	CompletedAt          *time.Time `gorm:"column:completed_at"`
	CreatedAt            time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Task) TableName() string { return "workflow_tasks" }

// Action is the append-only decision log.
type Action struct {
	TenantID           uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                 uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	WorkflowInstanceID uint64     `gorm:"column:workflow_instance_id;not null"`
	WorkflowTaskID     *uint64    `gorm:"column:workflow_task_id"`
	ActorMembershipID  *uint64    `gorm:"column:actor_membership_id"`
	ActionCode         string     `gorm:"column:action_code;size:32;not null"`
	CommentCiphertext  []byte     `gorm:"column:comment_ciphertext;type:varbinary(4096)"`
	PayloadJSON        types.JSON `gorm:"column:payload_json;type:text"`
	ActedAt            time.Time  `gorm:"column:acted_at;not null"`
	CreatedAt          time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Action) TableName() string { return "workflow_actions" }

// Models returns the workflow models for the embedded development schema.
func Models() []any {
	return []any{&Definition{}, &Version{}, &Instance{}, &Task{}, &Action{}}
}

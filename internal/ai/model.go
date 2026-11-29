// Package ai owns the HR assistant runtime: conversations, asynchronous agent
// runs, tool invocations with risk-based confirmation, resumable run events,
// preference memory and the model gateway abstraction. Business facts stay in
// their owning domains; tools call those domains through explicit interfaces.
package ai

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Run status values.
const (
	RunQueued               = "queued"
	RunRunning              = "running"
	RunAwaitingConfirmation = "awaiting_confirmation"
	RunAwaitingApproval     = "awaiting_approval"
	RunSucceeded            = "succeeded"
	RunRejected             = "rejected"
	RunFailed               = "failed"
	RunCancelled            = "cancelled"
)

// Tool risk levels.
const (
	RiskL1 = "L1"
	RiskL2 = "L2"
	RiskL3 = "L3"
)

// Message roles.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Approval decision values.
const (
	ConfirmationPending   = "pending"
	ConfirmationConfirmed = "confirmed"
	ConfirmationRejected  = "rejected"
)

// Agent is a tenant-scoped assistant definition.
type Agent struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_agents_code,priority:1"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentCode             string    `gorm:"column:agent_code;size:64;not null;uniqueIndex:uq_ai_agents_code,priority:2"`
	Name                  string    `gorm:"column:name;size:128;not null"`
	Description           *string   `gorm:"column:description;type:text"`
	Status                string    `gorm:"column:status;size:24;not null;default:draft"`
	CreatedByMembershipID *uint64   `gorm:"column:created_by_membership_id"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Agent) TableName() string { return "ai_agents" }

// AgentVersion is one immutable published assistant configuration.
type AgentVersion struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_agent_version,priority:1"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentID                uint64     `gorm:"column:agent_id;not null;uniqueIndex:uq_ai_agent_version,priority:2"`
	VersionNo              uint32     `gorm:"column:version_no;not null;uniqueIndex:uq_ai_agent_version,priority:3"`
	ModelConfigSnapshot    types.JSON `gorm:"column:model_config_snapshot_json;type:text"`
	InstructionsCiphertext []byte     `gorm:"column:instructions_ciphertext;type:mediumblob"`
	ConfigurationJSON      types.JSON `gorm:"column:configuration_json;type:text"`
	RiskPolicyJSON         types.JSON `gorm:"column:risk_policy_json;type:text"`
	ConfigurationHash      []byte     `gorm:"column:configuration_hash;type:binary(32)"`
	Status                 string     `gorm:"column:status;size:24;not null;default:draft"`
	PublishedAt            *time.Time `gorm:"column:published_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (AgentVersion) TableName() string { return "ai_agent_versions" }

// Tool is one versioned tool directory entry.
type Tool struct {
	TenantID           uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_tools_code_version,priority:1"`
	ID                 uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ToolCode           string     `gorm:"column:tool_code;size:96;not null;uniqueIndex:uq_ai_tools_code_version,priority:2"`
	VersionNo          uint32     `gorm:"column:version_no;not null;uniqueIndex:uq_ai_tools_code_version,priority:3"`
	OwnerDomain        string     `gorm:"column:owner_domain;size:64;not null;default:ai"`
	HandlerBuildRef    string     `gorm:"column:handler_build_ref;size:96;not null"`
	Description        string     `gorm:"column:description;size:512;not null;default:''"`
	InputSchemaJSON    types.JSON `gorm:"column:input_schema_json;type:text;not null"`
	OutputSchemaJSON   types.JSON `gorm:"column:output_schema_json;type:text"`
	PermissionCode     string     `gorm:"column:permission_code;size:128;not null"`
	RiskLevel          string     `gorm:"column:risk_level;size:16;not null"`
	ConfirmationPolicy string     `gorm:"column:confirmation_policy;size:32;not null;default:none"`
	TimeoutMS          uint32     `gorm:"column:timeout_ms;not null;default:10000"`
	IdempotencyPolicy  string     `gorm:"column:idempotency_policy;size:24;not null;default:required"`
	AuditPolicy        string     `gorm:"column:audit_policy;size:24;not null;default:full"`
	DataClassification string     `gorm:"column:data_classification;size:24;not null;default:internal"`
	MaxBatchSize       uint16     `gorm:"column:max_batch_size;not null;default:1"`
	DefinitionHash     []byte     `gorm:"column:definition_hash;type:binary(32)"`
	Status             string     `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt          time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Tool) TableName() string { return "ai_tools" }

// Conversation is one assistant session owned by a membership.
type Conversation struct {
	TenantID          uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	OwnerMembershipID uint64     `gorm:"column:owner_membership_id;not null"`
	TitleCiphertext   []byte     `gorm:"column:title_ciphertext;type:varbinary(1024)"`
	ChannelCode       string     `gorm:"column:channel_code;size:32;not null;default:web"`
	Status            string     `gorm:"column:status;size:24;not null;default:active"`
	RetentionUntil    *time.Time `gorm:"column:retention_until"`
	LastMessageAt     *time.Time `gorm:"column:last_message_at"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Conversation) TableName() string { return "ai_conversations" }

// Message is one conversation message.
type Message struct {
	TenantID          uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_message_sequence,priority:1"`
	ID                uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ConversationID    uint64     `gorm:"column:conversation_id;not null;uniqueIndex:uq_ai_message_sequence,priority:2"`
	SequenceNo        uint64     `gorm:"column:sequence_no;not null;uniqueIndex:uq_ai_message_sequence,priority:3"`
	MessageRole       string     `gorm:"column:message_role;size:24;not null"`
	ContentType       string     `gorm:"column:content_type;size:32;not null;default:text"`
	ContentCiphertext []byte     `gorm:"column:content_ciphertext;type:mediumblob"`
	ContentHash       []byte     `gorm:"column:content_hash;type:binary(32)"`
	MetadataJSON      types.JSON `gorm:"column:metadata_json;type:text"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Message) TableName() string { return "ai_messages" }

// Run is one asynchronous agent execution.
type Run struct {
	TenantID                  uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_agent_run_idempotency,priority:1"`
	ID                        uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ConversationID            uint64     `gorm:"column:conversation_id;not null"`
	AgentVersionID            uint64     `gorm:"column:agent_version_id;not null"`
	InitiatingMembershipID    uint64     `gorm:"column:initiating_membership_id;not null"`
	TaskType                  string     `gorm:"column:task_type;size:64;not null"`
	IdempotencyKey            string     `gorm:"column:idempotency_key;size:128;not null;uniqueIndex:uq_ai_agent_run_idempotency,priority:2"`
	ConfigurationHash         []byte     `gorm:"column:configuration_hash;type:binary(32);not null"`
	Status                    string     `gorm:"column:status;size:24;not null;default:queued"`
	InputSnapshotCiphertext   []byte     `gorm:"column:input_snapshot_ciphertext;type:mediumblob"`
	ContextManifestCiphertext []byte     `gorm:"column:context_manifest_ciphertext;type:mediumblob"`
	ContextManifestHash       []byte     `gorm:"column:context_manifest_hash;type:binary(32)"`
	ResultSummaryCiphertext   []byte     `gorm:"column:result_summary_ciphertext;type:mediumblob"`
	RetryCount                uint16     `gorm:"column:retry_count;not null;default:0"`
	MaxRetries                uint16     `gorm:"column:max_retries;not null;default:3"`
	DeadlineAt                *time.Time `gorm:"column:deadline_at"`
	StartedAt                 *time.Time `gorm:"column:started_at"`
	CompletedAt               *time.Time `gorm:"column:completed_at"`
	ErrorCode                 *string    `gorm:"column:error_code;size:64"`
	CreatedAt                 time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                 time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Run) TableName() string { return "ai_agent_runs" }

// RunStep is one execution step of a run.
type RunStep struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_agent_run_step,priority:1"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentRunID              uint64     `gorm:"column:agent_run_id;not null;uniqueIndex:uq_ai_agent_run_step,priority:2"`
	StepNo                  uint32     `gorm:"column:step_no;not null;uniqueIndex:uq_ai_agent_run_step,priority:3"`
	StepType                string     `gorm:"column:step_type;size:32;not null"`
	Status                  string     `gorm:"column:status;size:24;not null"`
	InputSummaryCiphertext  []byte     `gorm:"column:input_summary_ciphertext;type:mediumblob"`
	OutputSummaryCiphertext []byte     `gorm:"column:output_summary_ciphertext;type:mediumblob"`
	StartedAt               *time.Time `gorm:"column:started_at"`
	CompletedAt             *time.Time `gorm:"column:completed_at"`
	ErrorCode               *string    `gorm:"column:error_code;size:64"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (RunStep) TableName() string { return "ai_agent_run_steps" }

// RunEvent is one resumable SSE event.
type RunEvent struct {
	TenantID          uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_run_event_sequence,priority:1"`
	ID                uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentRunID        uint64     `gorm:"column:agent_run_id;not null;uniqueIndex:uq_ai_run_event_sequence,priority:2"`
	SequenceNo        uint64     `gorm:"column:sequence_no;not null;uniqueIndex:uq_ai_run_event_sequence,priority:3"`
	EventType         string     `gorm:"column:event_type;size:48;not null"`
	PayloadCiphertext []byte     `gorm:"column:payload_ciphertext;type:mediumblob;not null"`
	PayloadHash       []byte     `gorm:"column:payload_hash;type:binary(32);not null"`
	ExpiresAt         *time.Time `gorm:"column:expires_at"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (RunEvent) TableName() string { return "ai_run_events" }

// ToolInvocation is one authorized tool call.
type ToolInvocation struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_tool_invocation_idempotency,priority:1"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentRunStepID          uint64     `gorm:"column:agent_run_step_id;not null"`
	ToolID                  uint64     `gorm:"column:tool_id;not null;uniqueIndex:uq_ai_tool_invocation_idempotency,priority:2"`
	CallNo                  uint16     `gorm:"column:call_no;not null;default:1"`
	ArgumentsCiphertext     []byte     `gorm:"column:arguments_ciphertext;type:mediumblob"`
	ArgumentsHash           []byte     `gorm:"column:arguments_hash;type:binary(32)"`
	PermissionCode          string     `gorm:"column:permission_code;size:128;not null"`
	PermissionDecision      string     `gorm:"column:permission_decision;size:24;not null"`
	PolicyVersion           string     `gorm:"column:policy_version;size:64;not null"`
	RiskLevel               string     `gorm:"column:risk_level;size:16;not null"`
	Status                  string     `gorm:"column:status;size:24;not null;default:pending"`
	ResultSummaryCiphertext []byte     `gorm:"column:result_summary_ciphertext;type:mediumblob"`
	BusinessRefType         *string    `gorm:"column:business_ref_type;size:48"`
	BusinessRefID           *uint64    `gorm:"column:business_ref_id"`
	IdempotencyKey          string     `gorm:"column:idempotency_key;size:128;not null;uniqueIndex:uq_ai_tool_invocation_idempotency,priority:3"`
	ErrorCode               *string    `gorm:"column:error_code;size:64"`
	StartedAt               *time.Time `gorm:"column:started_at"`
	CompletedAt             *time.Time `gorm:"column:completed_at"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (ToolInvocation) TableName() string { return "ai_tool_invocations" }

// ApprovalRequest tracks a user confirmation or an independent Workflow gate.
type ApprovalRequest struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ToolInvocationID        uint64     `gorm:"column:tool_invocation_id;not null"`
	RequestedByMembershipID uint64     `gorm:"column:requested_by_membership_id;not null"`
	ApprovedByMembershipID  *uint64    `gorm:"column:approved_by_membership_id"`
	DecisionType            string     `gorm:"column:decision_type;size:24;not null;default:user_confirmation"`
	ConfirmationTokenHash   []byte     `gorm:"column:confirmation_token_hash;type:binary(32);not null"`
	ActionHash              []byte     `gorm:"column:action_hash;type:binary(32);not null"`
	Status                  string     `gorm:"column:status;size:24;not null;default:pending"`
	ExpiresAt               time.Time  `gorm:"column:expires_at;not null"`
	DecidedAt               *time.Time `gorm:"column:decided_at"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (ApprovalRequest) TableName() string { return "ai_approval_requests" }

// MemoryItem is one consented preference memory.
type MemoryItem struct {
	TenantID             uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                   uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	MemoryScope          string     `gorm:"column:memory_scope;size:24;not null"`
	MemoryType           string     `gorm:"column:memory_type;size:32;not null"`
	Sensitivity          string     `gorm:"column:sensitivity;size:24;not null;default:internal"`
	SubjectMembershipID  *uint64    `gorm:"column:subject_membership_id"`
	SourceConversationID *uint64    `gorm:"column:source_conversation_id"`
	ContentCiphertext    []byte     `gorm:"column:content_ciphertext;type:mediumblob;not null"`
	ContentHash          []byte     `gorm:"column:content_hash;type:binary(32)"`
	RetentionPolicyCode  string     `gorm:"column:retention_policy_code;size:64;not null"`
	UserConsentedAt      *time.Time `gorm:"column:user_consented_at"`
	ConsentPolicyVersion *string    `gorm:"column:consent_policy_version;size:64"`
	Status               string     `gorm:"column:status;size:24;not null;default:active"`
	ExpiresAt            *time.Time `gorm:"column:expires_at"`
	CreatedAt            time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (MemoryItem) TableName() string { return "ai_memory_items" }

// Models returns the AI models for the embedded development schema.
func Models() []any {
	return []any{
		&Agent{}, &AgentVersion{}, &Tool{}, &UsageRecord{}, &Feedback{}, &GuardrailEvent{}, &EvaluationRun{}, &EvaluationCase{}, &Conversation{}, &Message{}, &Run{},
		&RunStep{}, &RunEvent{}, &ToolInvocation{}, &ApprovalRequest{}, &MemoryItem{}, &AgentTool{},
	}
}

// AgentTool binds one tool record to an agent version. Published versions are
// immutable, so a run always resolves the exact tool contract it was created
// with instead of whatever the code catalogue happens to contain later.
type AgentTool struct {
	TenantID       uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_ai_agent_tool,priority:1"`
	ID             uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentVersionID uint64     `gorm:"column:agent_version_id;not null;uniqueIndex:uq_ai_agent_tool,priority:2"`
	ToolID         uint64     `gorm:"column:tool_id;not null;uniqueIndex:uq_ai_agent_tool,priority:3"`
	Enabled        bool       `gorm:"column:enabled;not null;default:true"`
	PolicyOverride types.JSON `gorm:"column:policy_override_json;type:text"`
	CreatedAt      time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (AgentTool) TableName() string { return "ai_agent_tools" }

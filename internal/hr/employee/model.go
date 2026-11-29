// Package employee owns natural-person records, employments, dated job
// assignments, employment events and the onboarding/probation/offboarding
// lifecycle cases. Business facts stay in this domain; workflow only executes
// approvals and reports terminal results.
package employee

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Employment status values.
const (
	EmploymentPending    = "pending"
	EmploymentProbation  = "probation"
	EmploymentActive     = "active"
	EmploymentLeaving    = "leaving"
	EmploymentTerminated = "terminated"
)

// Lifecycle case status values.
const (
	CaseDraft           = "draft"
	CaseSubmitted       = "submitted"
	CasePendingApproval = "pending_approval"
	CaseApproved        = "approved"
	CaseRejected        = "rejected"
	CaseBlocked         = "blocked"
	CaseCompleted       = "completed"
	CaseCancelled       = "cancelled"
)

// Assignment types allowed by the 0005 migration constraint.
const (
	AssignmentPrimary   = "primary"
	AssignmentSecondary = "secondary"
	AssignmentActing    = "acting"
)

// Employee is the stable natural-person record.
type Employee struct {
	TenantID            uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                  uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	DisplayName         string     `gorm:"column:display_name;size:128;not null"`
	PreferredName       *string    `gorm:"column:preferred_name;size:128"`
	WorkEmailCiphertext []byte     `gorm:"column:work_email_ciphertext;type:varbinary(512)"`
	WorkEmailLookupHash []byte     `gorm:"column:work_email_lookup_hash;type:binary(32)"`
	Status              string     `gorm:"column:status;size:24;not null;default:active"`
	SourceCode          string     `gorm:"column:source_code;size:32;not null;default:manual"`
	ArchivedAt          *time.Time `gorm:"column:archived_at"`
	Version             uint64     `gorm:"column:version;not null;default:1"`
	CreatedAt           time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt           time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Employee) TableName() string { return "employees" }

// PrivateProfile stores encrypted sensitive fields.
type PrivateProfile struct {
	TenantID                   uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                         uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmployeeID                 uint64    `gorm:"column:employee_id;not null"`
	PhoneCiphertext            []byte    `gorm:"column:phone_ciphertext;type:varbinary(512)"`
	PhoneLookupHash            []byte    `gorm:"column:phone_lookup_hash;type:binary(32)"`
	PersonalEmailCiphertext    []byte    `gorm:"column:personal_email_ciphertext;type:varbinary(512)"`
	PersonalEmailLookupHash    []byte    `gorm:"column:personal_email_lookup_hash;type:binary(32)"`
	NationalIDCiphertext       []byte    `gorm:"column:national_id_ciphertext;type:varbinary(1024)"`
	NationalIDLookupHash       []byte    `gorm:"column:national_id_lookup_hash;type:binary(32)"`
	AddressCiphertext          []byte    `gorm:"column:address_ciphertext;type:varbinary(2048)"`
	EmergencyContactCiphertext []byte    `gorm:"column:emergency_contact_ciphertext;type:varbinary(2048)"`
	EncryptionKeyVersion       *string   `gorm:"column:encryption_key_version;size:64"`
	CreatedAt                  time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                  time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (PrivateProfile) TableName() string { return "employee_private_profiles" }

// Employment is one labor relationship between an employee and a legal entity.
type Employment struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_employments_number,priority:1"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmployeeID            uint64     `gorm:"column:employee_id;not null"`
	LegalEntityID         uint64     `gorm:"column:legal_entity_id;not null"`
	RehireOfEmploymentID  *uint64    `gorm:"column:rehire_of_employment_id"`
	EmploymentNo          string     `gorm:"column:employment_no;size:64;not null;uniqueIndex:uq_employments_number,priority:2"`
	EmploymentType        string     `gorm:"column:employment_type;size:32;not null"`
	Status                string     `gorm:"column:status;size:24;not null;default:pending"`
	HiredOn               time.Time  `gorm:"column:hired_on;type:date;not null"`
	ProbationEndsOn       *time.Time `gorm:"column:probation_ends_on;type:date"`
	TerminatedOn          *time.Time `gorm:"column:terminated_on;type:date"`
	TerminationReasonCode *string    `gorm:"column:termination_reason_code;size:48"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Employment) TableName() string { return "employments" }

// JobAssignment is one dated organization placement of an employment.
type JobAssignment struct {
	TenantID            uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                  uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID        uint64     `gorm:"column:employment_id;not null"`
	DepartmentID        uint64     `gorm:"column:department_id;not null"`
	PositionID          uint64     `gorm:"column:position_id;not null"`
	JobLevelID          *uint64    `gorm:"column:job_level_id"`
	ManagerAssignmentID *uint64    `gorm:"column:manager_assignment_id"`
	AssignmentType      string     `gorm:"column:assignment_type;size:24;not null;default:primary"`
	IsPrimary           bool       `gorm:"column:is_primary;not null;default:true"`
	ValidFrom           time.Time  `gorm:"column:valid_from;type:date;not null"`
	ValidTo             *time.Time `gorm:"column:valid_to;type:date"`
	ChangeReasonCode    *string    `gorm:"column:change_reason_code;size:48"`
	Version             uint64     `gorm:"column:version;not null;default:1"`
	CreatedAt           time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt           time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (JobAssignment) TableName() string { return "job_assignments" }

// EmploymentEvent is an append-only lifecycle fact.
type EmploymentEvent struct {
	TenantID           uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                 uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID       uint64     `gorm:"column:employment_id;not null"`
	EventType          string     `gorm:"column:event_type;size:48;not null"`
	EffectiveOn        time.Time  `gorm:"column:effective_on;type:date;not null"`
	PayloadJSON        types.JSON `gorm:"column:payload_json;type:text"`
	ActorMembershipID  *uint64    `gorm:"column:actor_membership_id"`
	WorkflowInstanceID *uint64    `gorm:"column:workflow_instance_id"`
	CreatedAt          time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (EmploymentEvent) TableName() string { return "employment_events" }

// OnboardingCase is the onboarding process for one employment.
type OnboardingCase struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_onboarding_case_employment,priority:1"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID           uint64     `gorm:"column:employment_id;not null;uniqueIndex:uq_onboarding_case_employment,priority:2"`
	TargetStartOn          time.Time  `gorm:"column:target_start_on;type:date;not null"`
	Status                 string     `gorm:"column:status;size:24;not null;default:draft"`
	ChecklistSnapshotJSON  types.JSON `gorm:"column:checklist_snapshot_json;type:text"`
	WorkflowInstanceID     *uint64    `gorm:"column:workflow_instance_id"`
	WorkflowStartErrorCode *string    `gorm:"column:workflow_start_error_code;size:64"`
	CompletedAt            *time.Time `gorm:"column:completed_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (OnboardingCase) TableName() string { return "onboarding_cases" }

// OnboardingTask is an assignable onboarding checklist item.
type OnboardingTask struct {
	TenantID             uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_onboarding_task_code,priority:1"`
	ID                   uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	OnboardingCaseID     uint64     `gorm:"column:onboarding_case_id;not null;uniqueIndex:uq_onboarding_task_code,priority:2"`
	TaskCode             string     `gorm:"column:task_code;size:64;not null;uniqueIndex:uq_onboarding_task_code,priority:3"`
	Title                string     `gorm:"column:title;size:160;not null"`
	AssigneeMembershipID *uint64    `gorm:"column:assignee_membership_id"`
	DueAt                *time.Time `gorm:"column:due_at"`
	Status               string     `gorm:"column:status;size:24;not null;default:pending"`
	CompletedAt          *time.Time `gorm:"column:completed_at"`
	CreatedAt            time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (OnboardingTask) TableName() string { return "onboarding_tasks" }

// ProbationReview records a probation evaluation and decision.
type ProbationReview struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID           uint64     `gorm:"column:employment_id;not null"`
	ReviewerMembershipID   uint64     `gorm:"column:reviewer_membership_id;not null"`
	DueOn                  time.Time  `gorm:"column:due_on;type:date;not null"`
	DecisionCode           *string    `gorm:"column:decision_code;size:32"`
	EvaluationCiphertext   []byte     `gorm:"column:evaluation_ciphertext;type:mediumblob"`
	Status                 string     `gorm:"column:status;size:24;not null;default:pending"`
	WorkflowInstanceID     *uint64    `gorm:"column:workflow_instance_id"`
	WorkflowStartErrorCode *string    `gorm:"column:workflow_start_error_code;size:64"`
	SubmittedAt            *time.Time `gorm:"column:submitted_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (ProbationReview) TableName() string { return "probation_reviews" }

// OffboardingCase is the exit process for one employment.
type OffboardingCase struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID           uint64     `gorm:"column:employment_id;not null"`
	RequestedLastDay       *time.Time `gorm:"column:requested_last_day;type:date"`
	ConfirmedLastDay       *time.Time `gorm:"column:confirmed_last_day;type:date"`
	ReasonCode             *string    `gorm:"column:reason_code;size:48"`
	ReasonCiphertext       []byte     `gorm:"column:reason_ciphertext;type:varbinary(2048)"`
	ChecklistSnapshotJSON  types.JSON `gorm:"column:checklist_snapshot_json;type:text"`
	Version                uint64     `gorm:"column:version;not null;default:1"`
	Status                 string     `gorm:"column:status;size:24;not null;default:draft"`
	WorkflowInstanceID     *uint64    `gorm:"column:workflow_instance_id"`
	WorkflowStartErrorCode *string    `gorm:"column:workflow_start_error_code;size:64"`
	CompletedAt            *time.Time `gorm:"column:completed_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (OffboardingCase) TableName() string { return "offboarding_cases" }

// Models returns the employee models for the embedded development schema.
func Models() []any {
	return []any{
		&Employee{}, &PrivateProfile{}, &Employment{}, &JobAssignment{}, &EmploymentEvent{},
		&OnboardingCase{}, &OnboardingTask{}, &ProbationReview{}, &OffboardingCase{},
		&CertificateRequest{},
	}
}

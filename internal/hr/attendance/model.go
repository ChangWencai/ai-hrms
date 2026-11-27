// Package attendance owns leave types, leave balances and the immutable
// balance ledger, leave applications with their workflow linkage, and published
// attendance policy versions. Punching, scheduling, monthly closing and full
// anomaly handling stay in P1; the ledger is the audit source of truth for every
// balance change.
package attendance

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Leave application status values.
const (
	LeaveSubmitted       = "submitted"
	LeavePendingApproval = "pending_approval"
	LeaveApproved        = "approved"
	LeaveRejected        = "rejected"
	LeaveWithdrawn       = "withdrawn"
	LeaveBlocked         = "blocked"
	LeaveCancelled       = "cancelled"
)

// Ledger entry types. Delta is the change of available minutes: reservations
// reduce availability, releases and grants increase it, and consumption of a
// reservation moves reserved minutes to used minutes without changing the
// available total.
const (
	LedgerGrant        = "grant"
	LedgerReserve      = "reserve"
	LedgerRelease      = "release"
	LedgerConsume      = "consume"
	LedgerAdjust       = "adjust"
	LedgerSourceApp    = "leave_application"
	LedgerSourceManual = "manual_grant"
	// LedgerSourceOvertime 表示该条账本来自调休型加班审批。
	LedgerSourceOvertime = "overtime_time_off"
)

// LeaveType is a tenant-configured leave category.
type LeaveType struct {
	TenantID          uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_leave_types_code,priority:1"`
	ID                uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code              string     `gorm:"column:code;size:64;not null;uniqueIndex:uq_leave_types_code,priority:2"`
	Name              string     `gorm:"column:name;size:128;not null"`
	UnitCode          string     `gorm:"column:unit_code;size:16;not null;default:minute"`
	Paid              bool       `gorm:"column:paid;not null;default:true"`
	AccrualPolicyJSON types.JSON `gorm:"column:accrual_policy_json;type:text"`
	Status            string     `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (LeaveType) TableName() string { return "leave_types" }

// LeaveAccount is the current balance of one leave type for one employment in
// one accounting period. BalanceVersion is incremented on every change and used
// for optimistic concurrency and preview staleness detection.
type LeaveAccount struct {
	TenantID        uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_leave_account_period,priority:1"`
	ID              uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID    uint64     `gorm:"column:employment_id;not null;uniqueIndex:uq_leave_account_period,priority:2"`
	LeaveTypeID     uint64     `gorm:"column:leave_type_id;not null;uniqueIndex:uq_leave_account_period,priority:3"`
	PeriodStart     time.Time  `gorm:"column:period_start;type:date;not null;uniqueIndex:uq_leave_account_period,priority:4"`
	PeriodEnd       *time.Time `gorm:"column:period_end;type:date"`
	GrantedMinutes  int64      `gorm:"column:granted_minutes;not null;default:0"`
	UsedMinutes     int64      `gorm:"column:used_minutes;not null;default:0"`
	ReservedMinutes int64      `gorm:"column:reserved_minutes;not null;default:0"`
	BalanceVersion  uint64     `gorm:"column:balance_version;not null;default:0"`
	CreatedAt       time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (LeaveAccount) TableName() string { return "leave_accounts" }

// AvailableMinutes is the balance that may still be reserved.
func (a LeaveAccount) AvailableMinutes() int64 {
	return a.GrantedMinutes - a.UsedMinutes - a.ReservedMinutes
}

// LeaveLedgerEntry is an append-only balance movement. IdempotencyKey makes the
// reserve/consume/release transitions safe to replay.
type LeaveLedgerEntry struct {
	TenantID          uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_leave_ledger_idempotency,priority:1"`
	ID                uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	LeaveAccountID    uint64    `gorm:"column:leave_account_id;not null"`
	EntryType         string    `gorm:"column:entry_type;size:32;not null"`
	DeltaMinutes      int64     `gorm:"column:delta_minutes;not null"`
	BalanceAfter      int64     `gorm:"column:balance_after_minutes;not null"`
	SourceType        string    `gorm:"column:source_type;size:48;not null"`
	SourceID          uint64    `gorm:"column:source_id;not null"`
	IdempotencyKey    string    `gorm:"column:idempotency_key;size:128;not null;uniqueIndex:uq_leave_ledger_idempotency,priority:2"`
	EffectiveAt       time.Time `gorm:"column:effective_at;not null"`
	ActorMembershipID *uint64   `gorm:"column:actor_membership_id"`
	CreatedAt         time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (LeaveLedgerEntry) TableName() string { return "leave_ledger_entries" }

// LeaveApplication is one request for leave covering one employment.
type LeaveApplication struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_leave_applications_no,priority:1"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ApplicationNo          string     `gorm:"column:application_no;size:64;not null;uniqueIndex:uq_leave_applications_no,priority:2"`
	EmploymentID           uint64     `gorm:"column:employment_id;not null"`
	LeaveTypeID            uint64     `gorm:"column:leave_type_id;not null"`
	StartsAtUTC            time.Time  `gorm:"column:starts_at_utc;not null"`
	EndsAtUTC              time.Time  `gorm:"column:ends_at_utc;not null"`
	Timezone               string     `gorm:"column:timezone;size:64;not null"`
	RequestedMinutes       int64      `gorm:"column:requested_minutes;not null"`
	ReasonCiphertext       []byte     `gorm:"column:reason_ciphertext;type:varbinary(2048)"`
	Status                 string     `gorm:"column:status;size:24;not null;default:submitted"`
	WorkflowInstanceID     *uint64    `gorm:"column:workflow_instance_id"`
	WorkflowStartErrorCode *string    `gorm:"column:workflow_start_error_code;size:64"`
	SubmittedAt            *time.Time `gorm:"column:submitted_at"`
	DecidedAt              *time.Time `gorm:"column:decided_at"`
	Version                uint64     `gorm:"column:version;not null;default:1"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (LeaveApplication) TableName() string { return "leave_applications" }

// LeaveApplicationSegment is the per-work-date split of an application.
type LeaveApplicationSegment struct {
	TenantID           uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_leave_application_segment,priority:1"`
	ID                 uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	LeaveApplicationID uint64    `gorm:"column:leave_application_id;not null;uniqueIndex:uq_leave_application_segment,priority:2"`
	WorkDate           time.Time `gorm:"column:work_date;type:date;not null;uniqueIndex:uq_leave_application_segment,priority:3"`
	SegmentStartUTC    time.Time `gorm:"column:segment_start_utc;not null"`
	SegmentEndUTC      time.Time `gorm:"column:segment_end_utc;not null"`
	Minutes            int64     `gorm:"column:minutes;not null"`
	CreatedAt          time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (LeaveApplicationSegment) TableName() string { return "leave_application_segments" }

// AttendancePolicy is the rule set container; versions are immutable.
type AttendancePolicy struct {
	TenantID  uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_attendance_policies_code,priority:1"`
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code      string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_attendance_policies_code,priority:2"`
	Name      string    `gorm:"column:name;size:128;not null"`
	Status    string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (AttendancePolicy) TableName() string { return "attendance_policies" }

// AttendancePolicyVersion is one published, effective-dated rule document.
type AttendancePolicyVersion struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_attendance_policy_version,priority:1"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	PolicyID              uint64     `gorm:"column:policy_id;not null;uniqueIndex:uq_attendance_policy_version,priority:2"`
	VersionNo             uint32     `gorm:"column:version_no;not null;uniqueIndex:uq_attendance_policy_version,priority:3"`
	RulesJSON             types.JSON `gorm:"column:rules_json;type:text;not null"`
	EffectiveFrom         time.Time  `gorm:"column:effective_from;type:date;not null"`
	EffectiveTo           *time.Time `gorm:"column:effective_to;type:date"`
	PublishedAt           *time.Time `gorm:"column:published_at"`
	CreatedByMembershipID uint64     `gorm:"column:created_by_membership_id;not null"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (AttendancePolicyVersion) TableName() string { return "attendance_policy_versions" }

// Models returns the attendance models for the embedded development schema.
func Models() []any {
	return []any{
		&LeaveType{}, &LeaveAccount{}, &LeaveLedgerEntry{}, &LeaveApplication{},
		&LeaveApplicationSegment{}, &AttendancePolicy{}, &AttendancePolicyVersion{}, &Punch{}, &OvertimeApplication{}, &BusinessTripApplication{}, &AttendanceAdjustment{}, &Shift{}, &ShiftSchedule{}, &AttendanceDailyResult{}, &AttendanceMonthlySummary{},
	}
}

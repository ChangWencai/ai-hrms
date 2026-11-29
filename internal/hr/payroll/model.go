// Package payroll owns pay structures, dated compensation records, payroll
// periods and runs, calculation snapshots, result items and payslips.
// Compensation amounts are stored as application-layer ciphertext.
package payroll

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Structure status values.
const (
	StructureDraft    = "draft"
	StructureActive   = "active"
	StructureArchived = "archived"
)

// Compensation record status values.
const (
	CompensationActive   = "active"
	CompensationArchived = "archived"
)

// Period status values.
const (
	PeriodOpen   = "open"
	PeriodClosed = "closed"
)

// Run status values.
const (
	RunQueued     = "queued"
	RunCalculated = "calculated"
	RunApproved   = "approved"
	RunFailed     = "failed"
)

// Payslip status values.
const (
	PayslipGenerated = "generated"
	PayslipPublished = "published"
)

// PayStructure is one versioned pay scheme.
type PayStructure struct {
	TenantID      uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_pay_structures_version,priority:1"`
	ID            uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code          string     `gorm:"column:code;size:64;not null;uniqueIndex:uq_pay_structures_version,priority:2"`
	Name          string     `gorm:"column:name;size:128;not null"`
	VersionNo     uint32     `gorm:"column:version_no;not null;uniqueIndex:uq_pay_structures_version,priority:3"`
	Status        string     `gorm:"column:status;size:24;not null;default:draft"`
	EffectiveFrom *time.Time `gorm:"column:effective_from;type:date"`
	EffectiveTo   *time.Time `gorm:"column:effective_to;type:date"`
	CreatedAt     time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (PayStructure) TableName() string { return "pay_structures" }

// CompensationRecord is one dated compensation assignment.
type CompensationRecord struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID           uint64     `gorm:"column:employment_id;not null"`
	PayStructureID         uint64     `gorm:"column:pay_structure_id;not null"`
	CompensationCiphertext []byte     `gorm:"column:compensation_ciphertext;type:mediumblob;not null"`
	CurrencyCode           string     `gorm:"column:currency_code;size:3;not null;default:CNY"`
	ValidFrom              time.Time  `gorm:"column:valid_from;type:date;not null"`
	ValidTo                *time.Time `gorm:"column:valid_to;type:date"`
	Status                 string     `gorm:"column:status;size:24;not null;default:active"`
	ChangeReasonCode       *string    `gorm:"column:change_reason_code;size:48"`
	ApprovedByMembershipID *uint64    `gorm:"column:approved_by_membership_id"`
	ApprovedAt             *time.Time `gorm:"column:approved_at"`
	EncryptionKeyVersion   string     `gorm:"column:encryption_key_version;size:64;not null;default:v1"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (CompensationRecord) TableName() string { return "compensation_records" }

// Period is one payroll month.
type Period struct {
	TenantID    uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_payroll_period_month,priority:1"`
	ID          uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	YearNo      uint16     `gorm:"column:year_no;not null;uniqueIndex:uq_payroll_period_month,priority:2"`
	MonthNo     uint8      `gorm:"column:month_no;not null;uniqueIndex:uq_payroll_period_month,priority:3"`
	PeriodStart time.Time  `gorm:"column:period_start;type:date;not null"`
	PeriodEnd   time.Time  `gorm:"column:period_end;type:date;not null"`
	PayDate     *time.Time `gorm:"column:pay_date;type:date"`
	Status      string     `gorm:"column:status;size:24;not null;default:open"`
	CreatedAt   time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Period) TableName() string { return "payroll_periods" }

// Run is one calculation run for a period.
type Run struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_payroll_run_number,priority:1"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	PayrollPeriodID         uint64     `gorm:"column:payroll_period_id;not null;uniqueIndex:uq_payroll_run_number,priority:2"`
	RunNo                   uint32     `gorm:"column:run_no;not null;uniqueIndex:uq_payroll_run_number,priority:3"`
	RuleSetID               uint64     `gorm:"column:rule_set_id;not null"`
	CalculatorVersion       string     `gorm:"column:calculator_version;size:64;not null"`
	InputSnapshotCiphertext []byte     `gorm:"column:input_snapshot_ciphertext;type:mediumblob"`
	Status                  string     `gorm:"column:status;size:24;not null;default:queued"`
	StartedAt               *time.Time `gorm:"column:started_at"`
	CompletedAt             *time.Time `gorm:"column:completed_at"`
	ApprovedByMembershipID  *uint64    `gorm:"column:approved_by_membership_id"`
	ApprovedAt              *time.Time `gorm:"column:approved_at"`
	CreatedByMembershipID   uint64     `gorm:"column:created_by_membership_id;not null"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt               time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Run) TableName() string { return "payroll_runs" }

// RunEmployee is one calculated employee inside a run.
type RunEmployee struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_payroll_run_employee,priority:1"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	PayrollRunID            uint64     `gorm:"column:payroll_run_id;not null;uniqueIndex:uq_payroll_run_employee,priority:2"`
	EmploymentID            uint64     `gorm:"column:employment_id;not null;uniqueIndex:uq_payroll_run_employee,priority:3"`
	InputSnapshotCiphertext []byte     `gorm:"column:input_snapshot_ciphertext;type:mediumblob;not null"`
	ResultTotalsCiphertext  []byte     `gorm:"column:result_totals_ciphertext;type:mediumblob"`
	CurrencyCode            string     `gorm:"column:currency_code;size:3;not null;default:CNY"`
	Status                  string     `gorm:"column:status;size:24;not null;default:pending"`
	CalculationErrorCode    *string    `gorm:"column:calculation_error_code;size:64"`
	CalculatedAt            *time.Time `gorm:"column:calculated_at"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt               time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (RunEmployee) TableName() string { return "payroll_run_employees" }

// ResultItem is one component amount inside a run employee.
type ResultItem struct {
	TenantID             uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                   uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	PayrollRunEmployeeID uint64    `gorm:"column:payroll_run_employee_id;not null"`
	ComponentCode        string    `gorm:"column:component_code_snapshot;size:64;not null"`
	ComponentName        string    `gorm:"column:component_name_snapshot;size:128;not null"`
	ComponentType        string    `gorm:"column:component_type;size:32;not null"`
	AmountCiphertext     []byte    `gorm:"column:amount_ciphertext;type:varbinary(1024);not null"`
	CurrencyCode         string    `gorm:"column:currency_code;size:3;not null;default:CNY"`
	CreatedAt            time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (ResultItem) TableName() string { return "payroll_result_items" }

// Payslip is one published monthly payslip.
type Payslip struct {
	TenantID             uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_payslip_run_employee,priority:1"`
	ID                   uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	PayrollRunEmployeeID uint64     `gorm:"column:payroll_run_employee_id;not null;uniqueIndex:uq_payslip_run_employee,priority:2"`
	FileObjectID         *uint64    `gorm:"column:file_object_id"`
	Status               string     `gorm:"column:status;size:24;not null;default:generated"`
	GeneratedAt          time.Time  `gorm:"column:generated_at;not null"`
	PublishedAt          *time.Time `gorm:"column:published_at"`
	ViewedAt             *time.Time `gorm:"column:viewed_at"`
	CreatedAt            time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Payslip) TableName() string { return "payslips" }

// Models returns the payroll models for the embedded development schema.
func Models() []any {
	return []any{&PayStructure{}, &CompensationRecord{}, &Period{}, &Run{}, &RunEmployee{}, &ResultItem{}, &Payslip{}, &RuleSet{}, &RegionalContributionRule{}, &EmployeeStatutoryProfile{}}
}

var _ = types.JSON{}

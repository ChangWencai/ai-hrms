package payroll

import "time"

// Rule set status values.
const (
	RuleSetDraft   = "draft"
	RuleSetActive  = "active"
	RuleSetRetired = "retired"
)

// RuleSet is one versioned payroll calculation rule set.
type RuleSet struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code                   string     `gorm:"column:code;size:64;not null"`
	VersionNo              uint32     `gorm:"column:version_no;not null"`
	RulesJSON              []byte     `gorm:"column:rules_json;type:json;not null"`
	Status                 string     `gorm:"column:status;size:24;not null;default:draft"`
	EffectiveFrom          *time.Time `gorm:"column:effective_from;type:date"`
	EffectiveTo            *time.Time `gorm:"column:effective_to;type:date"`
	ApprovedByMembershipID *uint64    `gorm:"column:approved_by_membership_id"`
	ApprovedAt             *time.Time `gorm:"column:approved_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (RuleSet) TableName() string { return "payroll_rule_sets" }

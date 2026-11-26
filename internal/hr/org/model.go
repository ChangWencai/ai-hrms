// Package org owns legal entities, the department tree, job levels and the
// position catalog. It is the authoritative source for organization structure
// referenced by employee assignments and workflow routing.
package org

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Status values used by organization records.
const (
	StatusActive   = "active"
	StatusInactive = "inactive"
	StatusArchived = "archived"
)

// LegalEntity is a tenant-owned legal employer.
type LegalEntity struct {
	TenantID                 uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_legal_entities_code,priority:1"`
	ID                       uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code                     string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_legal_entities_code,priority:2"`
	Name                     string    `gorm:"column:name;size:255;not null"`
	RegistrationNoCiphertext []byte    `gorm:"column:registration_no_ciphertext;type:varbinary(512)"`
	RegistrationNoLookupHash []byte    `gorm:"column:registration_no_lookup_hash;type:binary(32)"`
	CountryCode              string    `gorm:"column:country_code;size:2;not null;default:CN"`
	Status                   string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt                time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (LegalEntity) TableName() string { return "legal_entities" }

// Department is a node of the tenant department tree.
type Department struct {
	TenantID  uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_departments_code,priority:1"`
	ID        uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ParentID  *uint64    `gorm:"column:parent_id"`
	Code      string     `gorm:"column:code;size:64;not null;uniqueIndex:uq_departments_code,priority:2"`
	Name      string     `gorm:"column:name;size:128;not null"`
	SortOrder int        `gorm:"column:sort_order;not null;default:0"`
	Status    string     `gorm:"column:status;size:24;not null;default:active"`
	ValidFrom time.Time  `gorm:"column:valid_from;type:date;not null"`
	ValidTo   *time.Time `gorm:"column:valid_to;type:date"`
	Version   uint64     `gorm:"column:version;not null;default:1"`
	CreatedAt time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Department) TableName() string { return "departments" }

// JobLevel is a tenant job grade.
type JobLevel struct {
	TenantID  uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_job_levels_code,priority:1"`
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code      string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_job_levels_code,priority:2"`
	Name      string    `gorm:"column:name;size:128;not null"`
	RankOrder int       `gorm:"column:rank_order;not null;default:0"`
	Status    string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (JobLevel) TableName() string { return "job_levels" }

// Position is a catalog job definition, optionally bound to a department.
type Position struct {
	TenantID          uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_positions_code,priority:1"`
	ID                uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	DepartmentID      *uint64   `gorm:"column:department_id"`
	DefaultJobLevelID *uint64   `gorm:"column:default_job_level_id"`
	Code              string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_positions_code,priority:2"`
	Title             string    `gorm:"column:title;size:128;not null"`
	Description       *string   `gorm:"column:description;type:text"`
	Status            string    `gorm:"column:status;size:24;not null;default:active"`
	Version           uint64    `gorm:"column:version;not null;default:1"`
	CreatedAt         time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt         time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Position) TableName() string { return "positions" }

// Models returns the organization models for the embedded development schema.
func Models() []any {
	return []any{&LegalEntity{}, &Department{}, &JobLevel{}, &Position{}}
}

var _ = types.JSON{}

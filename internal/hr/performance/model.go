// Package performance owns review cycles, review templates with weighted
// sections, reviews, per-section ratings and review goals. Ratings and narrative
// text are stored as application-layer ciphertext.
package performance

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Cycle status values.
const (
	CycleDraft  = "draft"
	CycleOpen   = "open"
	CycleClosed = "closed"
)

// Review status values.
const (
	ReviewDraft        = "draft"
	ReviewSubmitted    = "submitted"
	ReviewAcknowledged = "acknowledged"
)

// Review types.
const (
	ReviewSelf    = "self"
	ReviewManager = "manager"
	ReviewPeer    = "peer"
)

// Goal status values.
const (
	GoalDraft = "draft"
	// GoalConfirmed 表示直属主管已确认目标,员工可开始执行。
	GoalConfirmed   = "confirmed"
	GoalCompleted   = "completed"
	GoalNotAchieved = "not_achieved"
)

// Cycle is one performance review period.
type Cycle struct {
	TenantID  uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_performance_cycles_code,priority:1"`
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code      string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_performance_cycles_code,priority:2"`
	Name      string    `gorm:"column:name;size:128;not null"`
	CycleType string    `gorm:"column:cycle_type;size:24;not null"`
	StartsOn  time.Time `gorm:"column:starts_on;type:date;not null"`
	EndsOn    time.Time `gorm:"column:ends_on;type:date;not null"`
	Status    string    `gorm:"column:status;size:24;not null;default:draft"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Cycle) TableName() string { return "performance_cycles" }

// Template is one versioned review form.
type Template struct {
	TenantID     uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_performance_template_version,priority:1"`
	ID           uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code         string     `gorm:"column:code;size:64;not null;uniqueIndex:uq_performance_template_version,priority:2"`
	Name         string     `gorm:"column:name;size:128;not null"`
	VersionNo    uint32     `gorm:"column:version_no;not null;uniqueIndex:uq_performance_template_version,priority:3"`
	TemplateJSON types.JSON `gorm:"column:template_json;type:text;not null"`
	Status       string     `gorm:"column:status;size:24;not null;default:draft"`
	CreatedAt    time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Template) TableName() string { return "performance_templates" }

// TemplateSection is one weighted section of a template.
type TemplateSection struct {
	TenantID    uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_performance_template_section,priority:1"`
	ID          uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	TemplateID  uint64     `gorm:"column:template_id;not null;uniqueIndex:uq_performance_template_section,priority:2"`
	Code        string     `gorm:"column:code;size:64;not null;uniqueIndex:uq_performance_template_section,priority:3"`
	Title       string     `gorm:"column:title;size:128;not null"`
	SectionType string     `gorm:"column:section_type;size:32;not null"`
	Weight      *float64   `gorm:"column:weight;type:decimal(7,4)"`
	SortOrder   uint16     `gorm:"column:sort_order;not null;default:0"`
	ConfigJSON  types.JSON `gorm:"column:config_json;type:text"`
	CreatedAt   time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (TemplateSection) TableName() string { return "performance_template_sections" }

// Review is one participant's review of a subject.
type Review struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_performance_review_participant,priority:1"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	CycleID                 uint64     `gorm:"column:cycle_id;not null;uniqueIndex:uq_performance_review_participant,priority:2"`
	TemplateID              uint64     `gorm:"column:template_id;not null"`
	SubjectEmploymentID     uint64     `gorm:"column:subject_employment_id;not null;uniqueIndex:uq_performance_review_participant,priority:3"`
	ReviewerMembershipID    uint64     `gorm:"column:reviewer_membership_id;not null;uniqueIndex:uq_performance_review_participant,priority:4"`
	ReviewType              string     `gorm:"column:review_type;size:24;not null;uniqueIndex:uq_performance_review_participant,priority:5"`
	Status                  string     `gorm:"column:status;size:24;not null;default:draft"`
	OverallRatingCiphertext []byte     `gorm:"column:overall_rating_ciphertext;type:varbinary(512)"`
	NarrativeCiphertext     []byte     `gorm:"column:narrative_ciphertext;type:mediumblob"`
	SubmittedAt             *time.Time `gorm:"column:submitted_at"`
	AcknowledgedAt          *time.Time `gorm:"column:acknowledged_at"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt               time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Review) TableName() string { return "performance_reviews" }

// Rating is one section rating inside a review.
type Rating struct {
	TenantID           uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_performance_rating_section,priority:1"`
	ID                 uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ReviewID           uint64     `gorm:"column:review_id;not null;uniqueIndex:uq_performance_rating_section,priority:2"`
	SectionID          uint64     `gorm:"column:section_id;not null;uniqueIndex:uq_performance_rating_section,priority:3"`
	RatingCiphertext   []byte     `gorm:"column:rating_ciphertext;type:varbinary(512)"`
	CommentsCiphertext []byte     `gorm:"column:comments_ciphertext;type:mediumblob"`
	EvidenceJSON       types.JSON `gorm:"column:evidence_json;type:text"`
	CreatedAt          time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt          time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Rating) TableName() string { return "performance_ratings" }

// Goal is one objective tracked inside a review.
type Goal struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ReviewID              uint64     `gorm:"column:review_id;not null"`
	Title                 string     `gorm:"column:title;size:255;not null"`
	DescriptionCiphertext []byte     `gorm:"column:description_ciphertext;type:mediumblob"`
	TargetJSON            types.JSON `gorm:"column:target_json;type:text"`
	ResultJSON            types.JSON `gorm:"column:result_json;type:text"`
	Status                string     `gorm:"column:status;size:24;not null;default:draft"`
	SortOrder             uint16     `gorm:"column:sort_order;not null;default:0"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Goal) TableName() string { return "performance_goals" }

// Models returns the performance models for the embedded development schema.
// InterviewNote 是一次绩效面谈记录。
//
// 一次评价可以有多条面谈(例如初谈与复谈),记录只追加不覆盖,
// 因此任何时刻都能回溯谈过的内容与达成的共识。
type InterviewNote struct {
	TenantID                uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                      uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ReviewID                uint64    `gorm:"column:review_id;not null"`
	InterviewedAt           time.Time `gorm:"column:interviewed_at;type:date;not null"`
	InterviewerMembershipID uint64    `gorm:"column:interviewer_membership_id;not null"`
	SummaryCiphertext       []byte    `gorm:"column:summary_ciphertext;type:varbinary(4096)"`
	AgreementsCiphertext    []byte    `gorm:"column:agreements_ciphertext;type:varbinary(4096)"`
	NextStepsCiphertext     []byte    `gorm:"column:next_steps_ciphertext;type:varbinary(4096)"`
	CreatedAt               time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (InterviewNote) TableName() string { return "performance_interview_notes" }

func Models() []any {
	return []any{&Cycle{}, &Template{}, &TemplateSection{}, &Review{}, &Rating{}, &Goal{}, &InterviewNote{}}
}

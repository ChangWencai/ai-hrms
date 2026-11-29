// Package recruitment owns job requisitions, openings, candidates, applications,
// interviews and offers. Candidate contact data and compensation are stored as
// application-layer ciphertext; the API only exposes them to authorized readers.
package recruitment

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Requisition status values.
const (
	RequisitionDraft  = "draft"
	RequisitionOpen   = "open"
	RequisitionClosed = "closed"
)

// Opening status values.
const (
	OpeningDraft  = "draft"
	OpeningOpen   = "open"
	OpeningClosed = "closed"
)

// Candidate status values.
const (
	CandidateActive   = "active"
	CandidateHired    = "hired"
	CandidateArchived = "archived"
)

// Application stages.
const (
	StageApplied   = "applied"
	StageScreening = "screening"
	StageInterview = "interview"
	StageOffer     = "offer"
	StageHired     = "hired"
	StageRejected  = "rejected"
)

// Application status values.
const (
	ApplicationActive   = "active"
	ApplicationHired    = "hired"
	ApplicationRejected = "rejected"
)

// Interview status values.
const (
	InterviewScheduled = "scheduled"
	InterviewCompleted = "completed"
	InterviewCancelled = "cancelled"
)

// Offer status values.
const (
	OfferDraft           = "draft"
	OfferPendingApproval = "pending_approval"
	OfferApproved        = "approved"
	OfferRejected        = "rejected"
	OfferCancelled       = "cancelled"
	OfferIssued          = "issued"
	OfferAccepted        = "accepted"
	OfferDeclined        = "declined"
)

// Requisition is one approved hiring request.
type Requisition struct {
	TenantID                  uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_job_requisitions_no,priority:1"`
	ID                        uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	RequisitionNo             string     `gorm:"column:requisition_no;size:64;not null;uniqueIndex:uq_job_requisitions_no,priority:2"`
	DepartmentID              uint64     `gorm:"column:department_id;not null"`
	PositionID                *uint64    `gorm:"column:position_id"`
	RequestedByMembershipID   uint64     `gorm:"column:requested_by_membership_id;not null"`
	HiringManagerMembershipID *uint64    `gorm:"column:hiring_manager_membership_id"`
	Headcount                 uint16     `gorm:"column:headcount;not null;default:1"`
	TargetStartOn             *time.Time `gorm:"column:target_start_on;type:date"`
	SalaryMinCiphertext       []byte     `gorm:"column:salary_min_ciphertext;type:varbinary(512)"`
	SalaryMaxCiphertext       []byte     `gorm:"column:salary_max_ciphertext;type:varbinary(512)"`
	CurrencyCode              string     `gorm:"column:currency_code;size:3;not null;default:CNY"`
	RequirementsJSON          types.JSON `gorm:"column:requirements_json;type:text"`
	Status                    string     `gorm:"column:status;size:24;not null;default:draft"`
	WorkflowInstanceID        *uint64    `gorm:"column:workflow_instance_id"`
	CreatedAt                 time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                 time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Requisition) TableName() string { return "job_requisitions" }

// Opening is one published hiring opening derived from a requisition.
type Opening struct {
	TenantID      uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_job_openings_no,priority:1"`
	ID            uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	RequisitionID uint64     `gorm:"column:requisition_id;not null"`
	OpeningNo     string     `gorm:"column:opening_no;size:64;not null;uniqueIndex:uq_job_openings_no,priority:2"`
	Title         string     `gorm:"column:title;size:160;not null"`
	Description   *string    `gorm:"column:description;type:text"`
	LocationCode  *string    `gorm:"column:location_code;size:64"`
	ChannelCodes  types.JSON `gorm:"column:channel_codes_json;type:text"`
	Status        string     `gorm:"column:status;size:24;not null;default:draft"`
	PublishedAt   *time.Time `gorm:"column:published_at"`
	ClosedAt      *time.Time `gorm:"column:closed_at"`
	CreatedAt     time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt     time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Opening) TableName() string { return "job_openings" }

// Candidate is one applicant record.
type Candidate struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_candidates_no,priority:1"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	CandidateNo           string    `gorm:"column:candidate_no;size:64;not null;uniqueIndex:uq_candidates_no,priority:2"`
	SourceCode            *string   `gorm:"column:source_code;size:48"`
	Status                string    `gorm:"column:status;size:24;not null;default:active"`
	ConvertedEmployeeID   *uint64   `gorm:"column:converted_employee_id"`
	ConvertedEmploymentID *uint64   `gorm:"column:converted_employment_id"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Candidate) TableName() string { return "candidates" }

// CandidatePrivateProfile holds the encrypted candidate identity.
type CandidatePrivateProfile struct {
	TenantID                 uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                       uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	CandidateID              uint64    `gorm:"column:candidate_id;not null"`
	FullNameCiphertext       []byte    `gorm:"column:full_name_ciphertext;type:varbinary(512);not null"`
	PhoneCiphertext          []byte    `gorm:"column:phone_ciphertext;type:varbinary(512)"`
	PhoneLookupHash          []byte    `gorm:"column:phone_lookup_hash;type:binary(32)"`
	EmailCiphertext          []byte    `gorm:"column:email_ciphertext;type:varbinary(512)"`
	EmailLookupHash          []byte    `gorm:"column:email_lookup_hash;type:binary(32)"`
	CurrentCompanyCiphertext []byte    `gorm:"column:current_company_ciphertext;type:varbinary(512)"`
	CurrentTitleCiphertext   []byte    `gorm:"column:current_title_ciphertext;type:varbinary(512)"`
	EncryptionKeyVersion     *string   `gorm:"column:encryption_key_version;size:64"`
	CreatedAt                time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (CandidatePrivateProfile) TableName() string { return "candidate_private_profiles" }

// Application is one candidate application to an opening.
type Application struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_applications_no,priority:1"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ApplicationNo         string    `gorm:"column:application_no;size:64;not null;uniqueIndex:uq_applications_no,priority:2"`
	CandidateID           uint64    `gorm:"column:candidate_id;not null"`
	JobOpeningID          uint64    `gorm:"column:job_opening_id;not null"`
	StageCode             string    `gorm:"column:stage_code;size:48;not null;default:applied"`
	Status                string    `gorm:"column:status;size:24;not null;default:active"`
	AppliedAt             time.Time `gorm:"column:applied_at;not null"`
	DispositionReasonCode *string   `gorm:"column:disposition_reason_code;size:48"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Application) TableName() string { return "applications" }

// Interview is one scheduled interview round.
type Interview struct {
	TenantID             uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                   uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ApplicationID        uint64    `gorm:"column:application_id;not null"`
	InterviewRound       uint16    `gorm:"column:interview_round;not null"`
	InterviewType        string    `gorm:"column:interview_type;size:32;not null"`
	ScheduledStart       time.Time `gorm:"column:scheduled_start;not null"`
	ScheduledEnd         time.Time `gorm:"column:scheduled_end;not null"`
	Timezone             string    `gorm:"column:timezone;size:64;not null"`
	Status               string    `gorm:"column:status;size:24;not null;default:scheduled"`
	MeetingRefCiphertext []byte    `gorm:"column:meeting_ref_ciphertext;type:varbinary(1024)"`
	CreatedAt            time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Interview) TableName() string { return "interviews" }

// InterviewFeedback is one interviewer's structured feedback.
type InterviewFeedback struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_interview_feedback_reviewer,priority:1"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	InterviewID             uint64     `gorm:"column:interview_id;not null;uniqueIndex:uq_interview_feedback_reviewer,priority:2"`
	InterviewerMembershipID uint64     `gorm:"column:interviewer_membership_id;not null;uniqueIndex:uq_interview_feedback_reviewer,priority:3"`
	RecommendationCode      *string    `gorm:"column:recommendation_code;size:32"`
	FeedbackCiphertext      []byte     `gorm:"column:feedback_ciphertext;type:mediumblob"`
	EvidenceCiphertext      []byte     `gorm:"column:evidence_ciphertext;type:mediumblob"`
	SubmittedAt             *time.Time `gorm:"column:submitted_at"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt               time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (InterviewFeedback) TableName() string { return "interview_feedback" }

// Offer is one employment offer.
type Offer struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_offers_no,priority:1"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	ApplicationID          uint64     `gorm:"column:application_id;not null;uniqueIndex:uq_offers_no,priority:2"`
	OfferNo                string     `gorm:"column:offer_no;size:64;not null;uniqueIndex:uq_offers_no,priority:3"`
	Status                 string     `gorm:"column:status;size:24;not null;default:draft"`
	CompensationCiphertext []byte     `gorm:"column:compensation_ciphertext;type:mediumblob"`
	CurrencyCode           string     `gorm:"column:currency_code;size:3;not null;default:CNY"`
	IssuedAt               *time.Time `gorm:"column:issued_at"`
	ExpiresAt              *time.Time `gorm:"column:expires_at"`
	RespondedAt            *time.Time `gorm:"column:responded_at"`
	FileObjectID           *uint64    `gorm:"column:file_object_id"`
	WorkflowInstanceID     *uint64    `gorm:"column:workflow_instance_id"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Offer) TableName() string { return "offers" }

// Models returns the recruitment models for the embedded development schema.
func Models() []any {
	return []any{&Requisition{}, &Opening{}, &Candidate{}, &CandidatePrivateProfile{}, &Application{}, &Interview{}, &InterviewFeedback{}, &Offer{}, &CandidateDocument{}, &EmploymentDocument{}, &ResumeParseResult{}}
}

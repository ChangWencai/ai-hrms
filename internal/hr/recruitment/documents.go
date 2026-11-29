package recruitment

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"gorm.io/gorm"
)

// FileObjectDirectory verifies that a stored object exists for document links.
// The knowledge domain owns file objects and implements this interface.
type FileObjectDirectory interface {
	FileObjectExists(ctx context.Context, tenantID, fileObjectID uint64) error
}

// Document and parse status values.
const (
	DocumentUploaded = "uploaded"
	DocumentActive   = "active"
	ParsePending     = "pending"
	ParseCompleted   = "completed"
	ParseReviewed    = "reviewed"
	ParseFailed      = "failed"
)

// CandidateDocument links a stored file to a candidate (for example a resume).
type CandidateDocument struct {
	TenantID        uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID              uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	CandidateID     uint64    `gorm:"column:candidate_id;not null"`
	FileObjectID    uint64    `gorm:"column:file_object_id;not null"`
	DocumentType    string    `gorm:"column:document_type;size:32;not null;default:resume"`
	SourcePageCount *uint16   `gorm:"column:source_page_count"`
	Status          string    `gorm:"column:status;size:24;not null;default:uploaded"`
	CreatedAt       time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (CandidateDocument) TableName() string { return "candidate_documents" }

// EmploymentDocument links a stored file to an employment (contracts, certificates).
type EmploymentDocument struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID          uint64     `gorm:"column:employment_id;not null"`
	FileObjectID          uint64     `gorm:"column:file_object_id;not null"`
	DocumentType          string     `gorm:"column:document_type;size:48;not null"`
	DocumentNoCiphertext  []byte     `gorm:"column:document_no_ciphertext;type:varbinary(512)"`
	SignedOn              *time.Time `gorm:"column:signed_on;type:date"`
	ValidFrom             *time.Time `gorm:"column:valid_from;type:date"`
	ValidTo               *time.Time `gorm:"column:valid_to;type:date"`
	Status                string     `gorm:"column:status;size:24;not null;default:active"`
	RenewedFromDocumentID *uint64    `gorm:"column:renewed_from_document_id"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (EmploymentDocument) TableName() string { return "employment_documents" }

// ResumeParseResult records one structured extraction from a resume.
type ResumeParseResult struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	CandidateDocumentID    uint64     `gorm:"column:candidate_document_id;not null"`
	ParserVersion          string     `gorm:"column:parser_version;size:64;not null"`
	ModelCode              *string    `gorm:"column:model_code;size:96"`
	Status                 string     `gorm:"column:status;size:24;not null"`
	ParsedDataCiphertext   []byte     `gorm:"column:parsed_data_ciphertext;type:mediumblob"`
	EvidenceCiphertext     []byte     `gorm:"column:evidence_ciphertext;type:mediumblob"`
	Confidence             *float64   `gorm:"column:confidence;type:decimal(5,4)"`
	ReviewedByMembershipID *uint64    `gorm:"column:reviewed_by_membership_id"`
	ReviewedAt             *time.Time `gorm:"column:reviewed_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (ResumeParseResult) TableName() string { return "resume_parse_results" }

// CandidateDocumentView is the API projection of a candidate document.
type CandidateDocumentView struct {
	DocumentID   string    `json:"documentId"`
	CandidateID  string    `json:"candidateId"`
	FileObjectID string    `json:"fileObjectId"`
	DocumentType string    `json:"documentType"`
	Status       string    `json:"status"`
	PageCount    *uint16   `json:"pageCount,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// EmploymentDocumentView is the API projection of an employment document.
type EmploymentDocumentView struct {
	DocumentID   string  `json:"documentId"`
	EmploymentID string  `json:"employmentId"`
	FileObjectID string  `json:"fileObjectId"`
	DocumentType string  `json:"documentType"`
	DocumentNo   string  `json:"documentNo,omitempty"`
	SignedOn     *string `json:"signedOn,omitempty"`
	ValidFrom    *string `json:"validFrom,omitempty"`
	ValidTo      *string `json:"validTo,omitempty"`
	Status       string  `json:"status"`
	ExpiringSoon bool    `json:"expiringSoon"`
	// RenewedFrom 指向被续签的前一份合同(仅续签产生的记录有值)。
	RenewedFrom string `json:"renewedFrom,omitempty"`
}

// ResumeParseView is the API projection of one parse result.
type ResumeParseView struct {
	ParseID             string     `json:"parseId"`
	CandidateDocumentID string     `json:"candidateDocumentId"`
	ParserVersion       string     `json:"parserVersion"`
	ModelCode           *string    `json:"modelCode,omitempty"`
	Status              string     `json:"status"`
	Confidence          *float64   `json:"confidence,omitempty"`
	ParsedData          string     `json:"parsedData,omitempty"`
	Evidence            string     `json:"evidence,omitempty"`
	ReviewedAt          *time.Time `json:"reviewedAt,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
}

// AttachCandidateDocumentInput links a stored file to a candidate.
type AttachCandidateDocumentInput struct {
	CandidateID  uint64
	FileObjectID uint64
	DocumentType string
	PageCount    *uint16
}

// AttachCandidateDocument stores a candidate document link.
func (s *Service) AttachCandidateDocument(ctx context.Context, input AttachCandidateDocumentInput) (CandidateDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CandidateDocumentView{}, err
	}
	if input.CandidateID == 0 || input.FileObjectID == 0 {
		return CandidateDocumentView{}, apperr.Validation(apperr.FieldError{Field: "candidateId", Code: "REQUIRED", Message: "候选人与文件标识不能为空。"})
	}
	documentType := strings.TrimSpace(input.DocumentType)
	if documentType == "" {
		documentType = "resume"
	}
	if len(documentType) > 32 {
		return CandidateDocumentView{}, apperr.Validation(apperr.FieldError{Field: "documentType", Code: "INVALID_TYPE", Message: "文档类型不超过 32 个字符。"})
	}
	if _, _, err := s.store.CandidateByID(ctx, actor.TenantID, input.CandidateID); err != nil {
		return CandidateDocumentView{}, apperr.From(err)
	}
	if s.files != nil {
		if checkErr := s.files.FileObjectExists(ctx, actor.TenantID, input.FileObjectID); checkErr != nil {
			return CandidateDocumentView{}, apperr.From(checkErr)
		}
	}
	id, err := s.store.NewID()
	if err != nil {
		return CandidateDocumentView{}, apperr.Internal
	}
	record := CandidateDocument{
		TenantID: actor.TenantID, ID: id, CandidateID: input.CandidateID,
		FileObjectID: input.FileObjectID, DocumentType: documentType,
		Status: DocumentUploaded, SourcePageCount: input.PageCount,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateCandidateDocument(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.candidate_document.create", "candidate_document", id)
	})
	if err != nil {
		return CandidateDocumentView{}, apperr.From(err)
	}
	return candidateDocumentView(record), nil
}

// ListCandidateDocuments lists documents of one candidate.
func (s *Service) ListCandidateDocuments(ctx context.Context, candidateID uint64) ([]CandidateDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.CandidateDocuments(ctx, actor.TenantID, candidateID, 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]CandidateDocumentView, 0, len(records))
	for _, record := range records {
		views = append(views, candidateDocumentView(record))
	}
	return views, nil
}

// AttachEmploymentDocumentInput links a stored file to an employment.
type AttachEmploymentDocumentInput struct {
	EmploymentID uint64
	FileObjectID uint64
	DocumentType string
	DocumentNo   string
	SignedOn     string
	ValidFrom    string
	ValidTo      string
}

// AttachEmploymentDocument stores an employment document link.
func (s *Service) AttachEmploymentDocument(ctx context.Context, input AttachEmploymentDocumentInput) (EmploymentDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EmploymentDocumentView{}, err
	}
	if input.EmploymentID == 0 || input.FileObjectID == 0 {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "REQUIRED", Message: "用工关系与文件标识不能为空。"})
	}
	documentType := strings.TrimSpace(input.DocumentType)
	if documentType == "" || len(documentType) > 48 {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "documentType", Code: "INVALID_TYPE", Message: "文档类型不能为空且不超过 48 个字符。"})
	}
	signedOn, err := optionalDate(input.SignedOn)
	if err != nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "signedOn", Code: "INVALID_DATE", Message: "签署日期格式应为 YYYY-MM-DD。"})
	}
	validFrom, err := optionalDate(input.ValidFrom)
	if err != nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	validTo, err := optionalDate(input.ValidTo)
	if err != nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_DATE", Message: "到期日期格式应为 YYYY-MM-DD。"})
	}
	if validFrom != nil && validTo != nil && !validTo.After(*validFrom) {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_PERIOD", Message: "到期日期必须晚于生效日期。"})
	}
	if s.files != nil {
		if checkErr := s.files.FileObjectExists(ctx, actor.TenantID, input.FileObjectID); checkErr != nil {
			return EmploymentDocumentView{}, apperr.From(checkErr)
		}
	}
	id, err := s.store.NewID()
	if err != nil {
		return EmploymentDocumentView{}, apperr.Internal
	}
	record := EmploymentDocument{
		TenantID: actor.TenantID, ID: id, EmploymentID: input.EmploymentID,
		FileObjectID: input.FileObjectID, DocumentType: documentType,
		SignedOn: signedOn, ValidFrom: validFrom, ValidTo: validTo, Status: DocumentActive,
	}
	if number := strings.TrimSpace(input.DocumentNo); number != "" {
		ciphertext, cipherErr := s.cipher.EncryptString(number)
		if cipherErr != nil {
			return EmploymentDocumentView{}, apperr.Internal
		}
		record.DocumentNoCiphertext = ciphertext
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateEmploymentDocument(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.employment_document.create", "employment_document", id)
	})
	if err != nil {
		return EmploymentDocumentView{}, apperr.From(err)
	}
	return s.employmentDocumentView(record), nil
}

// ListEmploymentDocuments lists documents of one employment.
func (s *Service) ListEmploymentDocuments(ctx context.Context, employmentID uint64) ([]EmploymentDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.EmploymentDocuments(ctx, actor.TenantID, employmentID, 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]EmploymentDocumentView, 0, len(records))
	for _, record := range records {
		views = append(views, s.employmentDocumentView(record))
	}
	return views, nil
}

// ListExpiringEmploymentDocuments lists documents expiring within the window.
func (s *Service) ListExpiringEmploymentDocuments(ctx context.Context, withinDays int) ([]EmploymentDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if withinDays <= 0 || withinDays > 365 {
		withinDays = 60
	}
	deadline := s.now().UTC().AddDate(0, 0, withinDays)
	records, err := s.store.ExpiringEmploymentDocuments(ctx, actor.TenantID, deadline)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]EmploymentDocumentView, 0, len(records))
	for _, record := range records {
		views = append(views, s.employmentDocumentView(record))
	}
	return views, nil
}

// RecordResumeParseInput stores a parsing outcome for a candidate document.
type RecordResumeParseInput struct {
	CandidateDocumentID uint64
	ParserVersion       string
	ModelCode           string
	ParsedData          string
	Evidence            string
	Confidence          *float64
}

// RecordResumeParse stores a completed parse result.
func (s *Service) RecordResumeParse(ctx context.Context, input RecordResumeParseInput) (ResumeParseView, error) {
	if strings.TrimSpace(input.ParserVersion) == resumeExtractorVersion {
		return ResumeParseView{}, apperr.Validation(apperr.FieldError{Field: "parserVersion", Code: "RESERVED_VERSION", Message: "该解析器版本保留给系统自动提取。"})
	}
	return s.recordResumeParse(ctx, input)
}

func (s *Service) recordResumeParse(ctx context.Context, input RecordResumeParseInput) (ResumeParseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ResumeParseView{}, err
	}
	if input.CandidateDocumentID == 0 {
		return ResumeParseView{}, apperr.Validation(apperr.FieldError{Field: "candidateDocumentId", Code: "REQUIRED", Message: "需要指定候选人文档。"})
	}
	parserVersion := strings.TrimSpace(input.ParserVersion)
	if parserVersion == "" || len(parserVersion) > 64 {
		return ResumeParseView{}, apperr.Validation(apperr.FieldError{Field: "parserVersion", Code: "INVALID_VERSION", Message: "解析器版本不能为空且不超过 64 个字符。"})
	}
	if strings.TrimSpace(input.ParsedData) == "" {
		return ResumeParseView{}, apperr.Validation(apperr.FieldError{Field: "parsedData", Code: "REQUIRED", Message: "解析结果不能为空。"})
	}
	if input.Confidence != nil && (*input.Confidence < 0 || *input.Confidence > 1) {
		return ResumeParseView{}, apperr.Validation(apperr.FieldError{Field: "confidence", Code: "INVALID_CONFIDENCE", Message: "置信度必须在 0 到 1 之间。"})
	}
	if _, err := s.store.CandidateDocumentByID(ctx, actor.TenantID, input.CandidateDocumentID); err != nil {
		return ResumeParseView{}, apperr.From(err)
	}
	id, err := s.store.NewID()
	if err != nil {
		return ResumeParseView{}, apperr.Internal
	}
	record := ResumeParseResult{
		TenantID: actor.TenantID, ID: id, CandidateDocumentID: input.CandidateDocumentID,
		ParserVersion: parserVersion, Status: ParseCompleted, Confidence: input.Confidence,
	}
	if model := strings.TrimSpace(input.ModelCode); model != "" {
		record.ModelCode = &model
	}
	if parsed, cipherErr := s.cipher.EncryptString(input.ParsedData); cipherErr == nil {
		record.ParsedDataCiphertext = parsed
	} else {
		return ResumeParseView{}, apperr.Internal
	}
	if evidence := strings.TrimSpace(input.Evidence); evidence != "" {
		if encrypted, cipherErr := s.cipher.EncryptString(evidence); cipherErr == nil {
			record.EvidenceCiphertext = encrypted
		} else {
			return ResumeParseView{}, apperr.Internal
		}
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if parserVersion == resumeExtractorVersion {
			if err := s.store.lockResumeAttachment(tx, actor.TenantID, input.CandidateDocumentID); err != nil {
				return err
			}
			prior, found, err := s.store.privateResumeParse(tx, actor.TenantID, input.CandidateDocumentID)
			if err != nil {
				return err
			}
			if found {
				record = prior
				return nil
			}
		}
		if createErr := s.store.CreateResumeParse(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.resume_parse.create", "resume_parse_result", id)
	})
	if err != nil {
		return ResumeParseView{}, apperr.From(err)
	}
	return s.resumeParseView(record), nil
}

// ListResumeParses lists parse results of one candidate document.
func (s *Service) ListResumeParses(ctx context.Context, candidateDocumentID uint64) ([]ResumeParseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.ResumeParses(ctx, actor.TenantID, candidateDocumentID, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]ResumeParseView, 0, len(records))
	for _, record := range records {
		views = append(views, s.resumeParseView(record))
	}
	return views, nil
}

// ReviewResumeParse marks a parse result as reviewed by a human.
func (s *Service) ReviewResumeParse(ctx context.Context, parseID uint64) (ResumeParseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ResumeParseView{}, err
	}
	record, err := s.store.ResumeParseByID(ctx, actor.TenantID, parseID)
	if err != nil {
		return ResumeParseView{}, apperr.From(err)
	}
	if record.Status == ParseReviewed {
		return s.resumeParseView(record), nil
	}
	now := s.now().UTC()
	membershipID := actor.MembershipID
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateResumeParse(tx, actor.TenantID, parseID, map[string]any{
			"status": ParseReviewed, "reviewed_by_membership_id": membershipID, "reviewed_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.resume_parse.review", "resume_parse_result", parseID)
	})
	if err != nil {
		return ResumeParseView{}, apperr.From(err)
	}
	record.Status = ParseReviewed
	record.ReviewedByMembershipID = &membershipID
	record.ReviewedAt = &now
	return s.resumeParseView(record), nil
}

func candidateDocumentView(record CandidateDocument) CandidateDocumentView {
	return CandidateDocumentView{
		DocumentID:   ids.Encode(ids.CandidateDocument, record.ID),
		CandidateID:  ids.Encode(ids.Candidate, record.CandidateID),
		FileObjectID: ids.Encode(ids.FileObject, record.FileObjectID),
		DocumentType: record.DocumentType, Status: record.Status,
		PageCount: record.SourcePageCount, CreatedAt: record.CreatedAt,
	}
}

func (s *Service) employmentDocumentView(record EmploymentDocument) EmploymentDocumentView {
	view := EmploymentDocumentView{
		DocumentID:   ids.Encode(ids.EmploymentDocument, record.ID),
		EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		FileObjectID: ids.Encode(ids.FileObject, record.FileObjectID),
		DocumentType: record.DocumentType, Status: record.Status,
		RenewedFrom: renewedFromRef(record.RenewedFromDocumentID),
	}
	if len(record.DocumentNoCiphertext) > 0 {
		if number, decryptErr := s.cipher.DecryptString(record.DocumentNoCiphertext); decryptErr == nil {
			view.DocumentNo = number
		}
	}
	if record.SignedOn != nil {
		formatted := record.SignedOn.Format("2006-01-02")
		view.SignedOn = &formatted
	}
	if record.ValidFrom != nil {
		formatted := record.ValidFrom.Format("2006-01-02")
		view.ValidFrom = &formatted
	}
	if record.ValidTo != nil {
		formatted := record.ValidTo.Format("2006-01-02")
		view.ValidTo = &formatted
		view.ExpiringSoon = !record.ValidTo.After(s.now().UTC().AddDate(0, 0, 60))
	}
	return view
}

func (s *Service) resumeParseView(record ResumeParseResult) ResumeParseView {
	view := ResumeParseView{
		ParseID:             ids.Encode(ids.ResumeParse, record.ID),
		CandidateDocumentID: ids.Encode(ids.CandidateDocument, record.CandidateDocumentID),
		ParserVersion:       record.ParserVersion, ModelCode: record.ModelCode,
		Status: record.Status, Confidence: record.Confidence,
		ReviewedAt: record.ReviewedAt, CreatedAt: record.CreatedAt,
	}
	if len(record.ParsedDataCiphertext) > 0 {
		if parsed, decryptErr := s.cipher.DecryptString(record.ParsedDataCiphertext); decryptErr == nil {
			view.ParsedData = parsed
		}
	}
	if len(record.EvidenceCiphertext) > 0 {
		if evidence, err := s.cipher.DecryptString(record.EvidenceCiphertext); err == nil {
			view.Evidence = evidence
		}
	}
	return view
}

// RenewEmploymentDocumentInput 描述一次合同续签。
type RenewEmploymentDocumentInput struct {
	FileObjectID uint64
	DocumentNo   string
	SignedOn     string
	ValidFrom    string
	ValidTo      string
}

// RenewEmploymentDocument 为既有合同创建续签记录。
//
// 旧文档关闭(状态 renewed,到期日为新生效日前一天),新文档记录
// renewed_from_document_id 指向旧文档,形成可回溯的续签链。
func (s *Service) RenewEmploymentDocument(ctx context.Context, documentID uint64, input RenewEmploymentDocumentInput) (EmploymentDocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EmploymentDocumentView{}, err
	}
	authorizer, ok := s.identity.(authz.Authorizer)
	if !ok {
		return EmploymentDocumentView{}, apperr.PermissionDenied
	}
	if err := authorizer.Authorize(ctx, string(permission.EmployeeContractWrite)); err != nil {
		return EmploymentDocumentView{}, err
	}
	previous, err := s.store.EmploymentDocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return EmploymentDocumentView{}, apperr.From(err)
	}
	if err := s.authorizeContractEmployment(ctx, previous.EmploymentID); err != nil {
		return EmploymentDocumentView{}, err
	}
	if previous.DocumentType != "contract" && previous.DocumentType != "labor_contract" {
		return EmploymentDocumentView{}, apperr.InvalidState.WithDetail("只有合同文档可以续签。")
	}
	if previous.Status != DocumentActive {
		return EmploymentDocumentView{}, apperr.InvalidState.WithDetail("只有生效中的文档可以续签。")
	}
	if documentID == 0 {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "documentId", Code: "REQUIRED", Message: "文档标识不能为空。"})
	}
	validFrom, dateErr := optionalDate(input.ValidFrom)
	if dateErr != nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	if validFrom == nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "REQUIRED", Message: "续签必须填写新生效日期。"})
	}
	validTo, dateErr := optionalDate(input.ValidTo)
	if dateErr != nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_DATE", Message: "到期日期格式应为 YYYY-MM-DD。"})
	}
	if validTo == nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "REQUIRED", Message: "续签必须填写新到期日期。"})
	}
	if !validTo.After(*validFrom) {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_PERIOD", Message: "到期日期必须晚于生效日期。"})
	}
	signedOn, dateErr := optionalDate(input.SignedOn)
	if dateErr != nil {
		return EmploymentDocumentView{}, apperr.Validation(apperr.FieldError{Field: "signedOn", Code: "INVALID_DATE", Message: "签署日期格式应为 YYYY-MM-DD。"})
	}
	fileObjectID := input.FileObjectID
	if fileObjectID == 0 {
		fileObjectID = previous.FileObjectID
	}
	if s.files != nil {
		if checkErr := s.files.FileObjectExists(ctx, actor.TenantID, fileObjectID); checkErr != nil {
			return EmploymentDocumentView{}, apperr.From(checkErr)
		}
	}
	documentNo := strings.TrimSpace(input.DocumentNo)
	if documentNo == "" && len(previous.DocumentNoCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(previous.DocumentNoCiphertext); decryptErr == nil {
			documentNo = plain + "-续签"
		}
	}
	newID, err := s.store.NewID()
	if err != nil {
		return EmploymentDocumentView{}, apperr.Internal
	}
	var sealedNo []byte
	if documentNo != "" {
		sealedNo, err = s.cipher.EncryptString(documentNo)
		if err != nil {
			return EmploymentDocumentView{}, apperr.Internal
		}
	}
	previousID := previous.ID
	record := EmploymentDocument{
		TenantID: actor.TenantID, ID: newID, EmploymentID: previous.EmploymentID,
		FileObjectID: fileObjectID, DocumentType: previous.DocumentType,
		DocumentNoCiphertext: sealedNo, SignedOn: signedOn,
		ValidFrom: validFrom, ValidTo: validTo, Status: "active",
		RenewedFromDocumentID: &previousID,
	}
	closedOn := validFrom.AddDate(0, 0, -1)
	if previous.ValidFrom != nil && !closedOn.After(*previous.ValidFrom) {
		closedOn = *previous.ValidFrom
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if closeErr := s.store.CloseEmploymentDocumentForRenewal(tx, actor.TenantID, previous.ID, closedOn); closeErr != nil {
			return closeErr
		}
		if createErr := s.store.CreateEmploymentDocument(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.employment_document.renew", "employment_document", newID)
	})
	if err != nil {
		return EmploymentDocumentView{}, apperr.From(err)
	}
	return s.employmentDocumentView(record), nil
}

// renewedFromRef encodes the optional predecessor document reference.
func renewedFromRef(value *uint64) string {
	if value == nil {
		return ""
	}
	return ids.Encode(ids.EmploymentDocument, *value)
}

// authorizeContractEmployment applies the employee data scope to the stored document owner.
func (s *Service) authorizeContractEmployment(ctx context.Context, employmentID uint64) error {
	directory, ok := s.hire.(interface {
		ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error)
		EmploymentSnapshot(context.Context, uint64) (employee.EmploymentSnapshot, error)
	})
	if !ok {
		return apperr.PermissionDenied
	}
	scope, err := directory.ScopedEmployeeIDs(ctx)
	if err != nil {
		return apperr.From(err)
	}
	if scope == nil {
		return nil
	}
	employment, err := directory.EmploymentSnapshot(ctx, employmentID)
	if err != nil {
		return apperr.From(err)
	}
	if _, allowed := scope[employment.EmployeeID]; !allowed {
		return apperr.NotFound
	}
	return nil
}

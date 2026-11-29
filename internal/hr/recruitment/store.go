package recruitment

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store provides tenant-scoped recruitment persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a recruitment store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("recruitment store requires a database and ID generator")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// NewID allocates an internal identifier.
func (s *Store) NewID() (uint64, error) { return s.nextID() }

// DB exposes the database for transaction composition inside the domain.
func (s *Store) DB() *gorm.DB { return s.db }

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// ---------------------------------------------------------------- requisitions

// CreateRequisition inserts a requisition.
func (s *Store) CreateRequisition(tx *gorm.DB, record Requisition) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create job requisition")
	}
	return nil
}

// RequisitionByID loads one requisition.
func (s *Store) RequisitionByID(ctx context.Context, tenantID, id uint64) (Requisition, error) {
	return s.requisition(s.db.WithContext(ctx), tenantID, id)
}

// RequisitionByIDTx loads one requisition inside a transaction.
func (s *Store) RequisitionByIDTx(tx *gorm.DB, tenantID, id uint64) (Requisition, error) {
	return s.requisition(tx, tenantID, id)
}

func (s *Store) requisition(db *gorm.DB, tenantID, id uint64) (Requisition, error) {
	var record Requisition
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Requisition{}, apperr.NotFound
	}
	if err != nil {
		return Requisition{}, errors.New("could not read job requisition")
	}
	return record, nil
}

// Requisitions lists requisitions filtered by status.
func (s *Store) Requisitions(ctx context.Context, tenantID uint64, status string, limit int) ([]Requisition, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var records []Requisition
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list job requisitions")
	}
	return records, nil
}

// UpdateRequisition applies a partial update.
func (s *Store) UpdateRequisition(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Requisition{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update job requisition")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- openings

// CreateOpening inserts an opening.
func (s *Store) CreateOpening(tx *gorm.DB, record Opening) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create job opening")
	}
	return nil
}

// OpeningByRequisition loads the opening of a requisition.
func (s *Store) OpeningByRequisition(ctx context.Context, tx *gorm.DB, tenantID, requisitionID uint64) (Opening, error) {
	var record Opening
	err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND requisition_id = ?", tenantID, requisitionID).
		Order("id ASC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Opening{}, apperr.NotFound
	}
	if err != nil {
		return Opening{}, errors.New("could not read job opening")
	}
	return record, nil
}

// ---------------------------------------------------------------- candidates

// CreateCandidate inserts a candidate with its encrypted private profile.
func (s *Store) CreateCandidate(tx *gorm.DB, candidate Candidate, profile CandidatePrivateProfile) error {
	if err := s.conn(tx).Create(&candidate).Error; err != nil {
		return errors.New("could not create candidate")
	}
	if err := s.conn(tx).Create(&profile).Error; err != nil {
		return errors.New("could not create candidate profile")
	}
	return nil
}

// CandidateByID loads one candidate with its profile.
func (s *Store) CandidateByID(ctx context.Context, tenantID, id uint64) (Candidate, CandidatePrivateProfile, error) {
	var candidate Candidate
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&candidate).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Candidate{}, CandidatePrivateProfile{}, apperr.NotFound
	}
	if err != nil {
		return Candidate{}, CandidatePrivateProfile{}, errors.New("could not read candidate")
	}
	var profile CandidatePrivateProfile
	if profileErr := s.db.WithContext(ctx).
		Where("tenant_id = ? AND candidate_id = ?", tenantID, id).First(&profile).Error; profileErr != nil {
		return Candidate{}, CandidatePrivateProfile{}, errors.New("could not read candidate profile")
	}
	return candidate, profile, nil
}

// Candidates lists candidates newest first.
func (s *Store) Candidates(ctx context.Context, tenantID uint64, status string, limit int) ([]Candidate, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var records []Candidate
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list candidates")
	}
	return records, nil
}

// ProfilesByCandidates loads the private profiles of several candidates.
func (s *Store) ProfilesByCandidates(ctx context.Context, tenantID uint64, candidateIDs []uint64) (map[uint64]CandidatePrivateProfile, error) {
	result := map[uint64]CandidatePrivateProfile{}
	if len(candidateIDs) == 0 {
		return result, nil
	}
	var records []CandidatePrivateProfile
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND candidate_id IN ?", tenantID, candidateIDs).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not read candidate profiles")
	}
	for _, record := range records {
		result[record.CandidateID] = record
	}
	return result, nil
}

// ---------------------------------------------------------------- applications

// CreateApplication inserts an application.
func (s *Store) CreateApplication(tx *gorm.DB, record Application) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create application")
	}
	return nil
}

// ApplicationByID loads one application.
func (s *Store) ApplicationByID(ctx context.Context, tenantID, id uint64) (Application, error) {
	return s.application(s.db.WithContext(ctx), tenantID, id)
}

// ApplicationByIDTx loads one application inside a transaction.
func (s *Store) ApplicationByIDTx(tx *gorm.DB, tenantID, id uint64) (Application, error) {
	return s.application(tx, tenantID, id)
}

func (s *Store) application(db *gorm.DB, tenantID, id uint64) (Application, error) {
	var record Application
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Application{}, apperr.NotFound
	}
	if err != nil {
		return Application{}, errors.New("could not read application")
	}
	return record, nil
}

// ActiveApplicationExists reports an existing active application for a candidate
// and opening.
func (s *Store) ActiveApplicationExists(ctx context.Context, tx *gorm.DB, tenantID, candidateID, openingID uint64) (bool, error) {
	var count int64
	err := s.conn(tx).WithContext(ctx).Model(&Application{}).
		Where("tenant_id = ? AND candidate_id = ? AND job_opening_id = ? AND status = ?",
			tenantID, candidateID, openingID, ApplicationActive).
		Count(&count).Error
	if err != nil {
		return false, errors.New("could not check existing applications")
	}
	return count > 0, nil
}

// Applications lists applications with optional filters.
func (s *Store) Applications(ctx context.Context, tenantID uint64, openingID, candidateID uint64, stage string, limit int) ([]Application, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if openingID != 0 {
		query = query.Where("job_opening_id = ?", openingID)
	}
	if candidateID != 0 {
		query = query.Where("candidate_id = ?", candidateID)
	}
	if stage != "" {
		query = query.Where("stage_code = ?", stage)
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var records []Application
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list applications")
	}
	return records, nil
}

// UpdateApplication applies a partial update.
func (s *Store) UpdateApplication(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Application{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update application")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ---------------------------------------------------------------- interviews

// CreateInterview inserts an interview.
func (s *Store) CreateInterview(tx *gorm.DB, record Interview) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create interview")
	}
	return nil
}

// InterviewsByApplication lists interviews of one application.
func (s *Store) InterviewsByApplication(ctx context.Context, tenantID, applicationID uint64) ([]Interview, error) {
	var records []Interview
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND application_id = ?", tenantID, applicationID).
		Order("interview_round ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list interviews")
	}
	return records, nil
}

// InterviewByID loads one interview.
func (s *Store) InterviewByID(ctx context.Context, tenantID, id uint64) (Interview, error) {
	var record Interview
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Interview{}, apperr.NotFound
	}
	if err != nil {
		return Interview{}, errors.New("could not read interview")
	}
	return record, nil
}

// UpdateInterview applies a partial update.
func (s *Store) UpdateInterview(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Interview{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update interview")
	}
	return nil
}

// CreateFeedback inserts interview feedback.
func (s *Store) CreateFeedback(tx *gorm.DB, record InterviewFeedback) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create interview feedback")
	}
	return nil
}

// FeedbackByInterview lists feedback of one interview.
func (s *Store) FeedbackByInterview(ctx context.Context, tenantID, interviewID uint64) ([]InterviewFeedback, error) {
	var records []InterviewFeedback
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND interview_id = ?", tenantID, interviewID).
		Order("created_at ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list interview feedback")
	}
	return records, nil
}

// ---------------------------------------------------------------- offers

const applicationOffersLimit = 50

// OffersByApplication loads only fields needed for the bounded list projection.
func (s *Store) OffersByApplication(ctx context.Context, tenantID, applicationID uint64) ([]Offer, error) {
	var records []Offer
	if err := s.db.WithContext(ctx).
		Select("id", "application_id", "offer_no", "status", "currency_code", "issued_at", "expires_at", "responded_at", "workflow_instance_id", "created_at").
		Where("tenant_id = ? AND application_id = ?", tenantID, applicationID).
		Order("created_at DESC, id DESC").Limit(applicationOffersLimit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list offers")
	}
	return records, nil
}

// CreateOffer inserts an offer.
func (s *Store) CreateOffer(tx *gorm.DB, record Offer) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create offer")
	}
	return nil
}

// OfferByID loads one offer.
func (s *Store) OfferByID(ctx context.Context, tenantID, id uint64) (Offer, error) {
	return s.offer(s.db.WithContext(ctx), tenantID, id)
}

// OfferByIDTx loads one offer inside a transaction.
func (s *Store) OfferByIDTx(tx *gorm.DB, tenantID, id uint64) (Offer, error) {
	return s.offer(tx, tenantID, id)
}

func (s *Store) offer(db *gorm.DB, tenantID, id uint64) (Offer, error) {
	var record Offer
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Offer{}, apperr.NotFound
	}
	if err != nil {
		return Offer{}, errors.New("could not read offer")
	}
	return record, nil
}

// OfferByApplication loads the offer of an application.
func (s *Store) OfferByApplication(ctx context.Context, tx *gorm.DB, tenantID, applicationID uint64) (Offer, error) {
	var record Offer
	err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND application_id = ?", tenantID, applicationID).
		Order("id DESC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Offer{}, apperr.NotFound
	}
	if err != nil {
		return Offer{}, errors.New("could not read offer")
	}
	return record, nil
}

// UpdateOffer applies a partial update.
func (s *Store) UpdateOffer(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Offer{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update offer")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// UpdateCandidateConversion records the employee/employment created for a hired
// candidate.
func (s *Store) UpdateCandidateConversion(tx *gorm.DB, tenantID, candidateID uint64, employeeID, employmentID uint64) error {
	updates := map[string]any{"status": CandidateHired}
	if employeeID != 0 {
		updates["converted_employee_id"] = employeeID
	}
	if employmentID != 0 {
		updates["converted_employment_id"] = employmentID
	}
	result := s.conn(tx).Model(&Candidate{}).Where("tenant_id = ? AND id = ?", tenantID, candidateID).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update candidate conversion")
	}
	return nil
}

// CreateCandidateDocument inserts a candidate document link.
func (s *Store) CreateCandidateDocument(tx *gorm.DB, record CandidateDocument) error {
	return s.conn(tx).Create(&record).Error
}

// CandidateDocuments lists documents of one candidate.
func (s *Store) CandidateDocuments(ctx context.Context, tenantID, candidateID uint64, limit int) ([]CandidateDocument, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var records []CandidateDocument
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND candidate_id = ?", tenantID, candidateID).
		Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list candidate documents")
	}
	return records, nil
}

// CandidateDocumentByID loads one candidate document.
func (s *Store) CandidateDocumentByID(ctx context.Context, tenantID, id uint64) (CandidateDocument, error) {
	var record CandidateDocument
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CandidateDocument{}, apperr.NotFound
	}
	if err != nil {
		return CandidateDocument{}, errors.New("could not read candidate document")
	}
	return record, nil
}

// CreateEmploymentDocument inserts an employment document link.
func (s *Store) CreateEmploymentDocument(tx *gorm.DB, record EmploymentDocument) error {
	return s.conn(tx).Create(&record).Error
}

// EmploymentDocuments lists documents of one employment.
func (s *Store) EmploymentDocuments(ctx context.Context, tenantID, employmentID uint64, limit int) ([]EmploymentDocument, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var records []EmploymentDocument
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND employment_id = ?", tenantID, employmentID).
		Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list employment documents")
	}
	return records, nil
}

// EmploymentDocumentByID loads one employment document.
func (s *Store) EmploymentDocumentByID(ctx context.Context, tenantID, id uint64) (EmploymentDocument, error) {
	var record EmploymentDocument
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return EmploymentDocument{}, apperr.NotFound
	}
	if err != nil {
		return EmploymentDocument{}, errors.New("could not load employment document")
	}
	return record, nil
}

// CloseEmploymentDocumentForRenewal claims the active predecessor once.
func (s *Store) CloseEmploymentDocumentForRenewal(tx *gorm.DB, tenantID, id uint64, validTo time.Time) error {
	result := s.conn(tx).Model(&EmploymentDocument{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, DocumentActive).
		Updates(map[string]any{"status": "renewed", "valid_to": validTo})
	if result.Error != nil {
		return errors.New("could not close employment document for renewal")
	}
	if result.RowsAffected != 1 {
		return apperr.InvalidState.WithDetail("只有生效中的文档可以续签。")
	}
	return nil
}

// ExpiringEmploymentDocuments lists active documents expiring before the deadline.
func (s *Store) ExpiringEmploymentDocuments(ctx context.Context, tenantID uint64, deadline time.Time) ([]EmploymentDocument, error) {
	var records []EmploymentDocument
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ? AND valid_to IS NOT NULL AND valid_to <= ?", tenantID, DocumentActive, deadline).
		Order("valid_to ASC").Limit(500).Find(&records).Error; err != nil {
		return nil, errors.New("could not list expiring employment documents")
	}
	return records, nil
}

// CreateResumeParse inserts a resume parse result.
func (s *Store) CreateResumeParse(tx *gorm.DB, record ResumeParseResult) error {
	return s.conn(tx).Create(&record).Error
}

func (s *Store) lockResumeAttachment(tx *gorm.DB, tenantID, documentID uint64) error {
	var doc CandidateDocument
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ? AND document_type = ?", tenantID, documentID, "resume").Take(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.NotFound
	}
	return err
}

func (s *Store) privateResumeParse(db *gorm.DB, tenantID, documentID uint64) (ResumeParseResult, bool, error) {
	var result ResumeParseResult
	err := db.Where("tenant_id = ? AND candidate_document_id = ? AND parser_version = ?",
		tenantID, documentID, resumeExtractorVersion).Order("id DESC").Take(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ResumeParseResult{}, false, nil
	}
	return result, err == nil, err
}

// ResumeParses lists parse results of one candidate document.
func (s *Store) ResumeParses(ctx context.Context, tenantID, candidateDocumentID uint64, limit int) ([]ResumeParseResult, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var records []ResumeParseResult
	if err := s.db.WithContext(ctx).Where("tenant_id = ? AND candidate_document_id = ?", tenantID, candidateDocumentID).
		Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list resume parse results")
	}
	return records, nil
}

// ResumeParseByID loads one parse result.
func (s *Store) ResumeParseByID(ctx context.Context, tenantID, id uint64) (ResumeParseResult, error) {
	var record ResumeParseResult
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ResumeParseResult{}, apperr.NotFound
	}
	if err != nil {
		return ResumeParseResult{}, errors.New("could not read resume parse result")
	}
	return record, nil
}

// UpdateResumeParse applies a partial update to a parse result.
func (s *Store) UpdateResumeParse(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	return s.conn(tx).Model(&ResumeParseResult{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error
}

package performance

import (
	"context"
	"errors"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
)

// Store provides tenant-scoped performance persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a performance store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("performance store requires a database and ID generator")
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

// ---------------------------------------------------------------- cycles

// CreateCycle inserts a review cycle.
func (s *Store) CreateCycle(tx *gorm.DB, record Cycle) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create performance cycle")
	}
	return nil
}

// CycleByID loads one cycle.
func (s *Store) CycleByID(ctx context.Context, tenantID, id uint64) (Cycle, error) {
	var record Cycle
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Cycle{}, apperr.NotFound
	}
	if err != nil {
		return Cycle{}, errors.New("could not read performance cycle")
	}
	return record, nil
}

// CycleByCode loads a cycle by unique code.
func (s *Store) CycleByCode(ctx context.Context, tenantID uint64, code string) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Cycle{}).Where("tenant_id = ? AND code = ?", tenantID, code).Count(&count).Error; err != nil {
		return false, errors.New("could not read performance cycle")
	}
	return count > 0, nil
}

// Cycles lists cycles newest first.
func (s *Store) Cycles(ctx context.Context, tenantID uint64, status string) ([]Cycle, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []Cycle
	if err := query.Order("starts_on DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance cycles")
	}
	return records, nil
}

// UpdateCycle applies a partial update.
func (s *Store) UpdateCycle(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Cycle{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update performance cycle")
	}
	return nil
}

// ---------------------------------------------------------------- templates

// CreateTemplate inserts a template with its sections.
func (s *Store) CreateTemplate(tx *gorm.DB, record Template, sections []TemplateSection) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create performance template")
	}
	if len(sections) > 0 {
		if err := s.conn(tx).Create(&sections).Error; err != nil {
			return errors.New("could not create performance template sections")
		}
	}
	return nil
}

// TemplateByID loads one template.
func (s *Store) TemplateByID(ctx context.Context, tenantID, id uint64) (Template, error) {
	var record Template
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Template{}, apperr.NotFound
	}
	if err != nil {
		return Template{}, errors.New("could not read performance template")
	}
	return record, nil
}

// Templates lists templates newest first.
func (s *Store) Templates(ctx context.Context, tenantID uint64, status string) ([]Template, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []Template
	if err := query.Order("code ASC, version_no DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance templates")
	}
	return records, nil
}

// SectionsByTemplate lists sections of one template.
func (s *Store) SectionsByTemplate(ctx context.Context, tx *gorm.DB, tenantID, templateID uint64) ([]TemplateSection, error) {
	var records []TemplateSection
	if err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND template_id = ?", tenantID, templateID).
		Order("sort_order ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance template sections")
	}
	return records, nil
}

// SectionsByTemplates loads sections of several templates.
func (s *Store) SectionsByTemplates(ctx context.Context, tenantID uint64, templateIDs []uint64) (map[uint64][]TemplateSection, error) {
	result := map[uint64][]TemplateSection{}
	if len(templateIDs) == 0 {
		return result, nil
	}
	var records []TemplateSection
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND template_id IN ?", tenantID, templateIDs).
		Order("sort_order ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance template sections")
	}
	for _, record := range records {
		result[record.TemplateID] = append(result[record.TemplateID], record)
	}
	return result, nil
}

// ActivateTemplate marks one template active.
func (s *Store) ActivateTemplate(tx *gorm.DB, tenantID, id uint64) error {
	result := s.conn(tx).Model(&Template{}).Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]any{"status": "active"})
	if result.Error != nil {
		return errors.New("could not activate performance template")
	}
	return nil
}

// ---------------------------------------------------------------- reviews

// CreateReview inserts a review.
func (s *Store) CreateReview(tx *gorm.DB, record Review) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create performance review")
	}
	return nil
}

// ReviewByID loads one review.
func (s *Store) ReviewByID(ctx context.Context, tenantID, id uint64) (Review, error) {
	return s.review(s.db.WithContext(ctx), tenantID, id)
}

// ReviewByIDTx loads one review inside a transaction.
func (s *Store) ReviewByIDTx(tx *gorm.DB, tenantID, id uint64) (Review, error) {
	return s.review(tx, tenantID, id)
}

func (s *Store) review(db *gorm.DB, tenantID, id uint64) (Review, error) {
	var record Review
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Review{}, apperr.NotFound
	}
	if err != nil {
		return Review{}, errors.New("could not read performance review")
	}
	return record, nil
}

// ReviewExists reports an existing participant review.
func (s *Store) ReviewExists(ctx context.Context, tenantID, cycleID, subjectEmploymentID, reviewerMembershipID uint64, reviewType string) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Review{}).
		Where("tenant_id = ? AND cycle_id = ? AND subject_employment_id = ? AND reviewer_membership_id = ? AND review_type = ?",
			tenantID, cycleID, subjectEmploymentID, reviewerMembershipID, reviewType).
		Count(&count).Error; err != nil {
		return false, errors.New("could not read performance review")
	}
	return count > 0, nil
}

// Reviews lists reviews with filters.
func (s *Store) Reviews(ctx context.Context, tenantID, cycleID, employmentID, reviewerID uint64, subjectIDs []uint64, status string, limit int) ([]Review, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if cycleID != 0 {
		query = query.Where("cycle_id = ?", cycleID)
	}
	if employmentID != 0 {
		query = query.Where("subject_employment_id = ?", employmentID)
	}
	if len(subjectIDs) != 0 {
		query = query.Where("(reviewer_membership_id = ? OR subject_employment_id IN ?)", reviewerID, subjectIDs)
	} else {
		query = query.Where("reviewer_membership_id = ?", reviewerID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var records []Review
	if err := query.Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance reviews")
	}
	return records, nil
}

// UpdateReview applies a partial update.
func (s *Store) UpdateReview(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Review{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update performance review")
	}
	return nil
}

// ReviewsByCycle loads all reviews of one cycle.
func (s *Store) ReviewsByCycle(ctx context.Context, tenantID, cycleID uint64) ([]Review, error) {
	var records []Review
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND cycle_id = ?", tenantID, cycleID).
		Find(&records).Error; err != nil {
		return nil, errors.New("could not list cycle reviews")
	}
	return records, nil
}

// ---------------------------------------------------------------- ratings

// UpsertRating inserts or updates one section rating.
func (s *Store) UpsertRating(tx *gorm.DB, record Rating) error {
	var existing Rating
	err := s.conn(tx).Where("tenant_id = ? AND review_id = ? AND section_id = ?", record.TenantID, record.ReviewID, record.SectionID).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if createErr := s.conn(tx).Create(&record).Error; createErr != nil {
			return errors.New("could not create performance rating")
		}
		return nil
	}
	if err != nil {
		return errors.New("could not read performance rating")
	}
	if updateErr := s.conn(tx).Model(&Rating{}).Where("tenant_id = ? AND id = ?", record.TenantID, existing.ID).
		Updates(map[string]any{
			"rating_ciphertext": record.RatingCiphertext, "comments_ciphertext": record.CommentsCiphertext,
			"evidence_json": record.EvidenceJSON,
		}).Error; updateErr != nil {
		return errors.New("could not update performance rating")
	}
	return nil
}

// RatingsByReview lists ratings of one review.
func (s *Store) RatingsByReview(ctx context.Context, tenantID, reviewID uint64) ([]Rating, error) {
	var records []Rating
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND review_id = ?", tenantID, reviewID).
		Order("id ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance ratings")
	}
	return records, nil
}

// ---------------------------------------------------------------- goals

// CreateGoal inserts a goal.
func (s *Store) CreateGoal(tx *gorm.DB, record Goal) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create performance goal")
	}
	return nil
}

// GoalsByReview lists goals of one review.
func (s *Store) GoalsByReview(ctx context.Context, tx *gorm.DB, tenantID, reviewID uint64) ([]Goal, error) {
	var records []Goal
	if err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND review_id = ?", tenantID, reviewID).
		Order("sort_order ASC, id ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance goals")
	}
	return records, nil
}

// UpdateGoal applies a partial update.
func (s *Store) UpdateGoal(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Goal{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update performance goal")
	}
	return nil
}

// GoalByID loads one goal.
func (s *Store) GoalByID(ctx context.Context, tenantID, id uint64) (Goal, error) {
	var record Goal
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Goal{}, apperr.NotFound
	}
	if err != nil {
		return Goal{}, errors.New("could not read performance goal")
	}
	return record, nil
}

// CreateInterviewNote appends one interview record.
func (s *Store) CreateInterviewNote(tx *gorm.DB, record InterviewNote) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create performance interview note")
	}
	return nil
}

// InterviewNotesByReview lists notes of one review, newest first.
func (s *Store) InterviewNotesByReview(ctx context.Context, tenantID, reviewID uint64) ([]InterviewNote, error) {
	var records []InterviewNote
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND review_id = ?", tenantID, reviewID).
		Order("interviewed_at DESC, id DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list performance interview notes")
	}
	return records, nil
}

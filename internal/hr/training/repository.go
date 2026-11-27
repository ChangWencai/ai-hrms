// Package training owns courses, scheduled sessions and employee enrollments.
package training

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Course status values.
const (
	CourseDraft  = "draft"
	CourseActive = "active"
	CourseClosed = "closed"
)

// Session status values.
const (
	SessionScheduled = "scheduled"
	SessionCompleted = "completed"
	SessionCancelled = "cancelled"
)

// Enrollment status values.
const (
	EnrollmentEnrolled  = "enrolled"
	EnrollmentCompleted = "completed"
	EnrollmentCancelled = "cancelled"
)

// Course is one training course.
type Course struct {
	TenantID                 uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_training_courses_code,priority:1"`
	ID                       uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	CourseCode               string    `gorm:"column:course_code;size:64;not null;uniqueIndex:uq_training_courses_code,priority:2"`
	Title                    string    `gorm:"column:title;size:255;not null"`
	Description              *string   `gorm:"column:description;type:text"`
	DeliveryType             string    `gorm:"column:delivery_type;size:24;not null"`
	DurationMinutes          *uint32   `gorm:"column:duration_minutes"`
	InstructorNameCiphertext []byte    `gorm:"column:instructor_name_ciphertext;type:varbinary(512)"`
	Status                   string    `gorm:"column:status;size:24;not null;default:draft"`
	CreatedAt                time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Course) TableName() string { return "training_courses" }

// Session is one scheduled delivery of a course.
type Session struct {
	TenantID             uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_training_session_code,priority:1"`
	ID                   uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	CourseID             uint64    `gorm:"column:course_id;not null"`
	SessionCode          string    `gorm:"column:session_code;size:64;not null;uniqueIndex:uq_training_session_code,priority:2"`
	StartsAtUTC          time.Time `gorm:"column:starts_at_utc;not null"`
	EndsAtUTC            time.Time `gorm:"column:ends_at_utc;not null"`
	Timezone             string    `gorm:"column:timezone;size:64;not null"`
	Capacity             *uint16   `gorm:"column:capacity"`
	ObjectivesCiphertext []byte    `gorm:"column:objectives_ciphertext;type:varbinary(2048)"`
	Status               string    `gorm:"column:status;size:24;not null;default:scheduled"`
	FileObjectID         *uint64   `gorm:"column:file_object_id"`
	CreatedAt            time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Session) TableName() string { return "training_sessions" }

// Enrollment is one employee's registration for a session.
type Enrollment struct {
	TenantID         uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_training_enrollment,priority:1"`
	ID               uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	SessionID        uint64     `gorm:"column:session_id;not null;uniqueIndex:uq_training_enrollment,priority:2"`
	EmploymentID     uint64     `gorm:"column:employment_id;not null;uniqueIndex:uq_training_enrollment,priority:3"`
	EnrollmentStatus string     `gorm:"column:enrollment_status;size:24;not null;default:enrolled"`
	AttendanceStatus *string    `gorm:"column:attendance_status;size:24"`
	LearnedMinutes   *uint32    `gorm:"column:learned_minutes"`
	CompletedAt      *time.Time `gorm:"column:completed_at"`
	ResultCiphertext []byte     `gorm:"column:result_ciphertext;type:varbinary(1024)"`
	CreatedAt        time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt        time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Enrollment) TableName() string { return "training_enrollments" }

// Models returns the training models for the embedded development schema.
func Models() []any { return []any{&Course{}, &Session{}, &Enrollment{}} }

// Store provides tenant-scoped training persistence.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

// NewStore builds a training store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("training store requires a database and ID generator")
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

// CreateCourse inserts a course.
func (s *Store) CreateCourse(tx *gorm.DB, record Course) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		// A unique violation means another request created the same code
		// concurrently; report a conflict instead of a server error.
		if store.IsDuplicate(err) {
			return apperr.New(409, "TRAINING_COURSE_EXISTS", "Course exists", "课程代码已存在。")
		}
		return errors.New("could not create training course")
	}
	return nil
}

// CourseByID loads one course.
func (s *Store) CourseByID(ctx context.Context, tenantID, id uint64) (Course, error) {
	var record Course
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Course{}, apperr.NotFound
	}
	if err != nil {
		return Course{}, errors.New("could not read training course")
	}
	return record, nil
}

// CourseByCode reports an existing course code.
func (s *Store) CourseByCode(ctx context.Context, tenantID uint64, code string) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Course{}).Where("tenant_id = ? AND course_code = ?", tenantID, code).Count(&count).Error; err != nil {
		return false, errors.New("could not read training course")
	}
	return count > 0, nil
}

// Courses lists courses filtered by status.
func (s *Store) Courses(ctx context.Context, tenantID uint64, status string) ([]Course, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []Course
	if err := query.Order("created_at DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list training courses")
	}
	return records, nil
}

// UpdateCourse applies a partial update.
func (s *Store) UpdateCourse(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Course{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update training course")
	}
	return nil
}

// CreateSession inserts a session.
func (s *Store) CreateSession(tx *gorm.DB, record Session) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create training session")
	}
	return nil
}

// SessionByID loads one session.
func (s *Store) SessionByID(ctx context.Context, tenantID, id uint64) (Session, error) {
	var record Session
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Session{}, apperr.NotFound
	}
	if err != nil {
		return Session{}, errors.New("could not read training session")
	}
	return record, nil
}

// SessionsByCourse lists sessions of one course.
func (s *Store) SessionsByCourse(ctx context.Context, tenantID, courseID uint64) ([]Session, error) {
	var records []Session
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND course_id = ?", tenantID, courseID).
		Order("starts_at_utc ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list training sessions")
	}
	return records, nil
}

// SessionEnrollmentCount counts active enrollments of a session.
func (s *Store) SessionEnrollmentCount(ctx context.Context, tx *gorm.DB, tenantID, sessionID uint64) (int64, error) {
	var count int64
	if err := s.conn(tx).WithContext(ctx).Model(&Enrollment{}).
		Where("tenant_id = ? AND session_id = ? AND enrollment_status <> ?", tenantID, sessionID, EnrollmentCancelled).
		Count(&count).Error; err != nil {
		return 0, errors.New("could not count training enrollments")
	}
	return count, nil
}

// CreateEnrollment inserts an enrollment.
func (s *Store) CreateEnrollment(tx *gorm.DB, record Enrollment) error {
	return s.conn(tx).Create(&record).Error
}

// EnrollmentByID loads one enrollment.
func (s *Store) EnrollmentByID(ctx context.Context, tenantID, id uint64) (Enrollment, error) {
	var record Enrollment
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Enrollment{}, apperr.NotFound
	}
	if err != nil {
		return Enrollment{}, errors.New("could not read training enrollment")
	}
	return record, nil
}

// EnrollmentBySessionEmployment loads the existing enrollment of a participant.
func (s *Store) EnrollmentBySessionEmployment(ctx context.Context, tx *gorm.DB, tenantID, sessionID, employmentID uint64) (Enrollment, bool, error) {
	var record Enrollment
	err := s.conn(tx).WithContext(ctx).
		Where("tenant_id = ? AND session_id = ? AND employment_id = ?", tenantID, sessionID, employmentID).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Enrollment{}, false, nil
	}
	if err != nil {
		return Enrollment{}, false, errors.New("could not read training enrollment")
	}
	return record, true, nil
}

// UpdateEnrollment applies a partial update.
func (s *Store) UpdateEnrollment(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	result := s.conn(tx).Model(&Enrollment{}).Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update training enrollment")
	}
	return nil
}

// EnrollmentsByEmployments lists enrollments of the given employments.
func (s *Store) EnrollmentsByEmployments(ctx context.Context, tenantID uint64, employmentIDs []uint64) ([]Enrollment, error) {
	if len(employmentIDs) == 0 {
		return nil, nil
	}
	var records []Enrollment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employment_id IN ?", tenantID, employmentIDs).
		Order("created_at DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list training enrollments")
	}
	return records, nil
}

// EnrollmentsBySession lists enrollments of one session.
func (s *Store) EnrollmentsBySession(ctx context.Context, tenantID, sessionID uint64) ([]Enrollment, error) {
	var records []Enrollment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND session_id = ?", tenantID, sessionID).
		Order("created_at ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list training enrollments")
	}
	return records, nil
}

// SessionByIDForUpdate loads a session inside a transaction and locks the row on
// MySQL so capacity checks cannot race with concurrent enrollments. SQLite has a
// single writer and does not support FOR UPDATE, so the clause is skipped there.
func (s *Store) SessionByIDForUpdate(ctx context.Context, tx *gorm.DB, tenantID, id uint64) (Session, error) {
	query := tx.WithContext(ctx)
	if tx.Name() == "mysql" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var record Session
	err := query.Where("tenant_id = ? AND id = ?", tenantID, id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Session{}, apperr.NotFound
	}
	if err != nil {
		return Session{}, errors.New("could not read training session")
	}
	return record, nil
}

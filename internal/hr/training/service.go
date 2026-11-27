package training

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// EmploymentDirectory exposes the employment projection training needs.
type EmploymentDirectory interface {
	PayrollEmployments(ctx context.Context) ([]employee.PayrollEmployment, error)
	SelfEmploymentIDs(ctx context.Context) ([]uint64, error)
}

// Options configures the training service.
type Options struct {
	Store      *Store
	Cipher     *secrets.Cipher
	Audit      *audit.Store
	Employment EmploymentDirectory
	Log        *slog.Logger
}

// Service implements training use cases.
type Service struct {
	store      *Store
	cipher     *secrets.Cipher
	audit      *audit.Store
	employment EmploymentDirectory
	log        *slog.Logger
	now        func() time.Time
}

// NewService builds the training service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("training store is required")
	case options.Employment == nil:
		return nil, errors.New("training service requires the employment directory")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: options.Store, cipher: options.Cipher, audit: options.Audit, employment: options.Employment, log: logger, now: time.Now}, nil
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

// CourseView is the API projection of a course.
type CourseView struct {
	CourseID        string    `json:"courseId"`
	CourseCode      string    `json:"courseCode"`
	Title           string    `json:"title"`
	Description     string    `json:"description,omitempty"`
	DeliveryType    string    `json:"deliveryType"`
	DurationMinutes *uint32   `json:"durationMinutes,omitempty"`
	InstructorName  string    `json:"instructorName,omitempty"`
	Status          string    `json:"status"`
	SessionCount    int       `json:"sessionCount"`
	AllowedActions  []string  `json:"allowedActions"`
	CreatedAt       time.Time `json:"createdAt"`
}

// SessionView is the API projection of a session.
type SessionView struct {
	SessionID   string    `json:"sessionId"`
	CourseID    string    `json:"courseId"`
	SessionCode string    `json:"sessionCode"`
	StartsAt    time.Time `json:"startsAt"`
	EndsAt      time.Time `json:"endsAt"`
	Timezone    string    `json:"timezone"`
	Capacity    *uint16   `json:"capacity,omitempty"`
	Objectives  string    `json:"objectives,omitempty"`
	Enrolled    int64     `json:"enrolled"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

// EnrollmentView is the API projection of an enrollment.
type EnrollmentView struct {
	EnrollmentID   string     `json:"enrollmentId"`
	SessionID      string     `json:"sessionId"`
	CourseID       string     `json:"courseId"`
	CourseTitle    string     `json:"courseTitle,omitempty"`
	EmploymentID   string     `json:"employmentId"`
	Status         string     `json:"status"`
	Result         string     `json:"result,omitempty"`
	LearnedMinutes *uint32    `json:"learnedMinutes,omitempty"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
	AllowedActions []string   `json:"allowedActions"`
	CreatedAt      time.Time  `json:"createdAt"`
}

// CreateCourseInput creates a course.
type CreateCourseInput struct {
	Code            string
	Title           string
	Description     string
	DeliveryType    string
	DurationMinutes uint32
	InstructorName  string
}

// CreateCourse creates a draft course.
func (s *Service) CreateCourse(ctx context.Context, input CreateCourseInput) (CourseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CourseView{}, err
	}
	code := strings.TrimSpace(input.Code)
	title := strings.TrimSpace(input.Title)
	if code == "" || len(code) > 64 {
		return CourseView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "课程代码不能为空且不超过 64 个字符。"})
	}
	if title == "" || len([]rune(title)) > 255 {
		return CourseView{}, apperr.Validation(apperr.FieldError{Field: "title", Code: "INVALID_TITLE", Message: "课程标题不能为空且不超过 255 个字符。"})
	}
	exists, err := s.store.CourseByCode(ctx, actor.TenantID, code)
	if err != nil {
		return CourseView{}, apperr.From(err)
	}
	if exists {
		return CourseView{}, apperr.New(409, "TRAINING_COURSE_EXISTS", "Course exists", "课程代码已存在。")
	}
	deliveryType := strings.TrimSpace(input.DeliveryType)
	if deliveryType == "" {
		deliveryType = "online"
	}
	switch deliveryType {
	case "online", "offline", "blended":
	default:
		return CourseView{}, apperr.Validation(apperr.FieldError{Field: "deliveryType", Code: "INVALID_TYPE", Message: "授课方式仅支持 online、offline 或 blended。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return CourseView{}, apperr.Internal
	}
	var description *string
	if trimmed := strings.TrimSpace(input.Description); trimmed != "" {
		description = &trimmed
	}
	var duration *uint32
	if input.DurationMinutes > 0 {
		duration = &input.DurationMinutes
	}
	record := Course{TenantID: actor.TenantID, ID: id, CourseCode: code, Title: title, Description: description,
		DeliveryType: deliveryType, DurationMinutes: duration, Status: CourseDraft}
	if instructor := strings.TrimSpace(input.InstructorName); instructor != "" {
		sealed, sealErr := s.cipher.EncryptString(instructor)
		if sealErr != nil {
			return CourseView{}, apperr.Internal
		}
		record.InstructorNameCiphertext = sealed
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateCourse(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "training.course.create", "training_course", id)
	})
	if err != nil {
		return CourseView{}, apperr.From(err)
	}
	return s.courseView(ctx, record)
}

// ListCourses lists courses.
func (s *Service) ListCourses(ctx context.Context, status string) ([]CourseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Courses(ctx, actor.TenantID, status)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]CourseView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.courseView(ctx, record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

// PublishCourse moves a draft course to active.
func (s *Service) PublishCourse(ctx context.Context, courseID uint64) (CourseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CourseView{}, err
	}
	record, err := s.store.CourseByID(ctx, actor.TenantID, courseID)
	if err != nil {
		return CourseView{}, apperr.From(err)
	}
	if record.Status == CourseActive {
		return s.courseView(ctx, record)
	}
	if record.Status != CourseDraft {
		return CourseView{}, apperr.InvalidState.WithDetail("只有草稿状态的课程可以发布。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateCourse(tx, actor.TenantID, courseID, map[string]any{"status": CourseActive}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "training.course.publish", "training_course", courseID)
	})
	if err != nil {
		return CourseView{}, apperr.From(err)
	}
	updated, err := s.store.CourseByID(ctx, actor.TenantID, courseID)
	if err != nil {
		return CourseView{}, apperr.From(err)
	}
	return s.courseView(ctx, updated)
}

func (s *Service) courseView(ctx context.Context, record Course) (CourseView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CourseView{}, err
	}
	sessions, sessionErr := s.store.SessionsByCourse(ctx, actor.TenantID, record.ID)
	view := CourseView{
		CourseID:        ids.Encode(ids.TrainingCourse, record.ID),
		CourseCode:      record.CourseCode,
		Title:           record.Title,
		DeliveryType:    record.DeliveryType,
		DurationMinutes: record.DurationMinutes,
		Status:          record.Status,
		AllowedActions:  []string{},
		CreatedAt:       record.CreatedAt,
	}
	if sessionErr == nil {
		view.SessionCount = len(sessions)
	}
	if record.Description != nil {
		view.Description = *record.Description
	}
	if len(record.InstructorNameCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(record.InstructorNameCiphertext); decryptErr == nil {
			view.InstructorName = plain
		}
	}
	if record.Status == CourseDraft {
		view.AllowedActions = append(view.AllowedActions, "publish")
	}
	return view, nil
}

// CreateSessionInput schedules a session for a course.
type CreateSessionInput struct {
	CourseID   uint64
	Code       string
	StartsAt   string
	EndsAt     string
	Timezone   string
	Capacity   uint16
	Objectives string
}

// CreateSession schedules a course session.
func (s *Service) CreateSession(ctx context.Context, input CreateSessionInput) (SessionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return SessionView{}, err
	}
	course, err := s.store.CourseByID(ctx, actor.TenantID, input.CourseID)
	if err != nil {
		return SessionView{}, apperr.From(err)
	}
	if course.Status == CourseClosed {
		return SessionView{}, apperr.InvalidState.WithDetail("课程已关闭，无法安排场次。")
	}
	code := strings.TrimSpace(input.Code)
	if code == "" {
		return SessionView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "REQUIRED", Message: "场次代码不能为空。"})
	}
	start, err := parseTimestamp(input.StartsAt)
	if err != nil {
		return SessionView{}, apperr.Validation(apperr.FieldError{Field: "startsAt", Code: "INVALID_TIMESTAMP", Message: "开始时间必须为 RFC3339 格式。"})
	}
	end, err := parseTimestamp(input.EndsAt)
	if err != nil {
		return SessionView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "INVALID_TIMESTAMP", Message: "结束时间必须为 RFC3339 格式。"})
	}
	if !end.After(start) {
		return SessionView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "INVALID_PERIOD", Message: "结束时间必须晚于开始时间。"})
	}
	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	var capacity *uint16
	if input.Capacity > 0 {
		capacity = &input.Capacity
	}
	id, err := s.store.NewID()
	if err != nil {
		return SessionView{}, apperr.Internal
	}
	record := Session{TenantID: actor.TenantID, ID: id, CourseID: course.ID, SessionCode: code,
		StartsAtUTC: start, EndsAtUTC: end, Timezone: timezone, Capacity: capacity, Status: SessionScheduled}
	if objectives := strings.TrimSpace(input.Objectives); objectives != "" {
		sealed, sealErr := s.cipher.EncryptString(objectives)
		if sealErr != nil {
			return SessionView{}, apperr.Internal
		}
		record.ObjectivesCiphertext = sealed
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateSession(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "training.session.create", "training_session", id)
	})
	if err != nil {
		return SessionView{}, apperr.From(err)
	}
	return s.sessionView(ctx, record)
}

// ListSessions lists sessions of a course.
func (s *Service) ListSessions(ctx context.Context, courseID uint64) ([]SessionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.CourseByID(ctx, actor.TenantID, courseID); err != nil {
		return nil, apperr.From(err)
	}
	records, err := s.store.SessionsByCourse(ctx, actor.TenantID, courseID)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]SessionView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.sessionView(ctx, record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

func (s *Service) sessionView(ctx context.Context, record Session) (SessionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return SessionView{}, err
	}
	enrolled, countErr := s.store.SessionEnrollmentCount(ctx, nil, actor.TenantID, record.ID)
	if countErr != nil {
		enrolled = 0
	}
	view := SessionView{
		SessionID:   ids.Encode(ids.TrainingSession, record.ID),
		CourseID:    ids.Encode(ids.TrainingCourse, record.CourseID),
		SessionCode: record.SessionCode,
		StartsAt:    record.StartsAtUTC,
		EndsAt:      record.EndsAtUTC,
		Timezone:    record.Timezone,
		Capacity:    record.Capacity,
		Enrolled:    enrolled,
		Status:      record.Status,
		CreatedAt:   record.CreatedAt,
	}
	if len(record.ObjectivesCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(record.ObjectivesCiphertext); decryptErr == nil {
			view.Objectives = plain
		}
	}
	return view, nil
}

// EnrollInput registers the caller (or a named employment) for a session.
type EnrollInput struct {
	SessionID    uint64
	EmploymentID uint64
	// AllowOthers lets an operator holding training.course.write enroll another
	// employee; self-service callers must leave it false.
	AllowOthers bool
}

// Enroll registers a participant for a scheduled session.
func (s *Service) Enroll(ctx context.Context, input EnrollInput) (EnrollmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EnrollmentView{}, err
	}
	session, err := s.store.SessionByID(ctx, actor.TenantID, input.SessionID)
	if err != nil {
		return EnrollmentView{}, apperr.From(err)
	}
	if session.Status != SessionScheduled {
		return EnrollmentView{}, apperr.InvalidState.WithDetail("该场次已结束或取消，无法报名。")
	}
	employmentID := input.EmploymentID
	if employmentID == 0 {
		selfIDs, selfErr := s.employment.SelfEmploymentIDs(ctx)
		if selfErr != nil {
			return EnrollmentView{}, apperr.From(selfErr)
		}
		if len(selfIDs) == 0 {
			return EnrollmentView{}, apperr.PermissionDenied.WithDetail("当前成员未关联员工档案，无法报名培训。")
		}
		employmentID = selfIDs[0]
	} else if !input.AllowOthers {
		selfIDs, selfErr := s.employment.SelfEmploymentIDs(ctx)
		if selfErr != nil {
			return EnrollmentView{}, apperr.From(selfErr)
		}
		allowed := false
		for _, candidate := range selfIDs {
			if candidate == employmentID {
				allowed = true
				break
			}
		}
		if !allowed {
			return EnrollmentView{}, apperr.PermissionDenied.WithDetail("只能为本人的用工关系报名。")
		}
	} else {
		// Operator assignment: the employment must still be inside the actor's
		// payroll visibility, so an operator cannot enroll arbitrary employees.
		inScope, scopeErr := s.employment.PayrollEmployments(ctx)
		if scopeErr != nil {
			return EnrollmentView{}, apperr.From(scopeErr)
		}
		visible := false
		for _, candidate := range inScope {
			if candidate.EmploymentID == employmentID {
				visible = true
				break
			}
		}
		if !visible {
			return EnrollmentView{}, apperr.NotFound
		}
	}
	enrollmentID, err := s.store.NewID()
	if err != nil {
		return EnrollmentView{}, apperr.Internal
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		existing, found, lookupErr := s.store.EnrollmentBySessionEmployment(ctx, tx, actor.TenantID, session.ID, employmentID)
		if lookupErr != nil {
			return lookupErr
		}
		if found {
			if existing.EnrollmentStatus == EnrollmentCancelled {
				return s.store.UpdateEnrollment(tx, actor.TenantID, existing.ID, map[string]any{"enrollment_status": EnrollmentEnrolled})
			}
			enrollmentID = existing.ID
			return nil
		}
		locked, lockErr := s.store.SessionByIDForUpdate(ctx, tx, actor.TenantID, session.ID)
		if lockErr != nil {
			return lockErr
		}
		_ = locked
		enrolled, countErr := s.store.SessionEnrollmentCount(ctx, tx, actor.TenantID, session.ID)
		if countErr != nil {
			return countErr
		}
		if session.Capacity != nil && enrolled >= int64(*session.Capacity) {
			return apperr.New(409, "TRAINING_SESSION_FULL", "Session full", "该场次报名人数已满。")
		}
		createErr := s.store.CreateEnrollment(tx, Enrollment{
			TenantID: actor.TenantID, ID: enrollmentID, SessionID: session.ID, EmploymentID: employmentID,
			EnrollmentStatus: EnrollmentEnrolled,
		})
		if createErr != nil {
			if store.IsDuplicate(createErr) {
				// A concurrent request created the same enrollment first; replay it
				// instead of surfacing a unique-constraint error.
				existing, found, lookupErr := s.store.EnrollmentBySessionEmployment(ctx, tx, actor.TenantID, session.ID, employmentID)
				if lookupErr != nil {
					return lookupErr
				}
				if !found {
					return createErr
				}
				enrollmentID = existing.ID
				return nil
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "training.enrollment.create", "training_enrollment", enrollmentID)
	})
	if err != nil {
		return EnrollmentView{}, apperr.From(err)
	}
	record, err := s.store.EnrollmentByID(ctx, actor.TenantID, enrollmentID)
	if err != nil {
		return EnrollmentView{}, apperr.From(err)
	}
	return s.enrollmentView(ctx, record)
}

// ListEnrollments lists the caller's enrollments.
// ListEnrollments lists the caller's own enrollments.
func (s *Service) ListEnrollments(ctx context.Context) ([]EnrollmentView, error) {
	return s.listEnrollments(ctx, false)
}

// ListEnrollmentRecords lists enrollments for operators (all visible) or the
// caller only, depending on the caller's permission.
func (s *Service) ListEnrollmentRecords(ctx context.Context, allVisible bool) ([]EnrollmentView, error) {
	return s.listEnrollments(ctx, allVisible)
}

func (s *Service) listEnrollments(ctx context.Context, allVisible bool) ([]EnrollmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	var employmentIDs []uint64
	if allVisible {
		// Operators holding training.course.write review records across their scope.
		scope, scopeErr := s.employment.PayrollEmployments(ctx)
		if scopeErr != nil {
			return nil, apperr.From(scopeErr)
		}
		for _, employment := range scope {
			employmentIDs = append(employmentIDs, employment.EmploymentID)
		}
	} else {
		self, selfErr := s.employment.SelfEmploymentIDs(ctx)
		if selfErr != nil {
			return nil, apperr.From(selfErr)
		}
		employmentIDs = self
	}
	records, err := s.store.EnrollmentsByEmployments(ctx, actor.TenantID, employmentIDs)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]EnrollmentView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.enrollmentView(ctx, record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

// CompleteEnrollmentInput records the completion of a training.
type CompleteEnrollmentInput struct {
	Result string
	// LearnedMinutes 是本次学习时长(分钟),用于 TRAIN-004 的学习记录。
	LearnedMinutes uint32
	// AllowOthers lets an operator holding training.course.write record completion
	// for another employee; self-service callers must leave it false.
	AllowOthers bool
}

// CompleteEnrollment marks the caller's enrollment completed with optional result.
func (s *Service) CompleteEnrollment(ctx context.Context, enrollmentID uint64, input CompleteEnrollmentInput) (EnrollmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EnrollmentView{}, err
	}
	record, err := s.store.EnrollmentByID(ctx, actor.TenantID, enrollmentID)
	if err != nil {
		return EnrollmentView{}, apperr.From(err)
	}
	if record.EnrollmentStatus == EnrollmentCancelled {
		return EnrollmentView{}, apperr.InvalidState.WithDetail("已取消的报名不能完成。")
	}
	if !input.AllowOthers {
		employmentIDs, selfErr := s.employment.SelfEmploymentIDs(ctx)
		if selfErr != nil {
			return EnrollmentView{}, apperr.From(selfErr)
		}
		owned := false
		for _, employmentID := range employmentIDs {
			if employmentID == record.EmploymentID {
				owned = true
				break
			}
		}
		if !owned {
			return EnrollmentView{}, apperr.NotFound
		}
	}
	now := s.now().UTC()
	updates := map[string]any{"enrollment_status": EnrollmentCompleted, "completed_at": now}
	if input.LearnedMinutes > 0 {
		updates["learned_minutes"] = input.LearnedMinutes
	}
	if trimmed := strings.TrimSpace(input.Result); trimmed != "" {
		sealed, sealErr := s.cipher.EncryptString(trimmed)
		if sealErr != nil {
			return EnrollmentView{}, apperr.Internal
		}
		updates["result_ciphertext"] = sealed
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateEnrollment(tx, actor.TenantID, enrollmentID, updates); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "training.enrollment.complete", "training_enrollment", enrollmentID)
	})
	if err != nil {
		return EnrollmentView{}, apperr.From(err)
	}
	updated, err := s.store.EnrollmentByID(ctx, actor.TenantID, enrollmentID)
	if err != nil {
		return EnrollmentView{}, apperr.From(err)
	}
	return s.enrollmentView(ctx, updated)
}

func (s *Service) enrollmentView(ctx context.Context, record Enrollment) (EnrollmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return EnrollmentView{}, err
	}
	session, sessionErr := s.store.SessionByID(ctx, actor.TenantID, record.SessionID)
	view := EnrollmentView{
		EnrollmentID:   ids.Encode(ids.Enrollment, record.ID),
		SessionID:      ids.Encode(ids.TrainingSession, record.SessionID),
		EmploymentID:   ids.Encode(ids.Employment, record.EmploymentID),
		Status:         record.EnrollmentStatus,
		LearnedMinutes: record.LearnedMinutes,
		CompletedAt:    record.CompletedAt,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	if sessionErr == nil {
		view.CourseID = ids.Encode(ids.TrainingCourse, session.CourseID)
		if course, courseErr := s.store.CourseByID(ctx, actor.TenantID, session.CourseID); courseErr == nil {
			view.CourseTitle = course.Title
		}
	}
	if s.cipher != nil && len(record.ResultCiphertext) > 0 {
		if value, decryptErr := s.cipher.DecryptString(record.ResultCiphertext); decryptErr == nil {
			view.Result = value
		}
	}
	if record.EnrollmentStatus == EnrollmentEnrolled {
		view.AllowedActions = append(view.AllowedActions, "complete")
	}
	return view, nil
}

func parseTimestamp(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

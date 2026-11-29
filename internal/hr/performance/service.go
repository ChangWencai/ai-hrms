package performance

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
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

// EmploymentDirectory exposes the employment projection reviews need.
type EmploymentDirectory interface {
	PayrollEmployments(ctx context.Context) ([]employee.PayrollEmployment, error)
	SelfEmploymentIDs(ctx context.Context) ([]uint64, error)
}

// Options configures the performance service.
type Options struct {
	Store      *Store
	Cipher     *secrets.Cipher
	Audit      *audit.Store
	Employment EmploymentDirectory
	Log        *slog.Logger
}

// Service implements performance use cases.
type Service struct {
	store      *Store
	cipher     *secrets.Cipher
	audit      *audit.Store
	employment EmploymentDirectory
	log        *slog.Logger
	now        func() time.Time
}

// NewService builds the performance service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("performance store is required")
	case options.Cipher == nil:
		return nil, errors.New("performance cipher is required")
	case options.Employment == nil:
		return nil, errors.New("performance service requires the employment directory")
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

// ---------------------------------------------------------------- views

// CycleView is the API projection of a review cycle.
type CycleView struct {
	CycleID        string    `json:"cycleId"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	CycleType      string    `json:"cycleType"`
	StartsOn       string    `json:"startsOn"`
	EndsOn         string    `json:"endsOn"`
	Status         string    `json:"status"`
	ReviewCount    int       `json:"reviewCount"`
	AllowedActions []string  `json:"allowedActions"`
	CreatedAt      time.Time `json:"createdAt"`
}

// SectionView is one template section.
type SectionView struct {
	SectionID   string   `json:"sectionId"`
	Code        string   `json:"code"`
	Title       string   `json:"title"`
	SectionType string   `json:"sectionType"`
	Weight      *float64 `json:"weight,omitempty"`
	SortOrder   uint16   `json:"sortOrder"`
}

// TemplateView is the API projection of a review template.
type TemplateView struct {
	TemplateID string        `json:"templateId"`
	Code       string        `json:"code"`
	Name       string        `json:"name"`
	VersionNo  uint32        `json:"versionNo"`
	Status     string        `json:"status"`
	Sections   []SectionView `json:"sections"`
	CreatedAt  time.Time     `json:"createdAt"`
}

// RatingView is one section rating.
type RatingView struct {
	SectionID   string `json:"sectionId"`
	SectionCode string `json:"sectionCode"`
	Title       string `json:"title"`
	Rating      string `json:"rating,omitempty"`
	Comments    string `json:"comments,omitempty"`
}

// GoalView is one review goal.
type GoalView struct {
	GoalID string `json:"goalId"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Target string `json:"target,omitempty"`
	Result string `json:"result,omitempty"`
}

// ReviewView is the API projection of one review.
type ReviewView struct {
	ReviewID             string       `json:"reviewId"`
	CycleID              string       `json:"cycleId"`
	TemplateID           string       `json:"templateId"`
	SubjectEmploymentID  string       `json:"subjectEmploymentId"`
	SubjectName          string       `json:"subjectName,omitempty"`
	ReviewerMembershipID string       `json:"reviewerMembershipId"`
	ReviewType           string       `json:"reviewType"`
	Status               string       `json:"status"`
	OverallRating        string       `json:"overallRating,omitempty"`
	Narrative            string       `json:"narrative,omitempty"`
	Ratings              []RatingView `json:"ratings"`
	Goals                []GoalView   `json:"goals"`
	SubmittedAt          *time.Time   `json:"submittedAt,omitempty"`
	AcknowledgedAt       *time.Time   `json:"acknowledgedAt,omitempty"`
	AllowedActions       []string     `json:"allowedActions"`
	CreatedAt            time.Time    `json:"createdAt"`
}

// DistributionView is the rating distribution of a cycle.
type DistributionView struct {
	CycleID   string         `json:"cycleId"`
	Total     int            `json:"total"`
	Submitted int            `json:"submitted"`
	Counts    map[string]int `json:"counts"`
}

// ---------------------------------------------------------------- cycles

// CreateCycleInput creates a review cycle.
type CreateCycleInput struct {
	Code      string
	Name      string
	CycleType string
	StartsOn  string
	EndsOn    string
}

// CreateCycle creates a draft cycle.
func (s *Service) CreateCycle(ctx context.Context, input CreateCycleInput) (CycleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CycleView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if code == "" || len(code) > 64 {
		return CycleView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "周期代码不能为空且不超过 64 个字符。"})
	}
	if name == "" {
		return CycleView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "周期名称不能为空。"})
	}
	exists, err := s.store.CycleByCode(ctx, actor.TenantID, code)
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	if exists {
		return CycleView{}, apperr.New(409, "PERFORMANCE_CYCLE_EXISTS", "Cycle exists", "绩效周期代码已存在。")
	}
	startsOn, err := parseDate(input.StartsOn)
	if err != nil {
		return CycleView{}, apperr.Validation(apperr.FieldError{Field: "startsOn", Code: "INVALID_DATE", Message: "开始日期格式应为 YYYY-MM-DD。"})
	}
	endsOn, err := parseDate(input.EndsOn)
	if err != nil {
		return CycleView{}, apperr.Validation(apperr.FieldError{Field: "endsOn", Code: "INVALID_DATE", Message: "结束日期格式应为 YYYY-MM-DD。"})
	}
	if !endsOn.After(startsOn) {
		return CycleView{}, apperr.Validation(apperr.FieldError{Field: "endsOn", Code: "INVALID_PERIOD", Message: "结束日期必须晚于开始日期。"})
	}
	cycleType := strings.TrimSpace(input.CycleType)
	if cycleType == "" {
		cycleType = "quarterly"
	}
	switch cycleType {
	case "quarterly", "half_yearly", "annual", "monthly":
	default:
		return CycleView{}, apperr.Validation(apperr.FieldError{Field: "cycleType", Code: "INVALID_TYPE", Message: "周期类型仅支持 monthly、quarterly、half_yearly 或 annual。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return CycleView{}, apperr.Internal
	}
	record := Cycle{TenantID: actor.TenantID, ID: id, Code: code, Name: name, CycleType: cycleType,
		StartsOn: startsOn, EndsOn: endsOn, Status: CycleDraft}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateCycle(tx, record); createErr != nil {
			if store.IsDuplicate(createErr) {
				// Concurrent creation with the same code: report the documented conflict.
				return apperr.New(409, "PERFORMANCE_CYCLE_EXISTS", "Cycle exists", "绩效周期代码已存在。")
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "performance.cycle.create", "performance_cycle", id)
	})
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	return s.cycleView(ctx, record)
}

// ListCycles lists review cycles.
func (s *Service) ListCycles(ctx context.Context, status string) ([]CycleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Cycles(ctx, actor.TenantID, status)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]CycleView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.cycleView(ctx, record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

// OpenCycle moves a draft cycle to open.
func (s *Service) OpenCycle(ctx context.Context, cycleID uint64) (CycleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CycleView{}, err
	}
	record, err := s.store.CycleByID(ctx, actor.TenantID, cycleID)
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	if record.Status == CycleOpen {
		return s.cycleView(ctx, record)
	}
	if record.Status != CycleDraft {
		return CycleView{}, apperr.InvalidState.WithDetail("只有草稿状态的绩效周期可以开启。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateCycle(tx, actor.TenantID, cycleID, map[string]any{"status": CycleOpen}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "performance.cycle.open", "performance_cycle", cycleID)
	})
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	updated, err := s.store.CycleByID(ctx, actor.TenantID, cycleID)
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	return s.cycleView(ctx, updated)
}

func (s *Service) cycleView(ctx context.Context, record Cycle) (CycleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CycleView{}, err
	}
	reviews, reviewErr := s.store.ReviewsByCycle(ctx, actor.TenantID, record.ID)
	if reviewErr != nil {
		return CycleView{}, apperr.From(reviewErr)
	}
	reviews, reviewErr = s.reviewsInActorScope(ctx, reviews)
	if reviewErr != nil {
		return CycleView{}, reviewErr
	}
	view := CycleView{
		CycleID:        ids.Encode(ids.PerfCycle, record.ID),
		Code:           record.Code,
		Name:           record.Name,
		CycleType:      record.CycleType,
		StartsOn:       record.StartsOn.Format("2006-01-02"),
		EndsOn:         record.EndsOn.Format("2006-01-02"),
		Status:         record.Status,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	view.ReviewCount = len(reviews)
	if record.Status == CycleDraft {
		view.AllowedActions = append(view.AllowedActions, "open")
	}
	return view, nil
}

// ---------------------------------------------------------------- templates

// CreateTemplateInput creates a review template.
type CreateTemplateInput struct {
	Code     string
	Name     string
	Sections []SectionView
}

// CreateTemplate creates a draft template version with its sections.
func (s *Service) CreateTemplate(ctx context.Context, input CreateTemplateInput) (TemplateView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return TemplateView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if code == "" || name == "" {
		return TemplateView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "REQUIRED", Message: "模板代码与名称不能为空。"})
	}
	if len(input.Sections) == 0 {
		return TemplateView{}, apperr.Validation(apperr.FieldError{Field: "sections", Code: "REQUIRED", Message: "模板至少需要一个评价维度。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return TemplateView{}, apperr.Internal
	}
	templateJSON, _ := json.Marshal(map[string]any{"sectionCount": len(input.Sections)})
	record := Template{TenantID: actor.TenantID, ID: id, Code: code, Name: name, VersionNo: 1,
		TemplateJSON: templateJSON, Status: "active"}
	sections := make([]TemplateSection, 0, len(input.Sections))
	for index, section := range input.Sections {
		sectionCode := strings.TrimSpace(section.Code)
		title := strings.TrimSpace(section.Title)
		if sectionCode == "" || title == "" {
			return TemplateView{}, apperr.Validation(apperr.FieldError{Field: "sections", Code: "INVALID_SECTION", Message: "评价维度需要代码与标题。"})
		}
		sectionType := strings.TrimSpace(section.SectionType)
		if sectionType == "" {
			sectionType = "rating"
		}
		sectionID, idErr := s.store.NewID()
		if idErr != nil {
			return TemplateView{}, apperr.Internal
		}
		sections = append(sections, TemplateSection{
			TenantID: actor.TenantID, ID: sectionID, TemplateID: id, Code: sectionCode, Title: title,
			SectionType: sectionType, Weight: section.Weight, SortOrder: uint16(index + 1),
		})
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateTemplate(tx, record, sections); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "performance.template.create", "performance_template", id)
	})
	if err != nil {
		return TemplateView{}, apperr.From(err)
	}
	return templateView(record, sections), nil
}

// ListTemplates lists review templates.
func (s *Service) ListTemplates(ctx context.Context, status string) ([]TemplateView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Templates(ctx, actor.TenantID, status)
	if err != nil {
		return nil, apperr.From(err)
	}
	templateIDs := make([]uint64, 0, len(records))
	for _, record := range records {
		templateIDs = append(templateIDs, record.ID)
	}
	sections, err := s.store.SectionsByTemplates(ctx, actor.TenantID, templateIDs)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]TemplateView, 0, len(records))
	for _, record := range records {
		result = append(result, templateView(record, sections[record.ID]))
	}
	return result, nil
}

func templateView(record Template, sections []TemplateSection) TemplateView {
	views := make([]SectionView, 0, len(sections))
	for _, section := range sections {
		views = append(views, SectionView{
			SectionID:   ids.Encode(ids.PerfSection, section.ID),
			Code:        section.Code,
			Title:       section.Title,
			SectionType: section.SectionType,
			Weight:      section.Weight,
			SortOrder:   section.SortOrder,
		})
	}
	return TemplateView{
		TemplateID: ids.Encode(ids.PerfTemplate, record.ID),
		Code:       record.Code,
		Name:       record.Name,
		VersionNo:  record.VersionNo,
		Status:     record.Status,
		Sections:   views,
		CreatedAt:  record.CreatedAt,
	}
}

func parseDate(value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

var _ = sort.Strings

// CloseCycle closes an open cycle, archiving its reviews and results. Reopening
// is intentionally not allowed: archived cycles are historical records.
func (s *Service) CloseCycle(ctx context.Context, cycleID uint64) (CycleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CycleView{}, err
	}
	record, err := s.store.CycleByID(ctx, actor.TenantID, cycleID)
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	if record.Status == CycleClosed {
		return s.cycleView(ctx, record)
	}
	if record.Status != CycleOpen {
		return CycleView{}, apperr.InvalidState.WithDetail("只有进行中的绩效周期可以关闭归档。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateCycle(tx, actor.TenantID, cycleID, map[string]any{"status": CycleClosed}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "performance.cycle.close", "performance_cycle", cycleID)
	})
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	updated, err := s.store.CycleByID(ctx, actor.TenantID, cycleID)
	if err != nil {
		return CycleView{}, apperr.From(err)
	}
	return s.cycleView(ctx, updated)
}

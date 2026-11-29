package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// EmploymentDirectory exposes the employment projection payroll needs.
type EmploymentDirectory interface {
	PayrollEmployments(ctx context.Context) ([]employee.PayrollEmployment, error)
	SelfEmploymentIDs(ctx context.Context) ([]uint64, error)
	EmploymentSnapshot(ctx context.Context, employmentID uint64) (employee.EmploymentSnapshot, error)
	ScopedEmployeeIDs(ctx context.Context) (map[uint64]struct{}, error)
}

// Options configures the payroll service.
type Options struct {
	Store      *Store
	Cipher     *secrets.Cipher
	Audit      *audit.Store
	Employment EmploymentDirectory
	Attendance AttendanceInputReader
	Log        *slog.Logger
}

// Service implements payroll use cases.
type Service struct {
	store       *Store
	cipher      *secrets.Cipher
	audit       *audit.Store
	employment  EmploymentDirectory
	attendance  AttendanceInputReader
	performance PerformanceInputReader
	log         *slog.Logger
	now         func() time.Time
}

// NewService builds the payroll service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("payroll store is required")
	case options.Cipher == nil:
		return nil, errors.New("payroll cipher is required")
	case options.Employment == nil:
		return nil, errors.New("payroll service requires the employment directory")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: options.Store, cipher: options.Cipher, audit: options.Audit, employment: options.Employment, attendance: options.Attendance, log: logger, now: time.Now}, nil
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

// requireEmploymentScope resolves the requested employment in the verified
// tenant and applies the actor's employee scope to its owner.
func (s *Service) requireEmploymentScope(ctx context.Context, employmentID uint64) error {
	if employmentID == 0 {
		return apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "REQUIRED", Message: "需要指定用工关系。"})
	}
	scope, err := s.employment.ScopedEmployeeIDs(ctx)
	if err != nil {
		return apperr.From(err)
	}
	if scope != nil && len(scope) == 0 {
		return apperr.NotFound
	}
	employment, err := s.employment.EmploymentSnapshot(ctx, employmentID)
	if err != nil {
		return apperr.From(err)
	}
	// A nil scope grants tenant-wide access, but the employment must still exist.
	if _, allowed := scope[employment.EmployeeID]; scope != nil && !allowed {
		return apperr.NotFound
	}
	return nil
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

// ---------------------------------------------------------------- views

// StructureView is the API projection of a pay structure.
type StructureView struct {
	StructureID   string    `json:"structureId"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	VersionNo     uint32    `json:"versionNo"`
	Status        string    `json:"status"`
	EffectiveFrom *string   `json:"effectiveFrom,omitempty"`
	EffectiveTo   *string   `json:"effectiveTo,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

// CompensationComponent is one amount of a compensation record.
type CompensationComponent struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Amount string `json:"amount"`
}

// CompensationView is the API projection of a compensation record.
type CompensationView struct {
	CompensationID string                  `json:"compensationId"`
	EmploymentID   string                  `json:"employmentId"`
	StructureID    string                  `json:"structureId"`
	Components     []CompensationComponent `json:"components"`
	Currency       string                  `json:"currency"`
	ValidFrom      string                  `json:"validFrom"`
	ValidTo        *string                 `json:"validTo,omitempty"`
	Status         string                  `json:"status"`
	CreatedAt      time.Time               `json:"createdAt"`
}

// PeriodView is the API projection of a payroll period.
type PeriodView struct {
	PeriodID    string    `json:"periodId"`
	Year        uint16    `json:"year"`
	Month       uint8     `json:"month"`
	PeriodStart string    `json:"periodStart"`
	PeriodEnd   string    `json:"periodEnd"`
	PayDate     *string   `json:"payDate,omitempty"`
	Status      string    `json:"status"`
	LatestRunID *string   `json:"latestRunId,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// RunEmployeeView is one employee's calculation within a run.
type RunEmployeeView struct {
	EmploymentID string  `json:"employmentId"`
	EmployeeName string  `json:"employeeName,omitempty"`
	Status       string  `json:"status"`
	Gross        string  `json:"gross"`
	Deductions   string  `json:"deductions"`
	Net          string  `json:"net"`
	Currency     string  `json:"currency"`
	PayslipID    *string `json:"payslipId,omitempty"`
}

// RunView is the API projection of a payroll run.
type RunView struct {
	RunID          string            `json:"runId"`
	PeriodID       string            `json:"periodId"`
	RunNo          uint32            `json:"runNo"`
	Status         string            `json:"status"`
	EmployeeCount  int               `json:"employeeCount"`
	TotalGross     string            `json:"totalGross"`
	TotalNet       string            `json:"totalNet"`
	Currency       string            `json:"currency"`
	AllowedActions []string          `json:"allowedActions"`
	Employees      []RunEmployeeView `json:"employees"`
	CompletedAt    *time.Time        `json:"completedAt,omitempty"`
	CreatedAt      time.Time         `json:"createdAt"`
}

// PayslipView is the API projection of one payslip.
type PayslipView struct {
	PayslipID    string                  `json:"payslipId"`
	PeriodID     string                  `json:"periodId,omitempty"`
	Year         uint16                  `json:"year,omitempty"`
	Month        uint8                   `json:"month,omitempty"`
	EmploymentID string                  `json:"employmentId"`
	Status       string                  `json:"status"`
	Components   []CompensationComponent `json:"components"`
	Gross        string                  `json:"gross"`
	Deductions   string                  `json:"deductions"`
	Net          string                  `json:"net"`
	Currency     string                  `json:"currency"`
	GeneratedAt  time.Time               `json:"generatedAt"`
	PublishedAt  *time.Time              `json:"publishedAt,omitempty"`
	ViewedAt     *time.Time              `json:"viewedAt,omitempty"`
}

// ---------------------------------------------------------------- money helpers

// centsFromDecimal parses a decimal amount into integer cents.
func centsFromDecimal(value string) (int64, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, nil
	}
	parts := strings.SplitN(trimmed, ".", 2)
	whole, ok := new(big.Int).SetString(parts[0], 10)
	if !ok {
		return 0, apperr.Validation(apperr.FieldError{Field: "amount", Code: "INVALID_AMOUNT", Message: "金额必须为数字。"})
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > 2 {
		fraction = fraction[:2]
	}
	for len(fraction) < 2 {
		fraction += "0"
	}
	cents, ok := new(big.Int).SetString(fraction, 10)
	if !ok {
		return 0, apperr.Validation(apperr.FieldError{Field: "amount", Code: "INVALID_AMOUNT", Message: "金额必须为数字。"})
	}
	total := new(big.Int).Mul(whole, big.NewInt(100))
	total.Add(total, cents)
	if !total.IsInt64() {
		return 0, apperr.Validation(apperr.FieldError{Field: "amount", Code: "INVALID_AMOUNT", Message: "金额超出范围。"})
	}
	return total.Int64(), nil
}

// decimalFromCents renders cents with two decimals.
func decimalFromCents(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// ---------------------------------------------------------------- structures

// CreateStructureInput creates a new pay structure version.
type CreateStructureInput struct {
	Code          string
	Name          string
	EffectiveFrom string
}

// CreateStructure creates a draft structure version.
func (s *Service) CreateStructure(ctx context.Context, input CreateStructureInput) (StructureView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return StructureView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if code == "" || len(code) > 64 {
		return StructureView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "薪酬结构代码不能为空且不超过 64 个字符。"})
	}
	if name == "" {
		return StructureView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "薪酬结构名称不能为空。"})
	}
	effectiveFrom, err := parseOptionalDate(input.EffectiveFrom)
	if err != nil {
		return StructureView{}, apperr.Validation(apperr.FieldError{Field: "effectiveFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	latest, found, err := s.store.LatestStructureVersion(ctx, actor.TenantID, code)
	if err != nil {
		return StructureView{}, apperr.From(err)
	}
	versionNo := uint32(1)
	if found {
		versionNo = latest.VersionNo + 1
	}
	id, err := s.store.NewID()
	if err != nil {
		return StructureView{}, apperr.Internal
	}
	record := PayStructure{
		TenantID: actor.TenantID, ID: id, Code: code, Name: name, VersionNo: versionNo,
		Status: StructureDraft, EffectiveFrom: effectiveFrom,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateStructure(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "payroll.structure.create", "pay_structure", id)
	})
	if err != nil {
		return StructureView{}, apperr.From(err)
	}
	return structureView(record), nil
}

// ListStructures lists pay structures.
func (s *Service) ListStructures(ctx context.Context, status string) ([]StructureView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Structures(ctx, actor.TenantID, status)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]StructureView, 0, len(records))
	for _, record := range records {
		result = append(result, structureView(record))
	}
	return result, nil
}

// ActivateStructure activates a draft structure version.
func (s *Service) ActivateStructure(ctx context.Context, structureID uint64) (StructureView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return StructureView{}, err
	}
	record, err := s.store.StructureByID(ctx, actor.TenantID, structureID)
	if err != nil {
		return StructureView{}, apperr.From(err)
	}
	if record.Status == StructureActive {
		return structureView(record), nil
	}
	if record.Status != StructureDraft {
		return StructureView{}, apperr.InvalidState.WithDetail("只有草稿状态的薪酬结构可以启用。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.ActivateStructure(tx, actor.TenantID, structureID, map[string]any{"status": StructureActive}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "payroll.structure.activate", "pay_structure", structureID)
	})
	if err != nil {
		return StructureView{}, apperr.From(err)
	}
	updated, err := s.store.StructureByID(ctx, actor.TenantID, structureID)
	if err != nil {
		return StructureView{}, apperr.From(err)
	}
	return structureView(updated), nil
}

func structureView(record PayStructure) StructureView {
	view := StructureView{
		StructureID: ids.Encode(ids.PayStructure, record.ID),
		Code:        record.Code,
		Name:        record.Name,
		VersionNo:   record.VersionNo,
		Status:      record.Status,
		CreatedAt:   record.CreatedAt,
	}
	if record.EffectiveFrom != nil {
		formatted := record.EffectiveFrom.Format("2006-01-02")
		view.EffectiveFrom = &formatted
	}
	if record.EffectiveTo != nil {
		formatted := record.EffectiveTo.Format("2006-01-02")
		view.EffectiveTo = &formatted
	}
	return view
}

func parseOptionalDate(value string) (*time.Time, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return nil, err
	}
	parsed = parsed.UTC()
	return &parsed, nil
}

var _ = json.RawMessage{}

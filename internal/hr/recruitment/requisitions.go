package recruitment

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- requisitions

// CreateRequisitionInput creates a hiring requisition.
type CreateRequisitionInput struct {
	DepartmentID              uint64
	PositionID                uint64
	HiringManagerMembershipID uint64
	Headcount                 uint16
	TargetStartOn             string
	SalaryMin                 string
	SalaryMax                 string
	Currency                  string
	Requirements              string
	IdempotencyKey            string
}

// CreateRequisition creates a draft requisition.
func (s *Service) CreateRequisition(ctx context.Context, input CreateRequisitionInput) (RequisitionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RequisitionView{}, err
	}
	if s.org != nil {
		if ok, checkErr := s.org.DepartmentExists(ctx, actor.TenantID, input.DepartmentID); checkErr != nil || !ok {
			return RequisitionView{}, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "UNKNOWN_DEPARTMENT", Message: "部门不存在于当前企业。"})
		}
		if input.PositionID != 0 {
			if ok, checkErr := s.org.PositionExists(ctx, actor.TenantID, input.PositionID); checkErr != nil || !ok {
				return RequisitionView{}, apperr.Validation(apperr.FieldError{Field: "positionId", Code: "UNKNOWN_POSITION", Message: "岗位不存在于当前企业。"})
			}
		}
	}
	if input.HiringManagerMembershipID != 0 && s.identity != nil {
		if ok, checkErr := s.identity.MembershipExists(ctx, actor.TenantID, input.HiringManagerMembershipID); checkErr != nil || !ok {
			return RequisitionView{}, apperr.Validation(apperr.FieldError{Field: "hiringManagerMembershipId", Code: "UNKNOWN_MEMBER", Message: "招聘负责人不存在于当前企业。"})
		}
	}
	headcount := input.Headcount
	if headcount == 0 {
		headcount = 1
	}
	if headcount > 100 {
		return RequisitionView{}, apperr.Validation(apperr.FieldError{Field: "headcount", Code: "INVALID_HEADCOUNT", Message: "招聘人数需在 1 到 100 之间。"})
	}
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" {
		currency = "CNY"
	}
	if len(currency) != 3 {
		return RequisitionView{}, apperr.Validation(apperr.FieldError{Field: "currency", Code: "INVALID_CURRENCY", Message: "币种必须为三位 ISO 代码。"})
	}
	targetStart, err := optionalDate(input.TargetStartOn)
	if err != nil {
		return RequisitionView{}, apperr.Validation(apperr.FieldError{Field: "targetStartOn", Code: "INVALID_DATE", Message: "期望到岗日期格式应为 YYYY-MM-DD。"})
	}
	var salaryMin, salaryMax []byte
	if strings.TrimSpace(input.SalaryMin) != "" {
		salaryMin, err = s.cipher.EncryptString(strings.TrimSpace(input.SalaryMin))
		if err != nil {
			return RequisitionView{}, apperr.Internal
		}
	}
	if strings.TrimSpace(input.SalaryMax) != "" {
		salaryMax, err = s.cipher.EncryptString(strings.TrimSpace(input.SalaryMax))
		if err != nil {
			return RequisitionView{}, apperr.Internal
		}
	}
	requirementsJSON := []byte("{}")
	if trimmed := strings.TrimSpace(input.Requirements); trimmed != "" {
		requirementsJSON, _ = json.Marshal(map[string]any{"text": trimmed})
	}
	id, err := s.newID()
	if err != nil {
		return RequisitionView{}, err
	}
	var positionID *uint64
	if input.PositionID != 0 {
		positionID = &input.PositionID
	}
	var managerID *uint64
	if input.HiringManagerMembershipID != 0 {
		managerID = &input.HiringManagerMembershipID
	}
	record := Requisition{
		TenantID:                  actor.TenantID,
		ID:                        id,
		RequisitionNo:             fmt.Sprintf("REQ-%d-%s", s.now().UTC().Year(), strings.ToUpper(strconv.FormatUint(id, 36))),
		DepartmentID:              input.DepartmentID,
		PositionID:                positionID,
		RequestedByMembershipID:   actor.MembershipID,
		HiringManagerMembershipID: managerID,
		Headcount:                 headcount,
		TargetStartOn:             targetStart,
		SalaryMinCiphertext:       salaryMin,
		SalaryMaxCiphertext:       salaryMax,
		CurrencyCode:              currency,
		RequirementsJSON:          requirementsJSON,
		Status:                    RequisitionDraft,
	}
	if s.idempotency != nil && strings.TrimSpace(input.IdempotencyKey) != "" {
		key := strings.TrimSpace(input.IdempotencyKey)
		hash := idempotency.HashRequest([]byte(fmt.Sprintf("%d|%d|%d|%d|%s|%s|%s|%s",
			actor.MembershipID, input.DepartmentID, input.PositionID, headcount,
			input.TargetStartOn, input.SalaryMin, input.SalaryMax, input.Requirements)))
		existingID := uint64(0)
		if txErr := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
				TenantID:          actor.TenantID,
				ActorMembershipID: actor.MembershipID,
				OperationCode:     "recruitment.requisition.create",
				Key:               key,
				RequestHash:       hash,
			})
			if reserveErr != nil {
				return reserveErr
			}
			if reservation.Replay {
				existingID = reservation.RefID
				return nil
			}
			if createErr := s.store.CreateRequisition(tx, record); createErr != nil {
				return createErr
			}
			existingID = record.ID
			return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "requisition", record.ID)
		}); txErr != nil {
			return RequisitionView{}, apperr.From(txErr)
		}
		stored, loadErr := s.store.RequisitionByID(ctx, actor.TenantID, existingID)
		if loadErr != nil {
			return RequisitionView{}, apperr.From(loadErr)
		}
		return s.requisitionView(ctx, stored)
	}
	if err := s.store.CreateRequisition(nil, record); err != nil {
		return RequisitionView{}, apperr.From(err)
	}
	return s.requisitionView(ctx, record)
}

// ListRequisitions lists requisitions by status.
func (s *Service) ListRequisitions(ctx context.Context, status string) ([]RequisitionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Requisitions(ctx, actor.TenantID, status, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]RequisitionView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.requisitionView(ctx, record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

// GetRequisition loads one requisition.
func (s *Service) GetRequisition(ctx context.Context, requisitionID uint64) (RequisitionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RequisitionView{}, err
	}
	record, err := s.store.RequisitionByID(ctx, actor.TenantID, requisitionID)
	if err != nil {
		return RequisitionView{}, apperr.From(err)
	}
	return s.requisitionView(ctx, record)
}

// SubmitRequisition opens a draft requisition and publishes its opening.
func (s *Service) SubmitRequisition(ctx context.Context, requisitionID uint64) (RequisitionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RequisitionView{}, err
	}
	record, err := s.store.RequisitionByID(ctx, actor.TenantID, requisitionID)
	if err != nil {
		return RequisitionView{}, apperr.From(err)
	}
	if record.Status == RequisitionOpen {
		return s.requisitionView(ctx, record)
	}
	if record.Status != RequisitionDraft {
		return RequisitionView{}, apperr.InvalidState.WithDetail("只有草稿状态的招聘需求可以提交。")
	}
	now := s.now().UTC()
	openingID, err := s.newID()
	if err != nil {
		return RequisitionView{}, err
	}
	openingTitle := "招聘岗位"
	if s.org != nil {
		if name, ok := s.org.DepartmentName(ctx, actor.TenantID, record.DepartmentID); ok {
			openingTitle = name + "招聘"
		}
	}
	opening := Opening{
		TenantID:      actor.TenantID,
		ID:            openingID,
		RequisitionID: record.ID,
		OpeningNo:     fmt.Sprintf("JOB-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(openingID, 36))),
		Title:         openingTitle,
		Status:        OpeningOpen,
		PublishedAt:   &now,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateOpening(tx, opening); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateRequisition(tx, actor.TenantID, requisitionID, map[string]any{"status": RequisitionOpen}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.requisition.submit", "job_requisition", requisitionID)
	})
	if err != nil {
		return RequisitionView{}, apperr.From(err)
	}
	updated, err := s.store.RequisitionByID(ctx, actor.TenantID, requisitionID)
	if err != nil {
		return RequisitionView{}, apperr.From(err)
	}
	return s.requisitionView(ctx, updated)
}

func (s *Service) requisitionView(ctx context.Context, record Requisition) (RequisitionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RequisitionView{}, err
	}
	view := RequisitionView{
		RequisitionID:  ids.Encode(ids.Requisition, record.ID),
		RequisitionNo:  record.RequisitionNo,
		DepartmentID:   ids.Encode(ids.Department, record.DepartmentID),
		Currency:       record.CurrencyCode,
		Headcount:      record.Headcount,
		Status:         record.Status,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	if s.org != nil {
		if name, ok := s.org.DepartmentName(ctx, actor.TenantID, record.DepartmentID); ok {
			view.DepartmentName = name
		}
	}
	if record.PositionID != nil {
		encoded := ids.Encode(ids.Position, *record.PositionID)
		view.PositionID = &encoded
	}
	if record.TargetStartOn != nil {
		formatted := record.TargetStartOn.Format("2006-01-02")
		view.TargetStartOn = &formatted
	}
	if len(record.SalaryMinCiphertext) > 0 || len(record.SalaryMaxCiphertext) > 0 {
		minValue, _ := s.cipher.DecryptString(record.SalaryMinCiphertext)
		maxValue, _ := s.cipher.DecryptString(record.SalaryMaxCiphertext)
		switch {
		case minValue != "" && maxValue != "":
			rangeText := minValue + " - " + maxValue
			view.SalaryRange = &rangeText
		case minValue != "":
			view.SalaryRange = &minValue
		case maxValue != "":
			view.SalaryRange = &maxValue
		}
	}
	if len(record.RequirementsJSON) > 0 {
		var payload struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(record.RequirementsJSON, &payload) == nil {
			view.Requirements = payload.Text
		}
	}
	switch record.Status {
	case RequisitionDraft:
		view.AllowedActions = append(view.AllowedActions, "submit")
	case RequisitionOpen:
		opening, openingErr := s.store.OpeningByRequisition(ctx, nil, actor.TenantID, record.ID)
		if openingErr == nil {
			encoded := ids.Encode(ids.JobOpening, opening.ID)
			view.OpeningID = &encoded
		}
	}
	return view, nil
}

func optionalDate(value string) (*time.Time, error) {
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

// PipelineStats aggregates the hiring funnel.
type PipelineStats struct {
	OpenRequisitions int
	Applications     int
	Interviews       int
	Offers           int
}

// RecruitmentPipeline counts the current hiring funnel.
func (s *Service) RecruitmentPipeline(ctx context.Context) (PipelineStats, error) {
	stats := PipelineStats{}
	requisitions, err := s.ListRequisitions(ctx, "")
	if err != nil {
		return PipelineStats{}, err
	}
	for _, requisition := range requisitions {
		if requisition.Status == "open" || requisition.Status == "approved" {
			stats.OpenRequisitions++
		}
	}
	applications, err := s.ListApplications(ctx, 0, 0, "")
	if err != nil {
		return PipelineStats{}, err
	}
	stats.Applications = len(applications)
	for _, application := range applications {
		interviews, interviewErr := s.ListInterviews(ctx, mustDecodeApplicationID(application.ApplicationID))
		if interviewErr != nil {
			continue
		}
		stats.Interviews += len(interviews)
		if application.Status == "offer" || application.Status == "offered" {
			stats.Offers++
		}
	}
	return stats, nil
}

// mustDecodeApplicationID decodes an application id, returning 0 when invalid.
func mustDecodeApplicationID(raw string) uint64 {
	decoded, err := ids.Decode(ids.Application, raw)
	if err != nil {
		return 0
	}
	return decoded
}

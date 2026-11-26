package recruitment

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- candidates

// CreateCandidateInput registers a candidate.
type CreateCandidateInput struct {
	FullName       string
	Phone          string
	Email          string
	CurrentCompany string
	CurrentTitle   string
	SourceCode     string
}

// CreateCandidate registers a candidate with an encrypted private profile.
func (s *Service) CreateCandidate(ctx context.Context, input CreateCandidateInput) (CandidateView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CandidateView{}, err
	}
	fullName := strings.TrimSpace(input.FullName)
	if runes := []rune(fullName); len(runes) < 1 || len(runes) > 60 {
		return CandidateView{}, apperr.Validation(apperr.FieldError{Field: "fullName", Code: "INVALID_NAME", Message: "候选人姓名不能为空且不超过 60 个字符。"})
	}
	phone := strings.TrimSpace(input.Phone)
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if phone == "" && email == "" {
		return CandidateView{}, apperr.Validation(apperr.FieldError{Field: "phone", Code: "CONTACT_REQUIRED", Message: "手机号或邮箱至少填写一项。"})
	}
	nameCipher, err := s.cipher.EncryptString(fullName)
	if err != nil {
		return CandidateView{}, apperr.Internal
	}
	sealOptional := func(value string) ([]byte, error) {
		if strings.TrimSpace(value) == "" {
			return nil, nil
		}
		return s.cipher.EncryptString(strings.TrimSpace(value))
	}
	phoneCipher, err := sealOptional(phone)
	if err != nil {
		return CandidateView{}, apperr.Internal
	}
	emailCipher, err := sealOptional(email)
	if err != nil {
		return CandidateView{}, apperr.Internal
	}
	companyCipher, err := sealOptional(input.CurrentCompany)
	if err != nil {
		return CandidateView{}, apperr.Internal
	}
	titleCipher, err := sealOptional(input.CurrentTitle)
	if err != nil {
		return CandidateView{}, apperr.Internal
	}
	now := s.now().UTC()
	candidateID, err := s.newID()
	if err != nil {
		return CandidateView{}, err
	}
	profileID, err := s.newID()
	if err != nil {
		return CandidateView{}, err
	}
	var sourceCode *string
	if trimmed := strings.TrimSpace(input.SourceCode); trimmed != "" {
		sourceCode = &trimmed
	}
	candidate := Candidate{
		TenantID:    actor.TenantID,
		ID:          candidateID,
		CandidateNo: fmt.Sprintf("CAND-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(candidateID, 36))),
		SourceCode:  sourceCode,
		Status:      CandidateActive,
	}
	profile := CandidatePrivateProfile{
		TenantID:                 actor.TenantID,
		ID:                       profileID,
		CandidateID:              candidateID,
		FullNameCiphertext:       nameCipher,
		PhoneCiphertext:          phoneCipher,
		EmailCiphertext:          emailCipher,
		CurrentCompanyCiphertext: companyCipher,
		CurrentTitleCiphertext:   titleCipher,
	}
	if phone != "" {
		profile.PhoneLookupHash = s.cipher.LookupHash("candidate-phone", phone)
	}
	if email != "" {
		profile.EmailLookupHash = s.cipher.LookupHash("candidate-email", email)
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateCandidate(tx, candidate, profile); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.candidate.create", "candidate", candidateID)
	})
	if err != nil {
		return CandidateView{}, apperr.From(err)
	}
	return s.candidateView(candidate, profile), nil
}

// ListCandidates lists candidates by status.
func (s *Service) ListCandidates(ctx context.Context, status string) ([]CandidateView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Candidates(ctx, actor.TenantID, status, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	candidateIDs := make([]uint64, 0, len(records))
	for _, record := range records {
		candidateIDs = append(candidateIDs, record.ID)
	}
	profiles, err := s.store.ProfilesByCandidates(ctx, actor.TenantID, candidateIDs)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]CandidateView, 0, len(records))
	for _, record := range records {
		result = append(result, s.candidateView(record, profiles[record.ID]))
	}
	return result, nil
}

// GetCandidate loads one candidate.
func (s *Service) GetCandidate(ctx context.Context, candidateID uint64) (CandidateView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CandidateView{}, err
	}
	candidate, profile, err := s.store.CandidateByID(ctx, actor.TenantID, candidateID)
	if err != nil {
		return CandidateView{}, apperr.From(err)
	}
	view := s.candidateView(candidate, profile)
	if s.store != nil {
		applications, listErr := s.store.Applications(ctx, actor.TenantID, 0, candidateID, "", 20)
		if listErr == nil && len(applications) > 0 {
			encoded := ids.Encode(ids.Application, applications[0].ID)
			view.Status = candidate.Status
			_ = encoded
		}
	}
	return view, nil
}

func (s *Service) candidateView(candidate Candidate, profile CandidatePrivateProfile) CandidateView {
	view := CandidateView{
		CandidateID: ids.Encode(ids.Candidate, candidate.ID),
		CandidateNo: candidate.CandidateNo,
		SourceCode:  candidate.SourceCode,
		Status:      candidate.Status,
		CreatedAt:   candidate.CreatedAt,
	}
	if value, err := s.cipher.DecryptString(profile.FullNameCiphertext); err == nil {
		view.FullName = value
	}
	if value, err := s.cipher.DecryptString(profile.PhoneCiphertext); err == nil && value != "" {
		view.Phone = &value
	}
	if value, err := s.cipher.DecryptString(profile.EmailCiphertext); err == nil && value != "" {
		view.Email = &value
	}
	if value, err := s.cipher.DecryptString(profile.CurrentCompanyCiphertext); err == nil && value != "" {
		view.CurrentCompany = &value
	}
	if value, err := s.cipher.DecryptString(profile.CurrentTitleCiphertext); err == nil && value != "" {
		view.CurrentTitle = &value
	}
	return view
}

// ---------------------------------------------------------------- applications

// CreateApplicationInput applies a candidate to a requisition.
type CreateApplicationInput struct {
	CandidateID   uint64
	RequisitionID uint64
}

// CreateApplication creates an application on the open requisition's opening.
func (s *Service) CreateApplication(ctx context.Context, input CreateApplicationInput) (ApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ApplicationView{}, err
	}
	candidate, profile, err := s.store.CandidateByID(ctx, actor.TenantID, input.CandidateID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	if candidate.Status != CandidateActive {
		return ApplicationView{}, apperr.InvalidState.WithDetail("该候选人当前不可发起申请。")
	}
	requisition, err := s.store.RequisitionByID(ctx, actor.TenantID, input.RequisitionID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	if requisition.Status != RequisitionOpen {
		return ApplicationView{}, apperr.InvalidState.WithDetail("招聘需求尚未开放。")
	}
	opening, err := s.store.OpeningByRequisition(ctx, nil, actor.TenantID, requisition.ID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	exists, err := s.store.ActiveApplicationExists(ctx, nil, actor.TenantID, candidate.ID, opening.ID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	if exists {
		return ApplicationView{}, apperr.New(409, "APPLICATION_EXISTS", "Application exists", "该候选人已有进行中的申请。")
	}
	now := s.now().UTC()
	applicationID, err := s.newID()
	if err != nil {
		return ApplicationView{}, err
	}
	record := Application{
		TenantID:      actor.TenantID,
		ID:            applicationID,
		ApplicationNo: fmt.Sprintf("APP-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(applicationID, 36))),
		CandidateID:   candidate.ID,
		JobOpeningID:  opening.ID,
		StageCode:     StageApplied,
		Status:        ApplicationActive,
		AppliedAt:     now,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateApplication(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.application.create", "application", applicationID)
	})
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	name, _ := s.cipher.DecryptString(profile.FullNameCiphertext)
	return applicationView(record, requisition.ID, name), nil
}

// ListApplications lists applications with filters.
func (s *Service) ListApplications(ctx context.Context, requisitionID, candidateID uint64, stage string) ([]ApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	openingID := uint64(0)
	requisitionForFilter := requisitionID
	if requisitionID != 0 {
		opening, openErr := s.store.OpeningByRequisition(ctx, nil, actor.TenantID, requisitionID)
		if openErr != nil {
			return nil, apperr.From(openErr)
		}
		openingID = opening.ID
	}
	records, err := s.store.Applications(ctx, actor.TenantID, openingID, candidateID, stage, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]ApplicationView, 0, len(records))
	for _, record := range records {
		opening, openErr := s.store.OpeningByRequisition(ctx, nil, actor.TenantID, requisitionForFilter)
		if requisitionForFilter == 0 || openErr != nil {
			opening = Opening{}
		}
		candidate, profile, candidateErr := s.store.CandidateByID(ctx, actor.TenantID, record.CandidateID)
		name := ""
		if candidateErr == nil {
			name, _ = s.cipher.DecryptString(profile.FullNameCiphertext)
		}
		_ = candidate
		views = append(views, applicationView(record, opening.RequisitionID, name))
	}
	return views, nil
}

// GetApplication loads one application.
func (s *Service) GetApplication(ctx context.Context, applicationID uint64) (ApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ApplicationView{}, err
	}
	record, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	candidate, profile, err := s.store.CandidateByID(ctx, actor.TenantID, record.CandidateID)
	name := ""
	if err == nil {
		name, _ = s.cipher.DecryptString(profile.FullNameCiphertext)
	}
	_ = candidate
	opening, err := s.openingByID(ctx, actor.TenantID, record.JobOpeningID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	return applicationView(record, opening.RequisitionID, name), nil
}

func (s *Service) openingByID(ctx context.Context, tenantID, openingID uint64) (Opening, error) {
	var record Opening
	err := s.store.DB().WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, openingID).First(&record).Error
	if err != nil {
		return Opening{}, apperr.NotFound
	}
	return record, nil
}

// AdvanceApplicationInput moves an application to the next stage.
type AdvanceApplicationInput struct {
	Stage      string
	ReasonCode string
}

var allowedTransitions = map[string][]string{
	StageApplied:   {StageScreening, StageRejected},
	StageScreening: {StageInterview, StageRejected},
	StageInterview: {StageOffer, StageRejected},
	StageOffer:     {StageHired, StageRejected},
}

// AdvanceApplication moves the application stage with transition validation.
func (s *Service) AdvanceApplication(ctx context.Context, applicationID uint64, input AdvanceApplicationInput) (ApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ApplicationView{}, err
	}
	target := strings.ToLower(strings.TrimSpace(input.Stage))
	record, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	if record.Status != ApplicationActive {
		return ApplicationView{}, apperr.InvalidState.WithDetail("该申请已结束，无法变更阶段。")
	}
	allowed := false
	for _, candidate := range allowedTransitions[record.StageCode] {
		if candidate == target {
			allowed = true
			break
		}
	}
	if !allowed {
		return ApplicationView{}, apperr.InvalidState.WithDetail("当前阶段不支持该流转目标。")
	}
	updates := map[string]any{"stage_code": target}
	switch target {
	case StageRejected:
		updates["status"] = ApplicationRejected
		if reason := strings.TrimSpace(input.ReasonCode); reason != "" {
			updates["disposition_reason_code"] = reason
		}
	case StageHired:
		updates["status"] = ApplicationHired
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateApplication(tx, actor.TenantID, applicationID, updates); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.application.advance", "application", applicationID)
	})
	if err != nil {
		return ApplicationView{}, apperr.From(err)
	}
	return s.GetApplication(ctx, applicationID)
}

func applicationView(record Application, requisitionID uint64, candidateName string) ApplicationView {
	view := ApplicationView{
		ApplicationID:  ids.Encode(ids.Application, record.ID),
		ApplicationNo:  record.ApplicationNo,
		CandidateID:    ids.Encode(ids.Candidate, record.CandidateID),
		CandidateName:  candidateName,
		OpeningID:      ids.Encode(ids.JobOpening, record.JobOpeningID),
		Stage:          record.StageCode,
		Status:         record.Status,
		AppliedAt:      record.AppliedAt,
		RejectReason:   record.DispositionReasonCode,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	if requisitionID != 0 {
		view.RequisitionID = ids.Encode(ids.Requisition, requisitionID)
	}
	if record.Status == ApplicationActive {
		for _, stage := range allowedTransitions[record.StageCode] {
			view.AllowedActions = append(view.AllowedActions, "advance:"+stage)
		}
	}
	return view
}

var _ = json.RawMessage{}
var _ = time.Now

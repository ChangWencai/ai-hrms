package recruitment

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- interviews

// ScheduleInterviewInput schedules one interview round.
type ScheduleInterviewInput struct {
	Round      uint16
	Type       string
	StartAt    string
	EndAt      string
	Timezone   string
	MeetingRef string
}

// ScheduleInterview schedules an interview for an application.
func (s *Service) ScheduleInterview(ctx context.Context, applicationID uint64, input ScheduleInterviewInput) (InterviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return InterviewView{}, err
	}
	application, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return InterviewView{}, apperr.From(err)
	}
	if application.Status != ApplicationActive {
		return InterviewView{}, apperr.InvalidState.WithDetail("该申请已结束，无法安排面试。")
	}
	interviewType := strings.TrimSpace(input.Type)
	if interviewType == "" {
		interviewType = "technical"
	}
	start, err := parseTimestamp(input.StartAt)
	if err != nil {
		return InterviewView{}, apperr.Validation(apperr.FieldError{Field: "startAt", Code: "INVALID_TIMESTAMP", Message: "开始时间必须为 RFC3339 格式。"})
	}
	end, err := parseTimestamp(input.EndAt)
	if err != nil {
		return InterviewView{}, apperr.Validation(apperr.FieldError{Field: "endAt", Code: "INVALID_TIMESTAMP", Message: "结束时间必须为 RFC3339 格式。"})
	}
	if !end.After(start) {
		return InterviewView{}, apperr.Validation(apperr.FieldError{Field: "endAt", Code: "INVALID_PERIOD", Message: "结束时间必须晚于开始时间。"})
	}
	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	round := input.Round
	if round == 0 {
		round = 1
	}
	var meetingRef []byte
	if trimmed := strings.TrimSpace(input.MeetingRef); trimmed != "" {
		meetingRef, err = s.cipher.EncryptString(trimmed)
		if err != nil {
			return InterviewView{}, apperr.Internal
		}
	}
	interviewID, err := s.newID()
	if err != nil {
		return InterviewView{}, err
	}
	record := Interview{
		TenantID:             actor.TenantID,
		ID:                   interviewID,
		ApplicationID:        applicationID,
		InterviewRound:       round,
		InterviewType:        interviewType,
		ScheduledStart:       start,
		ScheduledEnd:         end,
		Timezone:             timezone,
		Status:               InterviewScheduled,
		MeetingRefCiphertext: meetingRef,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateInterview(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.interview.schedule", "interview", interviewID)
	})
	if err != nil {
		return InterviewView{}, apperr.From(err)
	}
	return interviewView(record, nil), nil
}

// ListInterviews lists interviews of one application.
func (s *Service) ListInterviews(ctx context.Context, applicationID uint64) ([]InterviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID); err != nil {
		return nil, apperr.From(err)
	}
	records, err := s.store.InterviewsByApplication(ctx, actor.TenantID, applicationID)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]InterviewView, 0, len(records))
	for _, record := range records {
		feedback, feedbackErr := s.store.FeedbackByInterview(ctx, actor.TenantID, record.ID)
		var feedbackViews []FeedbackView
		if feedbackErr == nil {
			feedbackViews = make([]FeedbackView, 0, len(feedback))
			for _, entry := range feedback {
				text, _ := s.cipher.DecryptString(entry.FeedbackCiphertext)
				feedbackViews = append(feedbackViews, FeedbackView{
					InterviewerMembershipID: ids.Encode(ids.Membership, entry.InterviewerMembershipID),
					Recommendation:          entry.RecommendationCode,
					Feedback:                text,
					SubmittedAt:             entry.SubmittedAt,
				})
			}
		}
		views = append(views, interviewView(record, feedbackViews))
	}
	return views, nil
}

// SubmitFeedbackInput records interview feedback.
type SubmitFeedbackInput struct {
	Recommendation string
	Feedback       string
	Evidence       string
}

// SubmitInterviewFeedback records the caller's interview feedback.
func (s *Service) SubmitInterviewFeedback(ctx context.Context, interviewID uint64, input SubmitFeedbackInput) (InterviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return InterviewView{}, err
	}
	interview, err := s.store.InterviewByID(ctx, actor.TenantID, interviewID)
	if err != nil {
		return InterviewView{}, apperr.From(err)
	}
	if interview.Status == InterviewCancelled {
		return InterviewView{}, apperr.InvalidState.WithDetail("已取消的面试不能提交评价。")
	}
	recommendation := strings.ToLower(strings.TrimSpace(input.Recommendation))
	switch recommendation {
	case "", "strong_hire", "hire", "no_hire", "strong_no_hire":
	default:
		return InterviewView{}, apperr.Validation(apperr.FieldError{Field: "recommendation", Code: "INVALID_RECOMMENDATION", Message: "评价结论仅支持 strong_hire、hire、no_hire 或 strong_no_hire。"})
	}
	feedbackCipher, err := s.cipher.EncryptString(strings.TrimSpace(input.Feedback))
	if err != nil {
		return InterviewView{}, apperr.Internal
	}
	var evidenceCipher []byte
	if trimmed := strings.TrimSpace(input.Evidence); trimmed != "" {
		evidenceCipher, err = s.cipher.EncryptString(trimmed)
		if err != nil {
			return InterviewView{}, apperr.Internal
		}
	}
	now := s.now().UTC()
	feedbackID, err := s.newID()
	if err != nil {
		return InterviewView{}, err
	}
	var recommendationPtr *string
	if recommendation != "" {
		recommendationPtr = &recommendation
	}
	record := InterviewFeedback{
		TenantID:                actor.TenantID,
		ID:                      feedbackID,
		InterviewID:             interviewID,
		InterviewerMembershipID: actor.MembershipID,
		RecommendationCode:      recommendationPtr,
		FeedbackCiphertext:      feedbackCipher,
		EvidenceCiphertext:      evidenceCipher,
		SubmittedAt:             &now,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateFeedback(tx, record); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateInterview(tx, actor.TenantID, interviewID, map[string]any{"status": InterviewCompleted}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.interview.feedback", "interview", interviewID)
	})
	if err != nil {
		return InterviewView{}, apperr.From(err)
	}
	feedback, _ := s.store.FeedbackByInterview(ctx, actor.TenantID, interviewID)
	views := make([]FeedbackView, 0, len(feedback))
	for _, entry := range feedback {
		text, _ := s.cipher.DecryptString(entry.FeedbackCiphertext)
		views = append(views, FeedbackView{
			InterviewerMembershipID: ids.Encode(ids.Membership, entry.InterviewerMembershipID),
			Recommendation:          entry.RecommendationCode,
			Feedback:                text,
			SubmittedAt:             entry.SubmittedAt,
		})
	}
	updated, err := s.store.InterviewByID(ctx, actor.TenantID, interviewID)
	if err != nil {
		return InterviewView{}, apperr.From(err)
	}
	return interviewView(updated, views), nil
}

func interviewView(record Interview, feedback []FeedbackView) InterviewView {
	if feedback == nil {
		feedback = []FeedbackView{}
	}
	return InterviewView{
		InterviewID:    ids.Encode(ids.Interview, record.ID),
		ApplicationID:  ids.Encode(ids.Application, record.ApplicationID),
		Round:          record.InterviewRound,
		Type:           record.InterviewType,
		ScheduledStart: record.ScheduledStart,
		ScheduledEnd:   record.ScheduledEnd,
		Timezone:       record.Timezone,
		Status:         record.Status,
		Feedback:       feedback,
		CreatedAt:      record.CreatedAt,
	}
}

// ---------------------------------------------------------------- offers

// CreateOfferInput creates an offer draft.
type CreateOfferInput struct {
	Compensation string
	Currency     string
	ExpiresAt    string
}

// CreateOffer creates a draft offer for the application.
func (s *Service) CreateOffer(ctx context.Context, applicationID uint64, input CreateOfferInput) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	application, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	if application.Status != ApplicationActive || application.StageCode != StageOffer {
		return OfferView{}, apperr.InvalidState.WithDetail("只有进入 Offer 阶段的申请可以创建 Offer。")
	}
	if existing, lookupErr := s.store.OfferByApplication(ctx, nil, actor.TenantID, applicationID); lookupErr == nil {
		return offerView(existing), nil
	}
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" {
		currency = "CNY"
	}
	var compensationCipher []byte
	if trimmed := strings.TrimSpace(input.Compensation); trimmed != "" {
		compensationCipher, err = s.cipher.EncryptString(trimmed)
		if err != nil {
			return OfferView{}, apperr.Internal
		}
	}
	var expiresAt *time.Time
	if trimmed := strings.TrimSpace(input.ExpiresAt); trimmed != "" {
		parsed, parseErr := time.Parse(time.RFC3339, trimmed)
		if parseErr != nil {
			parsed, parseErr = time.Parse("2006-01-02", trimmed)
		}
		if parseErr != nil {
			return OfferView{}, apperr.Validation(apperr.FieldError{Field: "expiresAt", Code: "INVALID_TIMESTAMP", Message: "有效期必须为 RFC3339 或 YYYY-MM-DD 格式。"})
		}
		parsed = parsed.UTC()
		expiresAt = &parsed
	}
	now := s.now().UTC()
	offerID, err := s.newID()
	if err != nil {
		return OfferView{}, err
	}
	record := Offer{
		TenantID:               actor.TenantID,
		ID:                     offerID,
		ApplicationID:          applicationID,
		OfferNo:                fmt.Sprintf("OFFER-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(offerID, 36))),
		Status:                 OfferDraft,
		CompensationCiphertext: compensationCipher,
		CurrencyCode:           currency,
		ExpiresAt:              expiresAt,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateOffer(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.offer.create", "offer", offerID)
	})
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	return offerView(record), nil
}

// IssueOffer issues a draft offer.
func (s *Service) IssueOffer(ctx context.Context, offerID uint64) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	record, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	if record.Status == OfferIssued {
		return offerView(record), nil
	}
	if record.Status != OfferDraft {
		return OfferView{}, apperr.InvalidState.WithDetail("只有草稿状态的 Offer 可以发放。")
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateOffer(tx, actor.TenantID, offerID, map[string]any{
			"status": OfferIssued, "issued_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.offer.issue", "offer", offerID)
	})
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	updated, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	return offerView(updated), nil
}

// RespondOfferInput records the candidate's decision.
type RespondOfferInput struct {
	Accepted bool
}

// RespondOffer accepts or declines an issued offer.
func (s *Service) RespondOffer(ctx context.Context, offerID uint64, input RespondOfferInput) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	record, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	if record.Status != OfferIssued {
		return OfferView{}, apperr.InvalidState.WithDetail("只有已发放的 Offer 可以登记候选人答复。")
	}
	now := s.now().UTC()
	targetStatus := OfferDeclined
	applicationUpdates := map[string]any{"stage_code": StageRejected, "status": ApplicationRejected}
	if input.Accepted {
		targetStatus = OfferAccepted
		applicationUpdates = map[string]any{"stage_code": StageHired, "status": ApplicationHired}
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateOffer(tx, actor.TenantID, offerID, map[string]any{
			"status": targetStatus, "responded_at": now,
		}); updateErr != nil {
			return updateErr
		}
		if updateErr := s.store.UpdateApplication(tx, actor.TenantID, record.ApplicationID, applicationUpdates); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.offer.respond", "offer", offerID)
	})
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	updated, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	return offerView(updated), nil
}

func offerView(record Offer) OfferView {
	view := OfferView{
		OfferID:        ids.Encode(ids.Offer, record.ID),
		OfferNo:        record.OfferNo,
		ApplicationID:  ids.Encode(ids.Application, record.ApplicationID),
		Status:         record.Status,
		Currency:       record.CurrencyCode,
		IssuedAt:       record.IssuedAt,
		ExpiresAt:      record.ExpiresAt,
		RespondedAt:    record.RespondedAt,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	switch record.Status {
	case OfferDraft:
		view.AllowedActions = append(view.AllowedActions, "issue")
	case OfferIssued:
		view.AllowedActions = append(view.AllowedActions, "respond")
	}
	return view
}

func parseTimestamp(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

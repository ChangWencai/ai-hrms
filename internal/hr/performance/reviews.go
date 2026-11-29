package performance

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// ratingLevels are the accepted overall rating codes.
var ratingLevels = map[string]string{"s": "S", "a": "A", "b": "B", "c": "C", "d": "D"}

// CreateReviewInput creates one participant review.
type CreateReviewInput struct {
	CycleID              uint64
	TemplateID           uint64
	SubjectEmploymentID  uint64
	ReviewerMembershipID uint64
	ReviewType           string
}

// CreateReview creates a draft review for a participant.
func (s *Service) CreateReview(ctx context.Context, input CreateReviewInput) (ReviewView, error) {
	return s.createReview(ctx, input, nil)
}

func (s *Service) createReview(ctx context.Context, input CreateReviewInput, reviewers reviewerDirectory) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	reviewType := strings.ToLower(strings.TrimSpace(input.ReviewType))
	if reviewType == "" {
		reviewType = ReviewManager
	}
	switch reviewType {
	case ReviewSelf, ReviewManager, ReviewPeer:
	default:
		return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "reviewType", Code: "INVALID_TYPE", Message: "评价类型仅支持 self、manager 或 peer。"})
	}
	reviewerID := input.ReviewerMembershipID
	if reviewerID == 0 {
		reviewerID = actor.MembershipID
	}
	if reviewType == ReviewSelf {
		selfIDs, selfErr := s.employment.SelfEmploymentIDs(ctx)
		if selfErr != nil {
			return ReviewView{}, apperr.From(selfErr)
		}
		if !slices.Contains(selfIDs, input.SubjectEmploymentID) || reviewerID != actor.MembershipID {
			return ReviewView{}, apperr.PermissionDenied.WithDetail("自评必须由本人创建并承担。")
		}
	} else if err := s.authorizeReviewerAssignment(ctx, actor.TenantID, actor.MembershipID, reviewerID, input.SubjectEmploymentID, reviewers); err != nil {
		return ReviewView{}, err
	}
	cycle, err := s.store.CycleByID(ctx, actor.TenantID, input.CycleID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if cycle.Status != CycleOpen {
		return ReviewView{}, apperr.InvalidState.WithDetail("只有进行中的绩效周期可以创建评价。")
	}
	template, err := s.store.TemplateByID(ctx, actor.TenantID, input.TemplateID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if template.Status != "active" {
		return ReviewView{}, apperr.InvalidState.WithDetail("评价模板未启用。")
	}
	exists, err := s.store.ReviewExists(ctx, actor.TenantID, input.CycleID, input.SubjectEmploymentID, reviewerID, reviewType)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if exists {
		return ReviewView{}, apperr.New(409, "PERFORMANCE_REVIEW_EXISTS", "Review exists", "该参与人在本周期已有同类型评价。")
	}
	id, err := s.store.NewID()
	if err != nil {
		return ReviewView{}, apperr.Internal
	}
	record := Review{
		TenantID: actor.TenantID, ID: id, CycleID: input.CycleID, TemplateID: input.TemplateID,
		SubjectEmploymentID: input.SubjectEmploymentID, ReviewerMembershipID: reviewerID,
		ReviewType: reviewType, Status: ReviewDraft,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateReview(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "performance.review.create", "performance_review", id)
	})
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	record, err = s.store.ReviewByID(ctx, actor.TenantID, id)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	return s.reviewView(ctx, record, reviewType == ReviewSelf)
}

// ListReviews lists reviews with filters.
func (s *Service) ListReviews(ctx context.Context, cycleID, employmentID uint64, status string, selfOnly bool) ([]ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	selfIDs, err := s.employment.SelfEmploymentIDs(ctx)
	if err != nil {
		return nil, apperr.From(err)
	}
	subjectFilter := selfIDs
	if selfOnly {
		subjectFilter = nil

	}
	records, err := s.store.Reviews(ctx, actor.TenantID, cycleID, employmentID, actor.MembershipID, subjectFilter, status, 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]ReviewView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.reviewView(ctx, record, slices.Contains(selfIDs, record.SubjectEmploymentID))
		if viewErr != nil {
			return nil, viewErr
		}
		views = append(views, view)
	}
	return views, nil
}

// GetReview loads one review with ratings and goals.
func (s *Service) GetReview(ctx context.Context, reviewID uint64) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	record, err := s.store.ReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	subject, err := s.authorizeReviewRead(ctx, record, actor.MembershipID)
	if err != nil {
		return ReviewView{}, err
	}
	return s.reviewView(ctx, record, subject)
}

func (s *Service) reviewView(ctx context.Context, record Review, subject bool) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	template, err := s.store.TemplateByID(ctx, actor.TenantID, record.TemplateID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	sections, err := s.store.SectionsByTemplate(ctx, nil, actor.TenantID, record.TemplateID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	sectionByID := map[uint64]TemplateSection{}
	for _, section := range sections {
		sectionByID[section.ID] = section
	}
	ratings, err := s.store.RatingsByReview(ctx, actor.TenantID, record.ID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	ratingBySection := map[uint64]Rating{}
	for _, rating := range ratings {
		ratingBySection[rating.SectionID] = rating
	}
	ratingViews := make([]RatingView, 0, len(sections))
	for _, section := range sections {
		view := RatingView{
			SectionID:   ids.Encode(ids.PerfSection, section.ID),
			SectionCode: section.Code,
			Title:       section.Title,
		}
		if rating, ok := ratingBySection[section.ID]; ok {
			if value, decryptErr := s.cipher.DecryptString(rating.RatingCiphertext); decryptErr == nil {
				view.Rating = value
			}
			if value, decryptErr := s.cipher.DecryptString(rating.CommentsCiphertext); decryptErr == nil {
				view.Comments = value
			}
		}
		ratingViews = append(ratingViews, view)
	}
	goals, err := s.store.GoalsByReview(ctx, nil, actor.TenantID, record.ID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	goalViews := make([]GoalView, 0, len(goals))
	for _, goal := range goals {
		view := GoalView{GoalID: ids.Encode(ids.PerfGoal, goal.ID), Title: goal.Title, Status: goal.Status}
		view.Target = jsonText(goal.TargetJSON, "text")
		view.Result = jsonText(goal.ResultJSON, "text")
		goalViews = append(goalViews, view)
	}
	view := ReviewView{
		ReviewID:             ids.Encode(ids.PerfReview, record.ID),
		CycleID:              ids.Encode(ids.PerfCycle, record.CycleID),
		TemplateID:           ids.Encode(ids.PerfTemplate, template.ID),
		SubjectEmploymentID:  ids.Encode(ids.Employment, record.SubjectEmploymentID),
		ReviewerMembershipID: ids.Encode(ids.Membership, record.ReviewerMembershipID),
		ReviewType:           record.ReviewType,
		Status:               record.Status,
		Ratings:              ratingViews,
		Goals:                goalViews,
		SubmittedAt:          record.SubmittedAt,
		AcknowledgedAt:       record.AcknowledgedAt,
		AllowedActions:       []string{},
		CreatedAt:            record.CreatedAt,
	}
	if value, decryptErr := s.cipher.DecryptString(record.OverallRatingCiphertext); decryptErr == nil {
		view.OverallRating = value
	}
	if value, decryptErr := s.cipher.DecryptString(record.NarrativeCiphertext); decryptErr == nil {
		view.Narrative = value
	}
	if record.Status == ReviewDraft && record.ReviewerMembershipID == actor.MembershipID {
		view.AllowedActions = append(view.AllowedActions, "submit")
	}
	if record.Status == ReviewSubmitted && subject {
		view.AllowedActions = append(view.AllowedActions, "acknowledge")
	}
	if employments, listErr := s.employment.PayrollEmployments(ctx); listErr == nil {
		for _, employment := range employments {
			if employment.EmploymentID == record.SubjectEmploymentID {
				view.SubjectName = employment.EmployeeName
				break
			}
		}
	}
	return view, nil
}

func jsonText(payload []byte, key string) string {
	if len(payload) == 0 {
		return ""
	}
	var decoded map[string]any
	if json.Unmarshal(payload, &decoded) != nil {
		return ""
	}
	if value, ok := decoded[key].(string); ok {
		return value
	}
	return ""
}

// SubmitReviewInput records ratings and the overall result.
type SubmitReviewInput struct {
	OverallRating string
	Narrative     string
	Ratings       []RatingInput
}

// RatingInput is one section rating submission.
type RatingInput struct {
	SectionID string
	Rating    string
	Comments  string
}

// SubmitReview stores ratings and submits the review.
func (s *Service) SubmitReview(ctx context.Context, reviewID uint64, input SubmitReviewInput) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	record, err := s.store.ReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if record.ReviewerMembershipID != actor.MembershipID {
		return ReviewView{}, apperr.PermissionDenied
	}
	if record.Status != ReviewDraft {
		return ReviewView{}, apperr.InvalidState.WithDetail("该评价已提交，不能重复提交。")
	}
	overall := strings.TrimSpace(input.OverallRating)
	normalized, ok := ratingLevels[strings.ToLower(overall)]
	if !ok {
		return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "overallRating", Code: "INVALID_RATING", Message: "总体等级仅支持 S、A、B、C 或 D。"})
	}
	if len(input.Ratings) == 0 {
		return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "ratings", Code: "REQUIRED", Message: "至少提交一个维度评价。"})
	}
	sections, err := s.store.SectionsByTemplate(ctx, nil, actor.TenantID, record.TemplateID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	sectionByID := map[uint64]TemplateSection{}
	for _, section := range sections {
		sectionByID[section.ID] = section
	}
	type preparedRating struct {
		sectionID uint64
		cipher    []byte
		comments  []byte
	}
	prepared := make([]preparedRating, 0, len(input.Ratings))
	seen := map[uint64]struct{}{}
	for _, rating := range input.Ratings {
		sectionID, decodeErr := ids.Decode(ids.PerfSection, strings.TrimSpace(rating.SectionID))
		if decodeErr != nil {
			return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "ratings", Code: "INVALID_SECTION", Message: "评价维度标识格式不正确。"})
		}
		section, exists := sectionByID[sectionID]
		if !exists {
			return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "ratings", Code: "UNKNOWN_SECTION", Message: "评价维度不属于该模板。"})
		}
		if _, duplicate := seen[sectionID]; duplicate {
			return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "ratings", Code: "DUPLICATE_SECTION", Message: "同一评价维度只能提交一次。"})
		}
		seen[sectionID] = struct{}{}
		level := strings.ToUpper(strings.TrimSpace(rating.Rating))
		if _, valid := ratingLevels[strings.ToLower(level)]; !valid {
			return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "ratings", Code: "INVALID_RATING", Message: "维度评级仅支持 S、A、B、C 或 D：" + section.Title})
		}
		sealedRating, sealErr := s.cipher.EncryptString(level)
		if sealErr != nil {
			return ReviewView{}, apperr.Internal
		}
		var sealedComments []byte
		if trimmed := strings.TrimSpace(rating.Comments); trimmed != "" {
			sealedComments, sealErr = s.cipher.EncryptString(trimmed)
			if sealErr != nil {
				return ReviewView{}, apperr.Internal
			}
		}
		prepared = append(prepared, preparedRating{sectionID: sectionID, cipher: sealedRating, comments: sealedComments})
	}
	sealedOverall, err := s.cipher.EncryptString(normalized)
	if err != nil {
		return ReviewView{}, apperr.Internal
	}
	var sealedNarrative []byte
	if trimmed := strings.TrimSpace(input.Narrative); trimmed != "" {
		sealedNarrative, err = s.cipher.EncryptString(trimmed)
		if err != nil {
			return ReviewView{}, apperr.Internal
		}
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, rating := range prepared {
			ratingID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			if upsertErr := s.store.UpsertRating(tx, Rating{
				TenantID: actor.TenantID, ID: ratingID, ReviewID: reviewID, SectionID: rating.sectionID,
				RatingCiphertext: rating.cipher, CommentsCiphertext: rating.comments,
			}); upsertErr != nil {
				return upsertErr
			}
		}
		if updateErr := s.store.UpdateReview(tx, actor.TenantID, reviewID, map[string]any{
			"status": ReviewSubmitted, "overall_rating_ciphertext": sealedOverall,
			"narrative_ciphertext": sealedNarrative, "submitted_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "performance.review.submit", "performance_review", reviewID)
	})
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	return s.GetReview(ctx, reviewID)
}

// AcknowledgeReview records the subject's acknowledgement.
func (s *Service) AcknowledgeReview(ctx context.Context, reviewID uint64) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	record, err := s.store.ReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	subject, err := s.isReviewSubject(ctx, record)
	if err != nil {
		return ReviewView{}, err
	}
	if !subject {
		return ReviewView{}, apperr.PermissionDenied
	}
	if record.Status == ReviewAcknowledged {
		return s.GetReview(ctx, reviewID)
	}
	if record.Status != ReviewSubmitted {
		return ReviewView{}, apperr.InvalidState.WithDetail("只有已提交的评价可以确认。")
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateReview(tx, actor.TenantID, reviewID, map[string]any{
			"status": ReviewAcknowledged, "acknowledged_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "performance.review.acknowledge", "performance_review", reviewID)
	})
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	return s.GetReview(ctx, reviewID)
}

// CycleDistribution returns rating distribution for a cycle.
func (s *Service) CycleDistribution(ctx context.Context, cycleID uint64) (DistributionView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DistributionView{}, err
	}
	if _, err := s.store.CycleByID(ctx, actor.TenantID, cycleID); err != nil {
		return DistributionView{}, apperr.From(err)
	}
	reviews, err := s.store.ReviewsByCycle(ctx, actor.TenantID, cycleID)
	if err != nil {
		return DistributionView{}, apperr.From(err)
	}
	reviews, err = s.reviewsInActorScope(ctx, reviews)
	if err != nil {
		return DistributionView{}, err
	}
	counts := map[string]int{"S": 0, "A": 0, "B": 0, "C": 0, "D": 0}
	submitted := 0
	for _, review := range reviews {
		if review.Status == ReviewDraft {
			continue
		}
		submitted++
		rating, decryptErr := s.cipher.DecryptString(review.OverallRatingCiphertext)
		if decryptErr != nil || rating == "" {
			continue
		}
		counts[rating]++
	}
	return DistributionView{
		CycleID: ids.Encode(ids.PerfCycle, cycleID),
		Total:   len(reviews), Submitted: submitted, Counts: counts,
	}, nil
}

// AddGoalInput adds a goal to a review.
type AddGoalInput struct {
	Title       string
	Description string
	Target      string
}

// AddGoal adds a goal to a draft review.
func (s *Service) AddGoal(ctx context.Context, reviewID uint64, input AddGoalInput) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	record, err := s.store.ReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if record.ReviewerMembershipID != actor.MembershipID {
		return ReviewView{}, apperr.PermissionDenied
	}
	if record.Status != ReviewDraft {
		return ReviewView{}, apperr.InvalidState.WithDetail("只有草稿状态的评价可以维护目标。")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || len([]rune(title)) > 255 {
		return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "title", Code: "INVALID_TITLE", Message: "目标标题不能为空且不超过 255 个字符。"})
	}
	goalID, err := s.store.NewID()
	if err != nil {
		return ReviewView{}, apperr.Internal
	}
	var description []byte
	if trimmed := strings.TrimSpace(input.Description); trimmed != "" {
		description, err = s.cipher.EncryptString(trimmed)
		if err != nil {
			return ReviewView{}, apperr.Internal
		}
	}
	targetJSON := []byte("{}")
	if trimmed := strings.TrimSpace(input.Target); trimmed != "" {
		targetJSON, _ = json.Marshal(map[string]any{"text": trimmed})
	}
	goal := Goal{
		TenantID: actor.TenantID, ID: goalID, ReviewID: reviewID, Title: title,
		DescriptionCiphertext: description, TargetJSON: targetJSON, Status: GoalDraft,
		SortOrder: uint16(time.Now().Unix() % 1000),
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateGoal(tx, goal); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "performance.goal.create", "performance_goal", goalID)
	})
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	return s.GetReview(ctx, reviewID)
}

// GoalUpdateInput 描述一次目标调整。
//
// 结构性字段(标题、目标值)只在草稿阶段可改;确认之后只允许更新
// 进度与结果,避免目标在执行中被悄悄篡改。
type GoalUpdateInput struct {
	Title       string
	Description string
	Target      string
	Result      string
}

// UpdateGoal 调整目标内容或记录进度结果。
func (s *Service) UpdateGoal(ctx context.Context, goalID uint64, input GoalUpdateInput) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	goal, err := s.store.GoalByID(ctx, actor.TenantID, goalID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	record, err := s.store.ReviewByID(ctx, actor.TenantID, goal.ReviewID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if record.ReviewerMembershipID != actor.MembershipID {
		return ReviewView{}, apperr.PermissionDenied
	}
	if record.Status != ReviewDraft {
		return ReviewView{}, apperr.InvalidState.WithDetail("评价已提交,不能再调整目标。")
	}
	updates := map[string]any{}
	if title := strings.TrimSpace(input.Title); title != "" {
		if goal.Status == GoalConfirmed {
			return ReviewView{}, apperr.InvalidState.WithDetail("目标已确认,不能再修改标题;如需变更请新建目标。")
		}
		if len([]rune(title)) > 255 {
			return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "title", Code: "INVALID_TITLE", Message: "目标标题不超过 255 个字符。"})
		}
		updates["title"] = title
	}
	if description := strings.TrimSpace(input.Description); description != "" {
		if goal.Status == GoalConfirmed {
			return ReviewView{}, apperr.InvalidState.WithDetail("目标已确认,不能再修改描述。")
		}
		sealed, sealErr := s.cipher.EncryptString(description)
		if sealErr != nil {
			return ReviewView{}, apperr.Internal
		}
		updates["description_ciphertext"] = sealed
	}
	if target := strings.TrimSpace(input.Target); target != "" {
		if goal.Status == GoalConfirmed {
			return ReviewView{}, apperr.InvalidState.WithDetail("目标已确认,不能再修改目标值。")
		}
		payload, _ := json.Marshal(map[string]any{"text": target})
		updates["target_json"] = payload
	}
	if result := strings.TrimSpace(input.Result); result != "" {
		payload, _ := json.Marshal(map[string]any{"text": result})
		updates["result_json"] = payload
	}
	if len(updates) == 0 {
		return ReviewView{}, apperr.Validation(apperr.FieldError{Field: "title", Code: "NO_CHANGE", Message: "没有需要更新的字段。"})
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateGoal(tx, actor.TenantID, goalID, updates); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "performance.goal.update", "performance_goal", goalID)
	})
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	return s.GetReview(ctx, goal.ReviewID)
}

// ConfirmGoal 由主管确认目标,确认后目标进入执行状态。
func (s *Service) ConfirmGoal(ctx context.Context, goalID uint64) (ReviewView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ReviewView{}, err
	}
	goal, err := s.store.GoalByID(ctx, actor.TenantID, goalID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	record, err := s.store.ReviewByID(ctx, actor.TenantID, goal.ReviewID)
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	if record.ReviewerMembershipID != actor.MembershipID || record.ReviewType != ReviewManager {
		return ReviewView{}, apperr.PermissionDenied
	}
	if goal.Status == GoalConfirmed {
		return s.GetReview(ctx, goal.ReviewID)
	}
	if goal.Status != GoalDraft {
		return ReviewView{}, apperr.InvalidState.WithDetail("只有草稿状态的目标可以确认。")
	}
	if record.Status != ReviewDraft {
		return ReviewView{}, apperr.InvalidState.WithDetail("评价已提交,不能再确认目标。")
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateGoal(tx, actor.TenantID, goalID, map[string]any{"status": GoalConfirmed}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "performance.goal.confirm", "performance_goal", goalID)
	})
	if err != nil {
		return ReviewView{}, apperr.From(err)
	}
	return s.GetReview(ctx, goal.ReviewID)
}

// InterviewNoteInput 描述一次绩效面谈记录的输入。
type InterviewNoteInput struct {
	InterviewedAt string
	Summary       string
	Agreements    string
	NextSteps     string
}

// InterviewNoteView 是面谈记录的对外视图(内容已解密)。
type InterviewNoteView struct {
	NoteID        string `json:"noteId"`
	ReviewID      string `json:"reviewId"`
	InterviewedAt string `json:"interviewedAt"`
	Summary       string `json:"summary,omitempty"`
	Agreements    string `json:"agreements,omitempty"`
	NextSteps     string `json:"nextSteps,omitempty"`
	CreatedAt     string `json:"createdAt"`
}

// AddInterviewNote 追加一条面谈记录。
//
// 面谈通常在评价提交之后进行,因此不限制评价状态;记录只追加不覆盖,
// 便于回溯历史谈过的内容。
func (s *Service) AddInterviewNote(ctx context.Context, reviewID uint64, input InterviewNoteInput) ([]InterviewNoteView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	review, err := s.store.ReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if review.ReviewerMembershipID != actor.MembershipID {
		return nil, apperr.PermissionDenied
	}
	summary := strings.TrimSpace(input.Summary)
	agreements := strings.TrimSpace(input.Agreements)
	nextSteps := strings.TrimSpace(input.NextSteps)
	if summary == "" && agreements == "" && nextSteps == "" {
		return nil, apperr.Validation(apperr.FieldError{Field: "summary", Code: "REQUIRED", Message: "面谈小结、达成的共识与后续计划至少填写一项。"})
	}
	interviewedAt := s.now().UTC()
	if raw := strings.TrimSpace(input.InterviewedAt); raw != "" {
		parsed, parseErr := time.Parse("2006-01-02", raw)
		if parseErr != nil {
			return nil, apperr.Validation(apperr.FieldError{Field: "interviewedAt", Code: "INVALID_DATE", Message: "面谈日期需为 YYYY-MM-DD。"})
		}
		interviewedAt = parsed
	}
	noteID, err := s.store.NewID()
	if err != nil {
		return nil, apperr.Internal
	}
	record := InterviewNote{
		TenantID: actor.TenantID, ID: noteID, ReviewID: review.ID,
		InterviewedAt: interviewedAt, InterviewerMembershipID: actor.MembershipID,
	}
	if summary != "" {
		if record.SummaryCiphertext, err = s.cipher.EncryptString(summary); err != nil {
			return nil, apperr.Internal
		}
	}
	if agreements != "" {
		if record.AgreementsCiphertext, err = s.cipher.EncryptString(agreements); err != nil {
			return nil, apperr.Internal
		}
	}
	if nextSteps != "" {
		if record.NextStepsCiphertext, err = s.cipher.EncryptString(nextSteps); err != nil {
			return nil, apperr.Internal
		}
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateInterviewNote(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "performance.interview.create", "performance_interview_note", noteID)
	})
	if err != nil {
		return nil, err
	}
	return s.ListInterviewNotes(ctx, reviewID)
}

// ListInterviewNotes 列出一条评价的面谈记录。
func (s *Service) ListInterviewNotes(ctx context.Context, reviewID uint64) ([]InterviewNoteView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	review, err := s.store.ReviewByID(ctx, actor.TenantID, reviewID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if _, err := s.authorizeReviewRead(ctx, review, actor.MembershipID); err != nil {
		return nil, err
	}
	records, err := s.store.InterviewNotesByReview(ctx, actor.TenantID, review.ID)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]InterviewNoteView, 0, len(records))
	for _, record := range records {
		view := InterviewNoteView{
			NoteID:        ids.Encode(ids.PerfInterviewNote, record.ID),
			ReviewID:      ids.Encode(ids.PerfReview, record.ReviewID),
			InterviewedAt: record.InterviewedAt.Format("2006-01-02"),
			CreatedAt:     record.CreatedAt.Format(time.RFC3339),
		}
		if plain, decryptErr := s.cipher.DecryptString(record.SummaryCiphertext); decryptErr == nil {
			view.Summary = plain
		}
		if plain, decryptErr := s.cipher.DecryptString(record.AgreementsCiphertext); decryptErr == nil {
			view.Agreements = plain
		}
		if plain, decryptErr := s.cipher.DecryptString(record.NextStepsCiphertext); decryptErr == nil {
			view.NextSteps = plain
		}
		views = append(views, view)
	}
	return views, nil
}

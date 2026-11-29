package performance

import (
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes performance use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds performance REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("performance service is required")
	}
	return &Handlers{service: service, authorizer: authorizer}, nil
}

func (h *Handlers) require(w http.ResponseWriter, r *http.Request, code string) bool {
	if err := authz.Require(r.Context(), h.authorizer, code); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	return true
}

func decodeBody[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var body T
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return body, false
	}
	return body, true
}

func pathID(w http.ResponseWriter, r *http.Request, param, prefix string) (uint64, bool) {
	value, err := ids.Decode(prefix, httpx.PathParam(r, param))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return 0, false
	}
	return value, true
}

// ListCycles handles GET /v1/tenants/{tenantId}/performance/cycles.
func (h *Handlers) ListCycles(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	items, err := h.service.ListCycles(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createCycleRequest struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	CycleType string `json:"cycleType"`
	StartsOn  string `json:"startsOn"`
	EndsOn    string `json:"endsOn"`
}

// CreateCycle handles POST /v1/tenants/{tenantId}/performance/cycles.
func (h *Handlers) CreateCycle(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	body, ok := decodeBody[createCycleRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateCycle(r.Context(), CreateCycleInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// OpenCycle handles
// POST /v1/tenants/{tenantId}/performance/cycles/{cycleId}/actions/open.
func (h *Handlers) OpenCycle(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	cycleID, ok := pathID(w, r, "cycleId", ids.PerfCycle)
	if !ok {
		return
	}
	view, err := h.service.OpenCycle(r.Context(), cycleID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// Distribution handles
// GET /v1/tenants/{tenantId}/performance/cycles/{cycleId}/distribution.
func (h *Handlers) Distribution(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	cycleID, ok := pathID(w, r, "cycleId", ids.PerfCycle)
	if !ok {
		return
	}
	view, err := h.service.CycleDistribution(r.Context(), cycleID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListTemplates handles GET /v1/tenants/{tenantId}/performance/templates.
func (h *Handlers) ListTemplates(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	items, err := h.service.ListTemplates(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type sectionRequest struct {
	Code        string   `json:"code"`
	Title       string   `json:"title"`
	SectionType string   `json:"sectionType"`
	Weight      *float64 `json:"weight"`
}

type createTemplateRequest struct {
	Code     string           `json:"code"`
	Name     string           `json:"name"`
	Sections []sectionRequest `json:"sections"`
}

// CreateTemplate handles POST /v1/tenants/{tenantId}/performance/templates.
func (h *Handlers) CreateTemplate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	body, ok := decodeBody[createTemplateRequest](w, r)
	if !ok {
		return
	}
	sections := make([]SectionView, 0, len(body.Sections))
	for _, section := range body.Sections {
		sections = append(sections, SectionView{Code: section.Code, Title: section.Title, SectionType: section.SectionType, Weight: section.Weight})
	}
	view, err := h.service.CreateTemplate(r.Context(), CreateTemplateInput{Code: body.Code, Name: body.Name, Sections: sections})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type createReviewRequest struct {
	CycleID              string `json:"cycleId"`
	TemplateID           string `json:"templateId"`
	SubjectEmploymentID  string `json:"subjectEmploymentId"`
	ReviewerMembershipID string `json:"reviewerMembershipId"`
	ReviewType           string `json:"reviewType"`
}

// ListReviews handles GET /v1/tenants/{tenantId}/performance/reviews.
func (h *Handlers) ListReviews(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	query := r.URL.Query()
	cycleID := uint64(0)
	if trimmed := strings.TrimSpace(query.Get("cycleId")); trimmed != "" {
		decoded, err := ids.Decode(ids.PerfCycle, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("cycleId 格式不正确。"))
			return
		}
		cycleID = decoded
	}
	employmentID := uint64(0)
	if trimmed := strings.TrimSpace(query.Get("employmentId")); trimmed != "" {
		decoded, err := ids.Decode(ids.Employment, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		employmentID = decoded
	}
	items, err := h.service.ListReviews(r.Context(), cycleID, employmentID, query.Get("status"), query.Get("mine") == "true")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateReview handles POST /v1/tenants/{tenantId}/performance/reviews.
func (h *Handlers) CreateReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	body, ok := decodeBody[createReviewRequest](w, r)
	if !ok {
		return
	}
	cycleID, err := ids.Decode(ids.PerfCycle, strings.TrimSpace(body.CycleID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "cycleId", Code: "INVALID_ID", Message: "绩效周期标识格式不正确。"}))
		return
	}
	templateID, err := ids.Decode(ids.PerfTemplate, strings.TrimSpace(body.TemplateID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "templateId", Code: "INVALID_ID", Message: "评价模板标识格式不正确。"}))
		return
	}
	subjectID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.SubjectEmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "subjectEmploymentId", Code: "INVALID_ID", Message: "评价对象标识格式不正确。"}))
		return
	}
	reviewerID := uint64(0)
	if trimmed := strings.TrimSpace(body.ReviewerMembershipID); trimmed != "" {
		reviewerID, err = ids.Decode(ids.Membership, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("reviewerMembershipId 格式不正确。"))
			return
		}
	}
	reviewers, _ := h.authorizer.(reviewerDirectory)
	view, createErr := h.service.createReview(r.Context(), CreateReviewInput{
		CycleID: cycleID, TemplateID: templateID, SubjectEmploymentID: subjectID,
		ReviewerMembershipID: reviewerID, ReviewType: body.ReviewType,
	}, reviewers)
	if createErr != nil {
		httpx.WriteError(w, r, createErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetReview handles GET /v1/tenants/{tenantId}/performance/reviews/{reviewId}.
func (h *Handlers) GetReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.PerfReview)
	if !ok {
		return
	}
	view, err := h.service.GetReview(r.Context(), reviewID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type submitRatingRequest struct {
	SectionID string `json:"sectionId"`
	Rating    string `json:"rating"`
	Comments  string `json:"comments"`
}

type submitReviewRequest struct {
	OverallRating string                `json:"overallRating"`
	Narrative     string                `json:"narrative"`
	Ratings       []submitRatingRequest `json:"ratings"`
}

// SubmitReview handles
// POST /v1/tenants/{tenantId}/performance/reviews/{reviewId}/actions/submit.
func (h *Handlers) SubmitReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.PerfReview)
	if !ok {
		return
	}
	body, ok := decodeBody[submitReviewRequest](w, r)
	if !ok {
		return
	}
	ratings := make([]RatingInput, 0, len(body.Ratings))
	for _, rating := range body.Ratings {
		ratings = append(ratings, RatingInput(rating))
	}
	view, err := h.service.SubmitReview(r.Context(), reviewID, SubmitReviewInput{
		OverallRating: body.OverallRating, Narrative: body.Narrative, Ratings: ratings,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// AcknowledgeReview handles
// POST /v1/tenants/{tenantId}/performance/reviews/{reviewId}/actions/acknowledge.
func (h *Handlers) AcknowledgeReview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.PerfReview)
	if !ok {
		return
	}
	view, err := h.service.AcknowledgeReview(r.Context(), reviewID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type addGoalRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Target      string `json:"target"`
}

// AddGoal handles POST
// /v1/tenants/{tenantId}/performance/reviews/{reviewId}/goals.
func (h *Handlers) AddGoal(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.PerfReview)
	if !ok {
		return
	}
	body, ok := decodeBody[addGoalRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.AddGoal(r.Context(), reviewID, AddGoalInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// CloseCycle handles POST /v1/tenants/{tenantId}/performance/cycles/{cycleId}/actions/close.
func (h *Handlers) CloseCycle(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	cycleID, ok := pathID(w, r, "cycleId", ids.PerfCycle)
	if !ok {
		return
	}
	view, err := h.service.CloseCycle(r.Context(), cycleID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- goals

type updateGoalRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Target      string `json:"target"`
	Result      string `json:"result"`
}

// UpdateGoal handles PATCH /v1/tenants/{tenantId}/performance/goals/{goalId}.
func (h *Handlers) UpdateGoal(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	goalID, ok := pathID(w, r, "goalId", ids.PerfGoal)
	if !ok {
		return
	}
	body, ok := decodeBody[updateGoalRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateGoal(r.Context(), goalID, GoalUpdateInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ConfirmGoal handles POST /v1/tenants/{tenantId}/performance/goals/{goalId}/actions/confirm.
func (h *Handlers) ConfirmGoal(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	goalID, ok := pathID(w, r, "goalId", ids.PerfGoal)
	if !ok {
		return
	}
	view, err := h.service.ConfirmGoal(r.Context(), goalID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- interview notes

type interviewNoteRequest struct {
	InterviewedAt string `json:"interviewedAt"`
	Summary       string `json:"summary"`
	Agreements    string `json:"agreements"`
	NextSteps     string `json:"nextSteps"`
}

// ListInterviewNotes handles GET /v1/tenants/{tenantId}/performance/reviews/{reviewId}/interview-notes.
func (h *Handlers) ListInterviewNotes(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.read") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.PerfReview)
	if !ok {
		return
	}
	items, err := h.service.ListInterviewNotes(r.Context(), reviewID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// AddInterviewNote handles POST /v1/tenants/{tenantId}/performance/reviews/{reviewId}/interview-notes.
func (h *Handlers) AddInterviewNote(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "performance.review.write") {
		return
	}
	reviewID, ok := pathID(w, r, "reviewId", ids.PerfReview)
	if !ok {
		return
	}
	body, ok := decodeBody[interviewNoteRequest](w, r)
	if !ok {
		return
	}
	items, err := h.service.AddInterviewNote(r.Context(), reviewID, InterviewNoteInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"items": items})
}

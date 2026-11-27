package training

import (
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes training use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds training REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("training service is required")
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

// ListCourses handles GET /v1/tenants/{tenantId}/training/courses.
func (h *Handlers) ListCourses(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.read") {
		return
	}
	items, err := h.service.ListCourses(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createCourseRequest struct {
	Code            string `json:"code"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	DeliveryType    string `json:"deliveryType"`
	DurationMinutes uint32 `json:"durationMinutes"`
	InstructorName  string `json:"instructorName"`
}

// CreateCourse handles POST /v1/tenants/{tenantId}/training/courses.
func (h *Handlers) CreateCourse(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.write") {
		return
	}
	body, ok := decodeBody[createCourseRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateCourse(r.Context(), CreateCourseInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// PublishCourse handles
// POST /v1/tenants/{tenantId}/training/courses/{courseId}/actions/publish.
func (h *Handlers) PublishCourse(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.write") {
		return
	}
	courseID, ok := pathID(w, r, "courseId", ids.TrainingCourse)
	if !ok {
		return
	}
	view, err := h.service.PublishCourse(r.Context(), courseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListSessions handles
// GET /v1/tenants/{tenantId}/training/courses/{courseId}/sessions.
func (h *Handlers) ListSessions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.read") {
		return
	}
	courseID, ok := pathID(w, r, "courseId", ids.TrainingCourse)
	if !ok {
		return
	}
	items, err := h.service.ListSessions(r.Context(), courseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createSessionRequest struct {
	Code       string `json:"code"`
	StartsAt   string `json:"startsAt"`
	EndsAt     string `json:"endsAt"`
	Timezone   string `json:"timezone"`
	Capacity   uint16 `json:"capacity"`
	Objectives string `json:"objectives"`
}

// CreateSession handles
// POST /v1/tenants/{tenantId}/training/courses/{courseId}/sessions.
func (h *Handlers) CreateSession(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.write") {
		return
	}
	courseID, ok := pathID(w, r, "courseId", ids.TrainingCourse)
	if !ok {
		return
	}
	body, ok := decodeBody[createSessionRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateSession(r.Context(), CreateSessionInput{
		CourseID: courseID, Code: body.Code, StartsAt: body.StartsAt, EndsAt: body.EndsAt,
		Timezone: body.Timezone, Capacity: body.Capacity, Objectives: body.Objectives,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListEnrollments handles GET /v1/tenants/{tenantId}/training/enrollments.
func (h *Handlers) ListEnrollments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.read") {
		return
	}
	// Operators holding the course write permission review records across their scope.
	allVisible := authz.Require(r.Context(), h.authorizer, "training.course.write") == nil
	items, err := h.service.ListEnrollmentRecords(r.Context(), allVisible)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type enrollRequest struct {
	EmploymentID string `json:"employmentId"`
}

// Enroll handles
// POST /v1/tenants/{tenantId}/training/sessions/{sessionId}/enrollments.
func (h *Handlers) Enroll(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.read") {
		return
	}
	sessionID, ok := pathID(w, r, "sessionId", ids.TrainingSession)
	if !ok {
		return
	}
	var body enrollRequest
	if r.ContentLength > 0 {
		decoded, decodedOK := decodeBody[enrollRequest](w, r)
		if !decodedOK {
			return
		}
		body = decoded
	}
	employmentID := uint64(0)
	if trimmed := strings.TrimSpace(body.EmploymentID); trimmed != "" {
		decoded, err := ids.Decode(ids.Employment, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
			return
		}
		employmentID = decoded
	}
	// Operators holding the course write permission may assign any employee inside
	// their visibility; everyone else can only enroll themselves.
	allowOthers := authz.Require(r.Context(), h.authorizer, "training.course.write") == nil
	view, err := h.service.Enroll(r.Context(), EnrollInput{SessionID: sessionID, EmploymentID: employmentID, AllowOthers: allowOthers})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type completeEnrollmentRequest struct {
	Result         string `json:"result"`
	LearnedMinutes uint32 `json:"learnedMinutes"`
}

// CompleteEnrollment handles
// POST /v1/tenants/{tenantId}/training/enrollments/{enrollmentId}/actions/complete.
func (h *Handlers) CompleteEnrollment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "training.course.read") {
		return
	}
	enrollmentID, ok := pathID(w, r, "enrollmentId", ids.Enrollment)
	if !ok {
		return
	}
	var body completeEnrollmentRequest
	if r.ContentLength > 0 {
		decoded, decodedOK := decodeBody[completeEnrollmentRequest](w, r)
		if !decodedOK {
			return
		}
		body = decoded
	}
	input := CompleteEnrollmentInput{Result: body.Result, LearnedMinutes: body.LearnedMinutes}
	input.AllowOthers = authz.Require(r.Context(), h.authorizer, "training.course.write") == nil
	view, err := h.service.CompleteEnrollment(r.Context(), enrollmentID, input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

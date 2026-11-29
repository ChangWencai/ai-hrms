package recruitment

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/documentparser"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
)

// Handlers exposes recruitment use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds recruitment REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("recruitment service is required")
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

// ---------------------------------------------------------------- requisitions

type createRequisitionRequest struct {
	DepartmentID              string `json:"departmentId"`
	PositionID                string `json:"positionId"`
	HiringManagerMembershipID string `json:"hiringManagerMembershipId"`
	Headcount                 uint16 `json:"headcount"`
	TargetStartOn             string `json:"targetStartOn"`
	SalaryMin                 string `json:"salaryMin"`
	SalaryMax                 string `json:"salaryMax"`
	Currency                  string `json:"currency"`
	Requirements              string `json:"requirements"`
}

// ListRequisitions handles GET /v1/tenants/{tenantId}/requisitions.
func (h *Handlers) ListRequisitions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.requisition.read") {
		return
	}
	items, err := h.service.ListRequisitions(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateRequisition handles POST /v1/tenants/{tenantId}/requisitions.
func (h *Handlers) CreateRequisition(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.requisition.write") {
		return
	}
	body, ok := decodeBody[createRequisitionRequest](w, r)
	if !ok {
		return
	}
	departmentID, err := ids.Decode(ids.Department, strings.TrimSpace(body.DepartmentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
		return
	}
	input := CreateRequisitionInput{
		DepartmentID:   departmentID,
		Headcount:      body.Headcount,
		TargetStartOn:  body.TargetStartOn,
		SalaryMin:      body.SalaryMin,
		SalaryMax:      body.SalaryMax,
		Currency:       body.Currency,
		Requirements:   body.Requirements,
		IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")),
	}
	if trimmed := strings.TrimSpace(body.PositionID); trimmed != "" {
		if input.PositionID, err = ids.Decode(ids.Position, trimmed); err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("positionId 格式不正确。"))
			return
		}
	}
	if trimmed := strings.TrimSpace(body.HiringManagerMembershipID); trimmed != "" {
		if input.HiringManagerMembershipID, err = ids.Decode(ids.Membership, trimmed); err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("hiringManagerMembershipId 格式不正确。"))
			return
		}
	}
	view, err := h.service.CreateRequisition(r.Context(), input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetRequisition handles GET /v1/tenants/{tenantId}/requisitions/{requisitionId}.
func (h *Handlers) GetRequisition(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.requisition.read") {
		return
	}
	requisitionID, ok := pathID(w, r, "requisitionId", ids.Requisition)
	if !ok {
		return
	}
	view, err := h.service.GetRequisition(r.Context(), requisitionID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// SubmitRequisition handles
// POST /v1/tenants/{tenantId}/requisitions/{requisitionId}/actions/submit.
func (h *Handlers) SubmitRequisition(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.requisition.write") {
		return
	}
	requisitionID, ok := pathID(w, r, "requisitionId", ids.Requisition)
	if !ok {
		return
	}
	view, err := h.service.SubmitRequisition(r.Context(), requisitionID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- candidates

type createCandidateRequest struct {
	FullName       string `json:"fullName"`
	Phone          string `json:"phone"`
	Email          string `json:"email"`
	CurrentCompany string `json:"currentCompany"`
	CurrentTitle   string `json:"currentTitle"`
	SourceCode     string `json:"sourceCode"`
}

// ListCandidates handles GET /v1/tenants/{tenantId}/candidates.
func (h *Handlers) ListCandidates(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	items, err := h.service.ListCandidates(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateCandidate handles POST /v1/tenants/{tenantId}/candidates.
func (h *Handlers) CreateCandidate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	body, ok := decodeBody[createCandidateRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateCandidate(r.Context(), CreateCandidateInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetCandidate handles GET /v1/tenants/{tenantId}/candidates/{candidateId}.
func (h *Handlers) GetCandidate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	candidateID, ok := pathID(w, r, "candidateId", ids.Candidate)
	if !ok {
		return
	}
	view, err := h.service.GetCandidate(r.Context(), candidateID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- applications

type createApplicationRequest struct {
	CandidateID   string `json:"candidateId"`
	RequisitionID string `json:"requisitionId"`
}

// ListApplications handles GET /v1/tenants/{tenantId}/applications.
func (h *Handlers) ListApplications(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	query := r.URL.Query()
	requisitionID := uint64(0)
	if trimmed := strings.TrimSpace(query.Get("requisitionId")); trimmed != "" {
		decoded, err := ids.Decode(ids.Requisition, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("requisitionId 格式不正确。"))
			return
		}
		requisitionID = decoded
	}
	candidateID := uint64(0)
	if trimmed := strings.TrimSpace(query.Get("candidateId")); trimmed != "" {
		decoded, err := ids.Decode(ids.Candidate, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("candidateId 格式不正确。"))
			return
		}
		candidateID = decoded
	}
	items, err := h.service.ListApplications(r.Context(), requisitionID, candidateID, query.Get("stage"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// CreateApplication handles POST /v1/tenants/{tenantId}/applications.
func (h *Handlers) CreateApplication(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	body, ok := decodeBody[createApplicationRequest](w, r)
	if !ok {
		return
	}
	candidateID, err := ids.Decode(ids.Candidate, strings.TrimSpace(body.CandidateID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "candidateId", Code: "INVALID_ID", Message: "候选人标识格式不正确。"}))
		return
	}
	requisitionID, err := ids.Decode(ids.Requisition, strings.TrimSpace(body.RequisitionID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "requisitionId", Code: "INVALID_ID", Message: "招聘需求标识格式不正确。"}))
		return
	}
	view, err := h.service.CreateApplication(r.Context(), CreateApplicationInput{CandidateID: candidateID, RequisitionID: requisitionID})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetApplication handles GET /v1/tenants/{tenantId}/applications/{applicationId}.
func (h *Handlers) GetApplication(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.Application)
	if !ok {
		return
	}
	view, err := h.service.GetApplication(r.Context(), applicationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type advanceApplicationRequest struct {
	Stage      string `json:"stage"`
	ReasonCode string `json:"reasonCode"`
}

// AdvanceApplication handles
// POST /v1/tenants/{tenantId}/applications/{applicationId}/actions/advance.
func (h *Handlers) AdvanceApplication(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.Application)
	if !ok {
		return
	}
	body, ok := decodeBody[advanceApplicationRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.AdvanceApplication(r.Context(), applicationID, AdvanceApplicationInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- interviews

type scheduleInterviewRequest struct {
	Round      uint16 `json:"round"`
	Type       string `json:"type"`
	StartAt    string `json:"startAt"`
	EndAt      string `json:"endAt"`
	Timezone   string `json:"timezone"`
	MeetingRef string `json:"meetingRef"`
}

// ListInterviews handles GET
// /v1/tenants/{tenantId}/applications/{applicationId}/interviews.
func (h *Handlers) ListInterviews(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.Application)
	if !ok {
		return
	}
	items, err := h.service.ListInterviews(r.Context(), applicationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ScheduleInterview handles POST
// /v1/tenants/{tenantId}/applications/{applicationId}/interviews.
func (h *Handlers) ScheduleInterview(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.Application)
	if !ok {
		return
	}
	body, ok := decodeBody[scheduleInterviewRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.ScheduleInterview(r.Context(), applicationID, ScheduleInterviewInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type submitFeedbackRequest struct {
	Recommendation string `json:"recommendation"`
	Feedback       string `json:"feedback"`
	Evidence       string `json:"evidence"`
}

// SubmitInterviewFeedback handles POST
// /v1/tenants/{tenantId}/interviews/{interviewId}/feedback.
func (h *Handlers) SubmitInterviewFeedback(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	interviewID, ok := pathID(w, r, "interviewId", ids.Interview)
	if !ok {
		return
	}
	body, ok := decodeBody[submitFeedbackRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.SubmitInterviewFeedback(r.Context(), interviewID, SubmitFeedbackInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- offers

// ListOffers handles GET /v1/tenants/{tenantId}/applications/{applicationId}/offers.
func (h *Handlers) ListOffers(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.Application)
	if !ok {
		return
	}
	items, err := h.service.ListOffers(r.Context(), applicationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createOfferRequest struct {
	Compensation string `json:"compensation"`
	Currency     string `json:"currency"`
	ExpiresAt    string `json:"expiresAt"`
}

// CreateOffer handles POST
// /v1/tenants/{tenantId}/applications/{applicationId}/offers.
func (h *Handlers) CreateOffer(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	applicationID, ok := pathID(w, r, "applicationId", ids.Application)
	if !ok {
		return
	}
	body, ok := decodeBody[createOfferRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateOffer(r.Context(), applicationID, CreateOfferInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// SubmitOffer submits a draft through Workflow for approval.
func (h *Handlers) SubmitOffer(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	offerID, ok := pathID(w, r, "offerId", ids.Offer)
	if !ok {
		return
	}
	view, err := h.service.SubmitOffer(r.Context(), offerID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// IssueOffer handles
// POST /v1/tenants/{tenantId}/offers/{offerId}/actions/issue.
func (h *Handlers) IssueOffer(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	offerID, ok := pathID(w, r, "offerId", ids.Offer)
	if !ok {
		return
	}
	view, err := h.service.IssueOffer(r.Context(), offerID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type respondOfferRequest struct {
	Accepted bool `json:"accepted"`
}

// RespondOffer handles
// POST /v1/tenants/{tenantId}/offers/{offerId}/actions/respond.
func (h *Handlers) RespondOffer(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	offerID, ok := pathID(w, r, "offerId", ids.Offer)
	if !ok {
		return
	}
	body, ok := decodeBody[respondOfferRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.RespondOffer(r.Context(), offerID, RespondOfferInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type attachCandidateDocumentRequest struct {
	CandidateID  string  `json:"candidateId"`
	FileObjectID string  `json:"fileObjectId"`
	DocumentType string  `json:"documentType"`
	PageCount    *uint16 `json:"pageCount"`
}

// AttachCandidateDocument handles
// POST /v1/tenants/{tenantId}/candidates/{candidateId}/documents.
func (h *Handlers) AttachCandidateDocument(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	candidateID, ok := pathID(w, r, "candidateId", ids.Candidate)
	if !ok {
		return
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mediaType {
	case documentparser.PDF, documentparser.DOCX, "text/plain":
		content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				httpx.WriteError(w, r, apperr.PayloadTooLarge)
			} else {
				httpx.WriteError(w, r, apperr.BadRequest)
			}
			return
		}
		view, err := h.service.UploadPrivateResume(r.Context(), candidateID, mediaType, content)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, view)
		return
	}
	body, ok := decodeBody[attachCandidateDocumentRequest](w, r)
	if !ok {
		return
	}
	fileObjectID, err := ids.Decode(ids.FileObject, strings.TrimSpace(body.FileObjectID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("fileObjectId 格式不正确。"))
		return
	}
	view, err := h.service.AttachCandidateDocument(r.Context(), AttachCandidateDocumentInput{
		CandidateID: candidateID, FileObjectID: fileObjectID,
		DocumentType: body.DocumentType, PageCount: body.PageCount,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListCandidateDocuments handles
// GET /v1/tenants/{tenantId}/candidates/{candidateId}/documents.
func (h *Handlers) ListCandidateDocuments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	candidateID, ok := pathID(w, r, "candidateId", ids.Candidate)
	if !ok {
		return
	}
	items, err := h.service.ListCandidateDocuments(r.Context(), candidateID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type attachEmploymentDocumentRequest struct {
	EmploymentID string `json:"employmentId"`
	FileObjectID string `json:"fileObjectId"`
	DocumentType string `json:"documentType"`
	DocumentNo   string `json:"documentNo"`
	SignedOn     string `json:"signedOn"`
	ValidFrom    string `json:"validFrom"`
	ValidTo      string `json:"validTo"`
}

// AttachEmploymentDocument handles POST /v1/tenants/{tenantId}/employment-documents.
func (h *Handlers) AttachEmploymentDocument(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.contract.write") {
		return
	}
	body, ok := decodeBody[attachEmploymentDocumentRequest](w, r)
	if !ok {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(body.EmploymentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	fileObjectID, err := ids.Decode(ids.FileObject, strings.TrimSpace(body.FileObjectID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("fileObjectId 格式不正确。"))
		return
	}
	view, err := h.service.AttachEmploymentDocument(r.Context(), AttachEmploymentDocumentInput{
		EmploymentID: employmentID, FileObjectID: fileObjectID, DocumentType: body.DocumentType,
		DocumentNo: body.DocumentNo, SignedOn: body.SignedOn, ValidFrom: body.ValidFrom, ValidTo: body.ValidTo,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListEmploymentDocuments handles GET /v1/tenants/{tenantId}/employment-documents.
func (h *Handlers) ListEmploymentDocuments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.contract.read") {
		return
	}
	employmentID, err := ids.Decode(ids.Employment, strings.TrimSpace(r.URL.Query().Get("employmentId")))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("employmentId 格式不正确。"))
		return
	}
	items, err := h.service.ListEmploymentDocuments(r.Context(), employmentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ListExpiringEmploymentDocuments handles GET /v1/tenants/{tenantId}/employment-documents:expiring.
func (h *Handlers) ListExpiringEmploymentDocuments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "employee.contract.read") {
		return
	}
	withinDays := 60
	if raw := strings.TrimSpace(r.URL.Query().Get("withinDays")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("withinDays 必须为整数。"))
			return
		}
		withinDays = parsed
	}
	items, err := h.service.ListExpiringEmploymentDocuments(r.Context(), withinDays)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type recordResumeParseRequest struct {
	CandidateDocumentID string   `json:"candidateDocumentId"`
	ParserVersion       string   `json:"parserVersion"`
	ModelCode           string   `json:"modelCode"`
	ParsedData          string   `json:"parsedData"`
	Evidence            string   `json:"evidence"`
	Confidence          *float64 `json:"confidence"`
}

// RecordResumeParse handles POST /v1/tenants/{tenantId}/resume-parses.
func (h *Handlers) RecordResumeParse(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	body, ok := decodeBody[recordResumeParseRequest](w, r)
	if !ok {
		return
	}
	documentID, err := ids.Decode(ids.CandidateDocument, strings.TrimSpace(body.CandidateDocumentID))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("candidateDocumentId 格式不正确。"))
		return
	}
	var view ResumeParseView
	if body.ParserVersion == "" && body.ModelCode == "" && body.ParsedData == "" && body.Evidence == "" && body.Confidence == nil {
		view, err = h.service.ExtractPrivateResume(r.Context(), documentID)
	} else {
		view, err = h.service.RecordResumeParse(r.Context(), RecordResumeParseInput{
			CandidateDocumentID: documentID, ParserVersion: body.ParserVersion, ModelCode: body.ModelCode,
			ParsedData: body.ParsedData, Evidence: body.Evidence, Confidence: body.Confidence,
		})
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListResumeParses handles GET /v1/tenants/{tenantId}/resume-parses.
func (h *Handlers) ListResumeParses(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.read") {
		return
	}
	documentID, err := ids.Decode(ids.CandidateDocument, strings.TrimSpace(r.URL.Query().Get("candidateDocumentId")))
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("candidateDocumentId 格式不正确。"))
		return
	}
	items, err := h.service.ListResumeParses(r.Context(), documentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ReviewResumeParse handles POST /v1/tenants/{tenantId}/resume-parses/{parseId}/actions/review.
func (h *Handlers) ReviewResumeParse(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "recruitment.candidate.write") {
		return
	}
	parseID, ok := pathID(w, r, "parseId", ids.ResumeParse)
	if !ok {
		return
	}
	view, err := h.service.ReviewResumeParse(r.Context(), parseID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type renewEmploymentDocumentRequest struct {
	FileObjectID uint64 `json:"fileObjectId"`
	DocumentNo   string `json:"documentNo"`
	SignedOn     string `json:"signedOn"`
	ValidFrom    string `json:"validFrom"`
	ValidTo      string `json:"validTo"`
}

// RenewEmploymentDocument handles
// POST /v1/tenants/{tenantId}/employment-documents/{documentId}/actions/renew.
func (h *Handlers) RenewEmploymentDocument(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, string(permission.EmployeeContractWrite)) {
		return
	}
	documentID, ok := pathID(w, r, "documentId", ids.EmploymentDocument)
	if !ok {
		return
	}
	body, ok := decodeBody[renewEmploymentDocumentRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.RenewEmploymentDocument(r.Context(), documentID, RenewEmploymentDocumentInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

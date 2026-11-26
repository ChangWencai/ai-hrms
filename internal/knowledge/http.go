package knowledge

import (
	"io"
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes knowledge use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds knowledge REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("knowledge service is required")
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

// ---------------------------------------------------------------- bases

// ListBases handles GET /v1/tenants/{tenantId}/knowledge/bases.
func (h *Handlers) ListBases(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.base.read") {
		return
	}
	items, err := h.service.ListBases(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createBaseRequest struct {
	Code              string `json:"code"`
	Name              string `json:"name"`
	DefaultVisibility string `json:"defaultVisibility"`
}

// CreateBase handles POST /v1/tenants/{tenantId}/knowledge/bases.
func (h *Handlers) CreateBase(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.base.write") {
		return
	}
	body, ok := decodeBody[createBaseRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateBase(r.Context(), CreateBaseInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ---------------------------------------------------------------- documents

type uploadDocumentRequest struct {
	KnowledgeBaseID string `json:"knowledgeBaseId"`
	Title           string `json:"title"`
	Visibility      string `json:"visibility"`
	Classification  string `json:"classification"`
	EffectiveFrom   string `json:"effectiveFrom"`
	EffectiveTo     string `json:"effectiveTo"`
	MimeType        string `json:"mimeType"`
	ByteSize        int64  `json:"byteSize"`
	SourceURI       string `json:"sourceUri"`
}

// UploadDocument handles POST /v1/tenants/{tenantId}/knowledge/documents:upload.
func (h *Handlers) UploadDocument(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.write") {
		return
	}
	body, ok := decodeBody[uploadDocumentRequest](w, r)
	if !ok {
		return
	}
	baseID, err := ids.Decode(ids.KnowledgeBase, strings.TrimSpace(body.KnowledgeBaseID))
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "knowledgeBaseId", Code: "INVALID_ID", Message: "知识库标识格式不正确。"}))
		return
	}
	session, err := h.service.UploadDocument(r.Context(), UploadDocumentInput{
		KnowledgeBaseID: baseID,
		Title:           body.Title,
		Visibility:      body.Visibility,
		Classification:  body.Classification,
		EffectiveFrom:   body.EffectiveFrom,
		EffectiveTo:     body.EffectiveTo,
		MimeType:        body.MimeType,
		ByteSize:        body.ByteSize,
		SourceURI:       body.SourceURI,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, session)
}

// StoreFileContent handles PUT
// /v1/tenants/{tenantId}/files/{fileObjectId}/content. The embedded profile
// uploads straight to the API instead of an object storage pre-signed URL.
func (h *Handlers) StoreFileContent(w http.ResponseWriter, r *http.Request) {
	fileID, ok := pathID(w, r, "fileObjectId", ids.FileObject)
	if !ok {
		return
	}
	limited := io.LimitReader(r.Body, h.service.maxUploadBytes+1)
	content, err := io.ReadAll(limited)
	if err != nil {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("读取上传内容失败。"))
		return
	}
	token := r.Header.Get("X-Upload-Token")
	if err := h.service.StoreUploadedContent(r.Context(), fileID, token, content); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type finalizeDocumentRequest struct {
	ContentSHA256 string `json:"contentSha256"`
	MimeType      string `json:"mimeType"`
	ByteSize      int64  `json:"byteSize"`
}

// FinalizeDocument handles
// POST /v1/tenants/{tenantId}/knowledge/documents/{documentId}:finalize.
func (h *Handlers) FinalizeDocument(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.write") {
		return
	}
	documentID, ok := pathID(w, r, "documentId", ids.Document)
	if !ok {
		return
	}
	body, ok := decodeBody[finalizeDocumentRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.FinalizeDocument(r.Context(), documentID, FinalizeDocumentInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, view)
}

// GetDocument handles GET
// /v1/tenants/{tenantId}/knowledge/documents/{documentId}.
func (h *Handlers) GetDocument(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.read") {
		return
	}
	documentID, ok := pathID(w, r, "documentId", ids.Document)
	if !ok {
		return
	}
	view, err := h.service.GetDocument(r.Context(), documentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListDocuments handles GET /v1/tenants/{tenantId}/knowledge/documents.
func (h *Handlers) ListDocuments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.read") {
		return
	}
	baseIDs := []uint64{}
	for _, raw := range strings.Split(r.URL.Query().Get("knowledgeBaseIds"), ",") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		decoded, err := ids.Decode(ids.KnowledgeBase, trimmed)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("knowledgeBaseIds 格式不正确。"))
			return
		}
		baseIDs = append(baseIDs, decoded)
	}
	items, err := h.service.ListDocuments(r.Context(), baseIDs, r.URL.Query().Get("status"), 50)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type replaceACLRequest struct {
	Grants []aclGrantRequest `json:"grants"`
}

type aclGrantRequest struct {
	PrincipalType string `json:"principalType"`
	PrincipalID   string `json:"principalId"`
}

// ReplaceACL handles PUT
// /v1/tenants/{tenantId}/knowledge/documents/{documentId}/acl.
func (h *Handlers) ReplaceACL(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.write") {
		return
	}
	documentID, ok := pathID(w, r, "documentId", ids.Document)
	if !ok {
		return
	}
	body, ok := decodeBody[replaceACLRequest](w, r)
	if !ok {
		return
	}
	grants := make([]ACLGrantInput, 0, len(body.Grants))
	for _, grant := range body.Grants {
		principalType := strings.TrimSpace(grant.PrincipalType)
		var (
			principalID uint64
			err         error
		)
		switch principalType {
		case PrincipalMembership:
			principalID, err = ids.Decode(ids.Membership, strings.TrimSpace(grant.PrincipalID))
		case PrincipalRole:
			principalID, err = ids.Decode(ids.Role, strings.TrimSpace(grant.PrincipalID))
		case PrincipalDepartment:
			principalID, err = ids.Decode(ids.Department, strings.TrimSpace(grant.PrincipalID))
		default:
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "grants", Code: "INVALID_PRINCIPAL_TYPE", Message: "授权主体类型仅支持 membership、role 或 department。"}))
			return
		}
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("授权主体标识格式不正确。"))
			return
		}
		grants = append(grants, ACLGrantInput{PrincipalType: principalType, PrincipalID: principalID})
	}
	view, err := h.service.ReplaceACL(r.Context(), documentID, grants)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- search

type searchRequest struct {
	Query            string   `json:"query"`
	KnowledgeBaseIDs []string `json:"knowledgeBaseIds"`
	TopK             int      `json:"topK"`
}

// Search handles POST /v1/tenants/{tenantId}/knowledge/search.
func (h *Handlers) Search(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.read") {
		return
	}
	body, ok := decodeBody[searchRequest](w, r)
	if !ok {
		return
	}
	baseIDs := make([]uint64, 0, len(body.KnowledgeBaseIDs))
	for _, raw := range body.KnowledgeBaseIDs {
		decoded, err := ids.Decode(ids.KnowledgeBase, strings.TrimSpace(raw))
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("knowledgeBaseIds 格式不正确。"))
			return
		}
		baseIDs = append(baseIDs, decoded)
	}
	response, err := h.service.Search(r.Context(), SearchInput{Query: body.Query, KnowledgeBaseIDs: baseIDs, TopK: body.TopK})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

// GetCitation handles GET
// /v1/tenants/{tenantId}/knowledge/citations/{citationId}.
func (h *Handlers) GetCitation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.read") {
		return
	}
	citationID, ok := pathID(w, r, "citationId", ids.Citation)
	if !ok {
		return
	}
	citation, err := h.service.GetCitation(r.Context(), citationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, citation)
}

// RetryDocumentIndexing handles
// POST /v1/tenants/{tenantId}/knowledge/documents/{documentId}/actions/retry.
func (h *Handlers) RetryDocumentIndexing(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "knowledge.document.write") {
		return
	}
	documentID, ok := pathID(w, r, "documentId", ids.Document)
	if !ok {
		return
	}
	view, err := h.service.RetryDocumentIndexing(r.Context(), documentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, view)
}

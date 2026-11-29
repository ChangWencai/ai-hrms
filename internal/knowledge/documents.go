package knowledge

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"encoding/json"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/documentparser"
	"example.com/aihr/hrms/internal/platform/embedding"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/platform/vectorstore"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// allowedUploadTypes lists the accepted text and binary formats.
var allowedUploadTypes = map[string]struct{}{
	"text/plain":        {},
	"text/markdown":     {},
	"text/x-markdown":   {},
	"text/csv":          {},
	documentparser.PDF:  {},
	documentparser.DOCX: {},
	documentparser.XLSX: {},
}

const (
	chunkSizeRunes    = 800
	chunkOverlapRunes = 100
)

// UploadDocumentInput starts a document upload session.
type UploadDocumentInput struct {
	KnowledgeBaseID uint64
	Title           string
	Visibility      string
	Classification  string
	EffectiveFrom   string
	EffectiveTo     string
	MimeType        string
	ByteSize        int64
	SourceURI       string
}

// UploadSession is the upload handshake response.
type UploadSession struct {
	DocumentID      string            `json:"documentId"`
	FileObjectID    string            `json:"fileObjectId"`
	UploadURL       string            `json:"uploadUrl"`
	ExpiresAt       time.Time         `json:"expiresAt"`
	RequiredHeaders map[string]string `json:"requiredHeaders"`
	MaxBytes        int64             `json:"maxBytes"`
}

// uploadSignature produces the upload token for one file object.
func (s *Service) uploadSignature(fileObjectID uint64, expiresAt time.Time) string {
	payload := fmt.Sprintf("%d:%d", fileObjectID, expiresAt.Unix())
	return hex.EncodeToString(s.cipher.LookupHash("upload", payload))
}

func (s *Service) uploadToken(fileObjectID uint64, expiresAt time.Time) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", fileObjectID, expiresAt.Unix())))
	return payload + "." + s.uploadSignature(fileObjectID, expiresAt)
}

// verifyUploadToken checks the token and returns its expiry.
func (s *Service) verifyUploadToken(fileObjectID uint64, token string) (time.Time, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return time.Time{}, apperr.PermissionDenied.WithDetail("上传令牌无效。")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return time.Time{}, apperr.PermissionDenied.WithDetail("上传令牌无效。")
	}
	fields := strings.Split(string(decoded), ":")
	if len(fields) != 2 {
		return time.Time{}, apperr.PermissionDenied.WithDetail("上传令牌无效。")
	}
	if fields[0] != strconv.FormatUint(fileObjectID, 10) {
		return time.Time{}, apperr.PermissionDenied.WithDetail("上传令牌与文件不匹配。")
	}
	unix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return time.Time{}, apperr.PermissionDenied.WithDetail("上传令牌无效。")
	}
	expiresAt := time.Unix(unix, 0).UTC()
	if !s.now().UTC().Before(expiresAt) {
		return time.Time{}, apperr.New(410, "UPLOAD_SESSION_EXPIRED", "Upload session expired", "上传会话已过期，请重新发起上传。")
	}
	expected := s.uploadSignature(fileObjectID, expiresAt)
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return time.Time{}, apperr.PermissionDenied.WithDetail("上传令牌无效。")
	}
	return expiresAt, nil
}

// UploadDocument creates the document draft and the upload session.
func (s *Service) UploadDocument(ctx context.Context, input UploadDocumentInput) (UploadSession, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return UploadSession{}, err
	}
	base, err := s.store.BaseByID(ctx, actor.TenantID, input.KnowledgeBaseID)
	if err != nil {
		return UploadSession{}, apperr.From(err)
	}
	if base.Status != "active" {
		return UploadSession{}, apperr.InvalidState.WithDetail("知识库已停用。")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || len([]rune(title)) > 255 {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "title", Code: "INVALID_TITLE", Message: "文档标题不能为空且不超过 255 个字符。"})
	}
	mime := strings.ToLower(strings.TrimSpace(input.MimeType))
	if _, ok := allowedUploadTypes[mime]; !ok {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "mimeType", Code: "UNSUPPORTED_MIME", Message: "仅支持 PDF、DOCX、XLSX、TXT、Markdown 和 CSV。"})
	}
	if input.ByteSize <= 0 || input.ByteSize > s.maxUploadBytes {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "byteSize", Code: "INVALID_SIZE", Message: fmt.Sprintf("文件大小必须为正数且不超过 %d 字节。", s.maxUploadBytes)})
	}
	visibility := strings.TrimSpace(input.Visibility)
	if visibility == "" {
		visibility = base.DefaultVisibility
	}
	if visibility != VisibilityTenant && visibility != VisibilityRestricted {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "visibility", Code: "INVALID_VISIBILITY", Message: "可见范围仅支持 tenant 或 restricted。"})
	}
	classification := strings.TrimSpace(input.Classification)
	if classification == "" {
		classification = "internal"
	}
	effectiveFrom, err := optionalDate(input.EffectiveFrom)
	if err != nil {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "effectiveFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	effectiveTo, err := optionalDate(input.EffectiveTo)
	if err != nil {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "effectiveTo", Code: "INVALID_DATE", Message: "失效日期格式应为 YYYY-MM-DD。"})
	}
	if effectiveFrom != nil && effectiveTo != nil && !effectiveTo.After(*effectiveFrom) {
		return UploadSession{}, apperr.Validation(apperr.FieldError{Field: "effectiveTo", Code: "INVALID_PERIOD", Message: "失效日期必须晚于生效日期。"})
	}

	fileID, err := s.store.NewID()
	if err != nil {
		return UploadSession{}, apperr.Internal
	}
	documentID, err := s.store.NewID()
	if err != nil {
		return UploadSession{}, apperr.Internal
	}
	expiresAt := s.now().UTC().Add(s.uploadTTL)
	objectKey := fmt.Sprintf("tenants/%d/documents/%s", actor.TenantID, strconv.FormatUint(documentID, 36))
	placeholderHash := make([]byte, 32)
	memberID := actor.MembershipID
	var encryptedName []byte
	if name, cipherErr := s.cipher.EncryptString(title); cipherErr == nil {
		encryptedName = name
	} else {
		return UploadSession{}, apperr.Internal
	}
	var sourceURI []byte
	if uri := strings.TrimSpace(input.SourceURI); uri != "" {
		encrypted, cipherErr := s.cipher.EncryptString(uri)
		if cipherErr != nil {
			return UploadSession{}, apperr.Internal
		}
		sourceURI = encrypted
	}
	fileObject := FileObject{
		TenantID:               actor.TenantID,
		ID:                     fileID,
		StorageProvider:        "fs",
		ObjectKey:              objectKey,
		OriginalNameCiphertext: encryptedName,
		MimeType:               mime,
		ByteSize:               input.ByteSize,
		ContentSHA256:          placeholderHash,
		Classification:         classification,
		CreatedByMembershipID:  &memberID,
	}
	document := Document{
		TenantID:              actor.TenantID,
		ID:                    documentID,
		KnowledgeBaseID:       base.ID,
		FileObjectID:          fileID,
		DocumentTitle:         title,
		VersionNo:             1,
		Visibility:            visibility,
		Classification:        classification,
		SourceURICiphertext:   sourceURI,
		ContentSHA256:         placeholderHash,
		ProcessingStatus:      DocumentDraft,
		EffectiveFrom:         effectiveFrom,
		EffectiveTo:           effectiveTo,
		ACLVersion:            1,
		CreatedByMembershipID: actor.MembershipID,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateFileObject(tx, fileObject); createErr != nil {
			return createErr
		}
		if createErr := s.store.CreateDocument(tx, document); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "knowledge.document.upload", "knowledge_document", documentID)
	})
	if err != nil {
		return UploadSession{}, apperr.From(err)
	}
	return UploadSession{
		DocumentID:   ids.Encode(ids.Document, documentID),
		FileObjectID: ids.Encode(ids.FileObject, fileID),
		UploadURL:    fmt.Sprintf("/v1/tenants/%s/files/%s/content", ids.Encode(ids.Tenant, actor.TenantID), ids.Encode(ids.FileObject, fileID)),
		ExpiresAt:    expiresAt,
		RequiredHeaders: map[string]string{
			"Content-Type":   mime,
			"X-Upload-Token": s.uploadToken(fileID, expiresAt),
		},
		MaxBytes: s.maxUploadBytes,
	}, nil
}

// StoreUploadedContent verifies the upload token and stores the raw content.
func (s *Service) StoreUploadedContent(ctx context.Context, fileObjectID uint64, token string, content []byte) error {
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	if _, err := s.verifyUploadToken(fileObjectID, token); err != nil {
		return err
	}
	if len(content) == 0 {
		return apperr.Validation(apperr.FieldError{Field: "content", Code: "EMPTY", Message: "上传内容不能为空。"})
	}
	if int64(len(content)) > s.maxUploadBytes {
		return apperr.Validation(apperr.FieldError{Field: "content", Code: "TOO_LARGE", Message: "上传内容超过大小限制。"})
	}
	fileObject, err := s.store.FileObjectByID(ctx, actor.TenantID, fileObjectID)
	if err != nil {
		return apperr.From(err)
	}
	if fileObject.ContentSHA256 != nil && !isZeroHash(fileObject.ContentSHA256) {
		// Already uploaded; a repeat upload with different content is rejected.
		if !bytesEqual(fileObject.ContentSHA256, sumSHA256(content)) {
			return apperr.InvalidState.WithDetail("该上传会话已完成，不能覆盖内容。")
		}
		return nil
	}
	digest := sumSHA256(content)
	if err := s.blob.Put(ctx, fileObject.ObjectKey, content); err != nil {
		s.log.Error("could not store the uploaded document", "error", err.Error())
		return apperr.DependencyUnavailable
	}
	if updateErr := s.store.UpdateFileObject(nil, actor.TenantID, fileObjectID, map[string]any{
		"byte_size":      int64(len(content)),
		"content_sha256": digest,
	}); updateErr != nil {
		return apperr.From(updateErr)
	}
	return nil
}

// FinalizeDocumentInput is the finalize payload.
type FinalizeDocumentInput struct {
	ContentSHA256 string
	MimeType      string
	ByteSize      int64
}

// DocumentView is the API projection of a document.
type DocumentView struct {
	DocumentID       string    `json:"documentId"`
	KnowledgeBaseID  string    `json:"knowledgeBaseId"`
	Title            string    `json:"title"`
	VersionNo        uint32    `json:"versionNo"`
	Visibility       string    `json:"visibility"`
	Classification   string    `json:"classification"`
	ProcessingStatus string    `json:"processingStatus"`
	ContentSHA256    string    `json:"contentSha256"`
	EffectiveFrom    *string   `json:"effectiveFrom,omitempty"`
	EffectiveTo      *string   `json:"effectiveTo,omitempty"`
	ACLVersion       uint64    `json:"aclVersion"`
	ACL              []ACLView `json:"acl"`
	AllowedActions   []string  `json:"allowedActions"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// ACLView is one document grant.
type ACLView struct {
	PrincipalType string `json:"principalType"`
	PrincipalID   string `json:"principalId"`
	Permission    string `json:"permission"`
}

func documentView(record Document, grants []DocumentACL) DocumentView {
	view := DocumentView{
		DocumentID:       ids.Encode(ids.Document, record.ID),
		KnowledgeBaseID:  ids.Encode(ids.KnowledgeBase, record.KnowledgeBaseID),
		Title:            record.DocumentTitle,
		VersionNo:        record.VersionNo,
		Visibility:       record.Visibility,
		Classification:   record.Classification,
		ProcessingStatus: record.ProcessingStatus,
		ContentSHA256:    hex.EncodeToString(record.ContentSHA256),
		ACLVersion:       record.ACLVersion,
		ACL:              []ACLView{},
		AllowedActions:   []string{},
		CreatedAt:        record.CreatedAt,
		UpdatedAt:        record.UpdatedAt,
	}
	switch record.ProcessingStatus {
	case DocumentDraft:
		view.AllowedActions = append(view.AllowedActions, "finalize", "replace-acl")
	case DocumentIndexed:
		view.AllowedActions = append(view.AllowedActions, "replace-acl")
	case DocumentFailed:
		view.AllowedActions = append(view.AllowedActions, "retry")
	}
	if record.EffectiveFrom != nil {
		formatted := record.EffectiveFrom.Format("2006-01-02")
		view.EffectiveFrom = &formatted
	}
	if record.EffectiveTo != nil {
		formatted := record.EffectiveTo.Format("2006-01-02")
		view.EffectiveTo = &formatted
	}
	for _, grant := range grants {
		view.ACL = append(view.ACL, ACLView{
			PrincipalType: grant.PrincipalType,
			PrincipalID:   encodePrincipal(grant.PrincipalType, grant.PrincipalID),
			Permission:    grant.PermissionCode,
		})
	}
	return view
}

// FinalizeDocument validates and parses the object before publishing its index.
func (s *Service) FinalizeDocument(ctx context.Context, documentID uint64, input FinalizeDocumentInput) (DocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DocumentView{}, err
	}
	document, err := s.store.DocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	if document.ProcessingStatus == DocumentIndexed {
		grants, aclErr := s.store.ACL(ctx, actor.TenantID, documentID)
		if aclErr != nil {
			return DocumentView{}, apperr.From(aclErr)
		}
		return documentView(document, grants), nil
	}
	if document.ArchivedAt != nil || (document.ProcessingStatus != DocumentDraft && document.ProcessingStatus != DocumentQueued) {
		return DocumentView{}, apperr.InvalidState.WithDetail("当前文档状态不允许定稿。")
	}
	fileObject, err := s.store.FileObjectByID(ctx, actor.TenantID, document.FileObjectID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	providedHash := strings.ToLower(strings.TrimSpace(input.ContentSHA256))
	if providedHash == "" {
		return DocumentView{}, apperr.Validation(apperr.FieldError{Field: "contentSha256", Code: "REQUIRED", Message: "必须提交内容哈希。"})
	}
	actualHash := hex.EncodeToString(fileObject.ContentSHA256)
	if isZeroHash(fileObject.ContentSHA256) {
		return DocumentView{}, apperr.InvalidState.WithDetail("文件内容尚未上传，请先完成上传。")
	}
	if providedHash != actualHash {
		return DocumentView{}, apperr.New(409, "CONTENT_HASH_MISMATCH", "Content hash mismatch", "提交的内容哈希与已上传文件不一致。")
	}
	if strings.TrimSpace(input.MimeType) != "" && !strings.EqualFold(strings.TrimSpace(input.MimeType), fileObject.MimeType) {
		return DocumentView{}, apperr.New(409, "MIME_TYPE_MISMATCH", "MIME type mismatch", "提交的 MIME 类型与上传会话不一致。")
	}
	if input.ByteSize > 0 && input.ByteSize != fileObject.ByteSize {
		return DocumentView{}, apperr.New(409, "BYTE_SIZE_MISMATCH", "Byte size mismatch", "提交的文件大小与已上传文件不一致。")
	}
	content, err := s.blob.Get(ctx, fileObject.ObjectKey)
	if err != nil {
		return DocumentView{}, apperr.DependencyUnavailable.WithDetail("暂时无法读取已上传文件。")
	}
	if int64(len(content)) != fileObject.ByteSize || !bytesEqual(sumSHA256(content), fileObject.ContentSHA256) {
		return DocumentView{}, apperr.New(409, "CONTENT_HASH_MISMATCH", "Content hash mismatch", "已保存的文件与上传摘要不一致。")
	}
	chunks, err := s.parseChunks(ctx, fileObject.MimeType, content)
	if err != nil {
		if isBinaryDocument(fileObject.MimeType) && ctx.Err() == nil {
			// A failed parse must never overwrite a concurrent successful finalize.
			if markErr := s.store.DB().WithContext(ctx).Model(&Document{}).
				Where("tenant_id = ? AND id = ? AND archived_at IS NULL AND processing_status IN ?", actor.TenantID, documentID, []string{DocumentDraft, DocumentQueued}).
				Update("processing_status", DocumentFailed).Error; markErr != nil {
				return DocumentView{}, apperr.From(markErr)
			}
		}
		return DocumentView{}, err
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, readErr := s.store.DocumentByIDTx(tx.Clauses(clause.Locking{Strength: "UPDATE"}), actor.TenantID, documentID)
		if readErr != nil {
			return readErr
		}
		if current.ArchivedAt != nil {
			return apperr.NotFound
		}
		if current.ProcessingStatus == DocumentIndexed {
			return nil
		}
		if current.ProcessingStatus != DocumentDraft && current.ProcessingStatus != DocumentQueued {
			return apperr.InvalidState
		}
		if deleteErr := s.store.DeleteChunks(tx, actor.TenantID, documentID); deleteErr != nil {
			return deleteErr
		}
		rows := make([]Chunk, 0, len(chunks))
		vectorStoreCode := "mysql"
		if s.vectors != nil {
			vectorStoreCode = "qdrant"
		}
		for index, chunk := range chunks {
			chunkID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			sealed, cipherErr := s.cipher.EncryptString(chunk.Text)
			if cipherErr != nil {
				return cipherErr
			}
			offsetStart := uint32(chunk.Start)
			offsetEnd := uint32(chunk.End)
			rows = append(rows, Chunk{
				TenantID:            actor.TenantID,
				ID:                  chunkID,
				DocumentID:          documentID,
				ChunkIndex:          uint32(index),
				ChunkTextCiphertext: sealed,
				SourcePage:          chunk.Page,
				SourceOffsetStart:   &offsetStart,
				SourceOffsetEnd:     &offsetEnd,
				VectorStoreCode:     vectorStoreCode,
				VectorRef:           fmt.Sprintf("doc:%d:chunk:%d", documentID, index),
				EmbeddingModelCode:  embeddingModelCodeOf(s.embedding),
				MetadataJSON:        vectorMetadata(s.embedding, ctx, chunk.Text),
				Status:              "active",
			})
		}
		if createErr := s.store.CreateChunks(tx, rows); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateDocument(tx, actor.TenantID, documentID, map[string]any{
			"processing_status": DocumentIndexed,
			"content_sha256":    fileObject.ContentSHA256,
		}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.emitDocumentEvent(ctx, tx, document, EventDocumentIndexed, map[string]any{
			"documentId":       ids.Encode(ids.Document, documentID),
			"knowledgeBaseId":  ids.Encode(ids.KnowledgeBase, document.KnowledgeBaseID),
			"documentVersion":  document.VersionNo,
			"processingStatus": DocumentIndexed,
			"chunkCount":       len(rows),
		}); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "knowledge.document.finalize", "knowledge_document", documentID)
	})
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	updated, err := s.store.DocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	grants, err := s.store.ACL(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	return documentView(updated, grants), nil
}

// GetDocument returns one document with its grants.
func (s *Service) GetDocument(ctx context.Context, documentID uint64) (DocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DocumentView{}, err
	}
	document, err := s.store.DocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	grants, err := s.store.ACL(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	return documentView(document, grants), nil
}

// ListDocuments returns the documents of the tenant.
func (s *Service) ListDocuments(ctx context.Context, baseIDs []uint64, status string, limit int) ([]DocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Documents(ctx, actor.TenantID, baseIDs, status, limit)
	if err != nil {
		return nil, apperr.From(err)
	}
	documentIDs := make([]uint64, 0, len(records))
	for _, record := range records {
		documentIDs = append(documentIDs, record.ID)
	}
	grants, err := s.store.ACLForDocuments(ctx, actor.TenantID, documentIDs)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]DocumentView, 0, len(records))
	for _, record := range records {
		result = append(result, documentView(record, grants[record.ID]))
	}
	return result, nil
}

// ACLGrantInput is one principal grant in an ACL replacement.
type ACLGrantInput struct {
	PrincipalType string
	PrincipalID   uint64
}

// ReplaceACL replaces the document ACL and emits the access revocation event.
func (s *Service) ReplaceACL(ctx context.Context, documentID uint64, grants []ACLGrantInput) (DocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DocumentView{}, err
	}
	document, err := s.store.DocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	if document.ArchivedAt != nil {
		return DocumentView{}, apperr.InvalidState.WithDetail("已归档文档不能修改授权。")
	}
	seen := map[string]struct{}{}
	rows := make([]DocumentACL, 0, len(grants))
	for _, grant := range grants {
		principalType := strings.TrimSpace(grant.PrincipalType)
		switch principalType {
		case PrincipalMembership:
			if ok, checkErr := s.identity.MembershipExists(ctx, actor.TenantID, grant.PrincipalID); checkErr != nil || !ok {
				return DocumentView{}, apperr.Validation(apperr.FieldError{Field: "acl", Code: "UNKNOWN_PRINCIPAL", Message: "授权主体不存在于当前企业。"})
			}
		case PrincipalRole:
			if ok, checkErr := s.identity.RoleExists(ctx, actor.TenantID, grant.PrincipalID); checkErr != nil || !ok {
				return DocumentView{}, apperr.Validation(apperr.FieldError{Field: "acl", Code: "UNKNOWN_PRINCIPAL", Message: "授权角色不存在于当前企业。"})
			}
		case PrincipalDepartment:
			if s.org == nil {
				return DocumentView{}, apperr.DependencyUnavailable
			}
			if ok, checkErr := s.org.DepartmentExists(ctx, actor.TenantID, grant.PrincipalID); checkErr != nil || !ok {
				return DocumentView{}, apperr.Validation(apperr.FieldError{Field: "acl", Code: "UNKNOWN_PRINCIPAL", Message: "授权部门不存在于当前企业。"})
			}
		default:
			return DocumentView{}, apperr.Validation(apperr.FieldError{Field: "acl", Code: "INVALID_PRINCIPAL_TYPE", Message: "授权主体类型仅支持 membership、role 或 department。"})
		}
		key := principalType + ":" + strconv.FormatUint(grant.PrincipalID, 10)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		rowID, idErr := s.store.NewID()
		if idErr != nil {
			return DocumentView{}, apperr.Internal
		}
		rows = append(rows, DocumentACL{
			TenantID:       actor.TenantID,
			ID:             rowID,
			DocumentID:     documentID,
			PrincipalType:  principalType,
			PrincipalID:    grant.PrincipalID,
			PermissionCode: PermissionRead,
		})
	}
	newVersion := document.ACLVersion + 1
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if replaceErr := s.store.ReplaceACL(tx, actor.TenantID, documentID, rows); replaceErr != nil {
			return replaceErr
		}
		if updateErr := s.store.UpdateDocument(tx, actor.TenantID, documentID, map[string]any{
			"acl_version": newVersion,
		}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.emitDocumentEvent(ctx, tx, document, EventAccessRevoked, map[string]any{
			"documentId":        ids.Encode(ids.Document, documentID),
			"documentVersion":   document.VersionNo,
			"permissionVersion": newVersion,
		}); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "knowledge.document.acl.replace", "knowledge_document", documentID)
	})
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	updated, err := s.store.DocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	return documentView(updated, rows), nil
}

func (s *Service) emitDocumentEvent(ctx context.Context, tx *gorm.DB, document Document, eventType string, payload map[string]any) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
		AggregateType:    "knowledge_document",
		AggregateID:      document.ID,
		AggregateVersion: uint64(document.VersionNo),
		Type:             eventType,
		Data:             payload,
	})
	return err
}

// ---------------------------------------------------------------- helpers

type textChunk struct {
	Text  string
	Start int
	End   int
	Page  *uint16
}

// splitChunks splits text into overlapping rune windows.
func splitChunks(text string) []textChunk {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	byteOffsets := make([]int, len(runes)+1)
	position := 0
	for index, r := range runes {
		byteOffsets[index] = position
		position += utf8.RuneLen(r)
	}
	byteOffsets[len(runes)] = position
	chunks := make([]textChunk, 0, (len(runes)/chunkSizeRunes)+1)
	for start := 0; start < len(runes); start += chunkSizeRunes - chunkOverlapRunes {
		end := start + chunkSizeRunes
		if end > len(runes) {
			end = len(runes)
		}
		segment := strings.TrimSpace(string(runes[start:end]))
		if segment != "" {
			chunks = append(chunks, textChunk{Text: segment, Start: byteOffsets[start], End: byteOffsets[end]})
		}
		if end == len(runes) {
			break
		}
	}
	return chunks
}

func sumSHA256(content []byte) []byte {
	digest := sha256.Sum256(content)
	return digest[:]
}

func isZeroHash(hash []byte) bool {
	for _, value := range hash {
		if value != 0 {
			return false
		}
	}
	return true
}

func bytesEqual(left, right []byte) bool {
	return hmac.Equal(left, right)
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

func encodePrincipal(principalType string, principalID uint64) string {
	switch principalType {
	case PrincipalMembership:
		return ids.Encode(ids.Membership, principalID)
	case PrincipalRole:
		return ids.Encode(ids.Role, principalID)
	case PrincipalDepartment:
		return ids.Encode(ids.Department, principalID)
	default:
		return strconv.FormatUint(principalID, 36)
	}
}

// vectorMetadata stores the chunk embedding alongside the chunk so retrieval does
// not recompute it. The vector is a plain float list inside metadata_json.
func vectorMetadata(provider embedding.Provider, ctx context.Context, text string) types.JSON {
	if provider == nil {
		return nil
	}
	vector, err := provider.Embed(ctx, text)
	if err != nil || len(vector) == 0 {
		return nil
	}
	encoded, err := json.Marshal(map[string]any{"vector": vector, "model": provider.ModelCode()})
	if err != nil {
		return nil
	}
	return types.JSON(encoded)
}

func embeddingModelCodeOf(provider embedding.Provider) string {
	if provider == nil {
		return "pending"
	}
	return provider.ModelCode()
}

// SyncDocumentVectors mirrors one document's chunk vectors into the external
// index. It is idempotent: points are keyed by chunk identifier, so retries
// overwrite instead of duplicating.
func (s *Service) SyncDocumentVectors(ctx context.Context, tenantID, documentID uint64) error {
	if s.vectors == nil {
		return nil
	}
	document, err := s.store.DocumentByID(ctx, tenantID, documentID)
	if err != nil {
		return apperr.From(err)
	}
	if document.ArchivedAt != nil || document.ProcessingStatus != DocumentIndexed {
		return nil
	}
	chunks, err := s.store.ChunksByDocument(ctx, tenantID, documentID)
	if err != nil {
		return apperr.From(err)
	}
	points := make([]vectorstore.Point, 0, len(chunks))
	for _, chunk := range chunks {
		vector := storedVector(chunk.MetadataJSON)
		if len(vector) == 0 {
			continue
		}
		points = append(points, vectorstore.Point{
			ID:     strconv.FormatUint(chunk.ID, 10),
			Vector: vector,
			Payload: map[string]any{
				"tenantId":        tenantID,
				"documentVersion": documentVersionKey(document),
				"embeddingModel":  chunk.EmbeddingModelCode,
			},
		})
	}
	for start := 0; start < len(points); start += 128 {
		if err := s.vectors.Upsert(ctx, s.vectorCollection, points[start:min(start+128, len(points))]); err != nil {
			return apperr.DependencyUnavailable.WithDetail("暂时无法同步向量索引。")
		}
	}
	return nil
}

// VectorIndexEnabled reports whether an external vector index is configured.
func (s *Service) VectorIndexEnabled() bool { return s.vectors != nil }

// ReconcileVectors re-syncs finalized documents into the external index. It runs
// from a background ticker and is safe to repeat: points are keyed by chunk id.
func (s *Service) ReconcileVectors(ctx context.Context, limit int) (int, error) {
	if s.vectors == nil {
		return 0, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	documents, err := s.store.finalizedDocuments(ctx, s.reconcileAfter, limit)
	if err != nil {
		return 0, apperr.From(err)
	}
	if len(documents) == 0 && s.reconcileAfter != (documentCursor{}) {
		s.reconcileAfter = documentCursor{}
		documents, err = s.store.finalizedDocuments(ctx, s.reconcileAfter, limit)
		if err != nil {
			return 0, apperr.From(err)
		}
	}
	synced := 0
	for _, document := range documents {
		if err := ctx.Err(); err != nil {
			return synced, err
		}
		s.reconcileAfter = documentCursor{tenantID: document.TenantID, documentID: document.ID}
		if syncErr := s.SyncDocumentVectors(ctx, document.TenantID, document.ID); syncErr != nil {
			s.log.Warn("could not reconcile document vectors", "documentId", document.ID, "error", syncErr.Error())
			continue
		}
		synced++
	}
	if len(documents) < limit {
		s.reconcileAfter = documentCursor{}
	}
	return synced, nil
}

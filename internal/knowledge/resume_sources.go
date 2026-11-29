package knowledge

import (
	"context"
	"errors"
	"fmt"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/documentparser"
	"gorm.io/gorm"
)

// ResumeSourceLimit is shared by the attachment handler and the stored reader.
// Keep it within the isolated parser's input limit.
const ResumeSourceLimit = 10 << 20

func resumeSourceKey(tenantID, candidateID, fileID uint64) string {
	return fmt.Sprintf("tenant/%d/private-resumes/%d/%d", tenantID, candidateID, fileID)
}

// StorePrivateResumeSource stores one immutable encrypted recruitment upload.
// The caller writes its own attachment in the same SQL transaction. No
// knowledge document, ACL, index, or upload token is created.
func (s *Service) StorePrivateResumeSource(ctx context.Context, candidateID uint64, mime string, data []byte, link func(*gorm.DB, uint64) error) error {
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	if candidateID == 0 || link == nil {
		return apperr.Internal
	}
	if len(data) == 0 || len(data) > ResumeSourceLimit || int64(len(data)) > s.maxUploadBytes {
		return apperr.Validation(apperr.FieldError{Field: "content", Code: "INVALID_SIZE", Message: "简历为空或超过文件大小限制。"})
	}
	switch mime {
	case documentparser.PDF, documentparser.DOCX, "text/plain":
	default:
		return apperr.New(415, "UNSUPPORTED_RESUME_TYPE", "Unsupported resume type", "简历仅支持 PDF、DOCX 和 TXT。")
	}
	id, err := s.store.NewID()
	if err != nil {
		return apperr.Internal
	}
	sealed, err := s.cipher.Encrypt(data)
	if err != nil {
		return apperr.Internal
	}
	key := resumeSourceKey(actor.TenantID, candidateID, id)
	if err := s.blob.Put(ctx, key, sealed); err != nil {
		return apperr.DependencyUnavailable.WithDetail("暂时无法保存简历原件。")
	}
	version := "1"
	file := FileObject{
		TenantID: actor.TenantID, ID: id, StorageProvider: "private-resume", ObjectKey: key,
		MimeType: mime, ByteSize: int64(len(data)), ContentSHA256: sumSHA256(data),
		Classification: "sensitive", EncryptionKeyVersion: &version, CreatedByMembershipID: &actor.MembershipID,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.store.CreateFileObject(tx, file); err != nil {
			return err
		}
		return link(tx, id)
	})
	if err != nil {
		// A failed commit may have succeeded on the database. Verify that the
		// metadata is absent before deleting the only copy of the source.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if _, readErr := s.store.FileObjectByID(cleanupCtx, actor.TenantID, id); errors.Is(readErr, apperr.NotFound) {
			_ = s.blob.Delete(cleanupCtx, key)
		}
		return apperr.From(err)
	}
	return nil
}

// ReadPrivateResumeSource rechecks the exact tenant and candidate in the
// immutable key. Recruitment must first authorize access to its attachment.
func (s *Service) ReadPrivateResumeSource(ctx context.Context, candidateID, fileID uint64) (string, []byte, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return "", nil, err
	}
	file, err := s.store.FileObjectByID(ctx, actor.TenantID, fileID)
	if err != nil {
		return "", nil, apperr.From(err)
	}
	if file.StorageProvider != "private-resume" || file.ObjectKey != resumeSourceKey(actor.TenantID, candidateID, fileID) || file.EncryptionKeyVersion == nil {
		return "", nil, apperr.NotFound
	}
	if file.ByteSize <= 0 || file.ByteSize > ResumeSourceLimit {
		return "", nil, apperr.InvalidState
	}
	sealed, err := s.blob.Get(ctx, file.ObjectKey)
	if err != nil {
		return "", nil, apperr.DependencyUnavailable.WithDetail("暂时无法读取简历原件。")
	}
	data, err := s.cipher.Decrypt(sealed)
	if err != nil || int64(len(data)) != file.ByteSize || !bytesEqual(sumSHA256(data), file.ContentSHA256) {
		return "", nil, apperr.Internal.WithDetail("简历原件完整性校验失败。")
	}
	return file.MimeType, data, nil
}

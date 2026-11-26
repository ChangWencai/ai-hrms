package knowledge

import (
	"context"
	"encoding/hex"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
)

// RetryDocumentIndexing re-runs indexing for a document whose previous attempt
// failed or is stuck in the queued state. The stored object hash is used so the
// full finalize path (validation, chunking, events) is reused.
func (s *Service) RetryDocumentIndexing(ctx context.Context, documentID uint64) (DocumentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DocumentView{}, err
	}
	document, err := s.store.DocumentByID(ctx, actor.TenantID, documentID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	if document.ProcessingStatus != DocumentFailed && document.ProcessingStatus != DocumentQueued {
		return DocumentView{}, apperr.InvalidState.WithDetail("仅失败或排队中的文档可以重试索引。")
	}
	fileObject, err := s.store.FileObjectByID(ctx, actor.TenantID, document.FileObjectID)
	if err != nil {
		return DocumentView{}, apperr.From(err)
	}
	if isZeroHash(fileObject.ContentSHA256) {
		return DocumentView{}, apperr.InvalidState.WithDetail("文件内容尚未上传，无法重试索引。")
	}
	// FinalizeDocument only accepts draft/queued, so a failed document is moved
	// back to queued first; the indexing itself stays in one implementation.
	if document.ProcessingStatus == DocumentFailed {
		if updateErr := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return s.store.UpdateDocument(tx, actor.TenantID, documentID, map[string]any{"processing_status": DocumentQueued})
		}); updateErr != nil {
			return DocumentView{}, apperr.From(updateErr)
		}
	}
	return s.FinalizeDocument(ctx, documentID, FinalizeDocumentInput{
		ContentSHA256: hex.EncodeToString(fileObject.ContentSHA256),
		MimeType:      fileObject.MimeType,
		ByteSize:      fileObject.ByteSize,
	})
}

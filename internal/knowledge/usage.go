package knowledge

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// CountSuccessfulDocumentParses counts document versions indexed in [from, to).
// The first chunk is created in the successful finalize transaction. Its timestamp
// is independent of upload time and later document or ACL edits. A version counts
// once regardless of its number of chunks or whether it is later archived.
func (s *Service) CountSuccessfulDocumentParses(ctx context.Context, tenantID uint64, from, to time.Time) (int64, error) {
	if tenantID == 0 || from.IsZero() || !from.Before(to) {
		return 0, apperr.BadRequest
	}
	var count int64
	err := s.store.db.WithContext(ctx).Model(&Chunk{}).
		Joins("JOIN knowledge_documents ON knowledge_documents.tenant_id = knowledge_chunks.tenant_id AND knowledge_documents.id = knowledge_chunks.document_id").
		Where("knowledge_chunks.tenant_id = ? AND knowledge_chunks.chunk_index = 0", tenantID).
		Where("knowledge_documents.processing_status = ?", DocumentIndexed).
		Where("knowledge_chunks.created_at >= ? AND knowledge_chunks.created_at < ?", from.UTC(), to.UTC()).
		Count(&count).Error
	if err != nil {
		return 0, apperr.Internal.WithDetail("could not count successful document parses")
	}
	return count, nil
}

// SumStoredFileBytes returns the bytes of uploaded objects currently recorded for
// the tenant. It includes objects from previous months and counts each file once,
// regardless of how many documents reference it. A reserved upload has a zero
// hash, and its declared size is not usage until its actual content is stored.
func (s *Service) SumStoredFileBytes(ctx context.Context, tenantID uint64) (int64, error) {
	if tenantID == 0 {
		return 0, apperr.BadRequest
	}
	var size int64
	err := s.store.db.WithContext(ctx).Model(&FileObject{}).
		Select("COALESCE(SUM(byte_size), 0)").
		Where("tenant_id = ? AND byte_size > 0 AND content_sha256 <> ?", tenantID, make([]byte, 32)).
		Scan(&size).Error
	if err != nil {
		return 0, apperr.Internal.WithDetail("could not sum stored file bytes")
	}
	return size, nil
}

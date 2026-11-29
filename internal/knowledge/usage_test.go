package knowledge

import (
	"crypto/sha256"
	"testing"
	"time"
)

func TestUsageCountsIndexedVersionsAndOnlyUploadedBytes(t *testing.T) {
	s, _, ctx, db := newTestService(t)
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	older := from.Add(-time.Hour)
	digest := sha256.Sum256([]byte("uploaded"))
	for _, file := range []FileObject{
		{TenantID: 1, ID: 1, ObjectKey: "old", ByteSize: 4321, ContentSHA256: digest[:], CreatedAt: older},
		{TenantID: 1, ID: 2, ObjectKey: "begun", ByteSize: 7777, ContentSHA256: make([]byte, 32), CreatedAt: from},
		{TenantID: 1, ID: 3, ObjectKey: "unparsed", ByteSize: 123, ContentSHA256: digest[:], CreatedAt: from},
		{TenantID: 2, ID: 1, ObjectKey: "other", ByteSize: 987, ContentSHA256: digest[:], CreatedAt: from},
	} {
		if err := db.Create(&file).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, doc := range []Document{
		{TenantID: 1, ID: 1, VersionNo: 1, FileObjectID: 1, ProcessingStatus: DocumentIndexed, ArchivedAt: &to},
		{TenantID: 1, ID: 2, VersionNo: 2, FileObjectID: 1, ProcessingStatus: DocumentIndexed},
		{TenantID: 1, ID: 3, VersionNo: 3, FileObjectID: 1, ProcessingStatus: DocumentFailed},
		{TenantID: 1, ID: 4, VersionNo: 4, FileObjectID: 1, ProcessingStatus: DocumentIndexed},
		{TenantID: 1, ID: 5, VersionNo: 5, FileObjectID: 2, ProcessingStatus: DocumentDraft},
		{TenantID: 2, ID: 1, VersionNo: 1, FileObjectID: 1, ProcessingStatus: DocumentIndexed},
	} {
		doc.ContentSHA256, doc.CreatedAt, doc.UpdatedAt = digest[:], older, to
		if err := db.Create(&doc).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, chunk := range []Chunk{
		{TenantID: 1, ID: 1, DocumentID: 1, CreatedAt: from},
		{TenantID: 1, ID: 2, DocumentID: 1, ChunkIndex: 1, CreatedAt: from},
		{TenantID: 1, ID: 3, DocumentID: 2, CreatedAt: to},
		{TenantID: 1, ID: 4, DocumentID: 3, CreatedAt: from},
		{TenantID: 1, ID: 5, DocumentID: 4, CreatedAt: older},
		{TenantID: 2, ID: 1, DocumentID: 1, CreatedAt: from},
	} {
		chunk.ChunkTextCiphertext = []byte{1}
		if err := db.Create(&chunk).Error; err != nil {
			t.Fatal(err)
		}
	}
	if count, err := s.CountSuccessfulDocumentParses(ctx, 1, from, to); err != nil || count != 1 {
		t.Fatalf("this month's parsed documents = %d, %v; want 1", count, err)
	}
	if count, err := s.CountSuccessfulDocumentParses(ctx, 1, to, to.AddDate(0, 1, 0)); err != nil || count != 1 {
		t.Fatalf("next month's parsed documents = %d, %v; want 1", count, err)
	}
	for id, want := range map[uint64]int64{1: 4444, 2: 987, 3: 0} {
		if got, err := s.SumStoredFileBytes(ctx, id); err != nil || got != want {
			t.Errorf("tenant %d: stored bytes = %d, %v; want %d", id, got, err, want)
		}
	}
}

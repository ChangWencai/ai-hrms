package knowledge

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/documentparser"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
)

func TestBinaryParseFailureDoesNotPublishAndCanRetry(t *testing.T) {
	svc, store, ctx, db := newTestService(t)
	base, err := svc.CreateBase(ctx, CreateBaseInput{Code: "binary", Name: "Binary"})
	if err != nil {
		t.Fatal(err)
	}
	baseID := mustDecode(t, ids.KnowledgeBase, base.KnowledgeBaseID)
	raw := []byte("%PDF-1.7\nfixture")
	receipt, err := svc.UploadDocument(ctx, UploadDocumentInput{KnowledgeBaseID: baseID, Title: "Policy", MimeType: documentparser.PDF, ByteSize: int64(len(raw))})
	if err != nil {
		t.Fatal(err)
	}
	fileID := mustDecode(t, ids.FileObject, receipt.FileObjectID)
	docID := mustDecode(t, ids.Document, receipt.DocumentID)
	if err := svc.StoreUploadedContent(ctx, fileID, receipt.RequiredHeaders["X-Upload-Token"], raw); err != nil {
		t.Fatal(err)
	}
	svc.parseBinary = func(context.Context, string, []byte) ([]documentparser.Section, error) {
		return []documentparser.Section{{Text: "partial annual leave"}}, documentparser.ErrLimit
	}
	if _, err = svc.FinalizeDocument(ctx, docID, FinalizeDocumentInput{ContentSHA256: sha256Hex(raw)}); !apperr.Is(err, "DOCUMENT_PARSE_LIMIT") {
		t.Fatalf("finalize error = %v", err)
	}
	document, err := svc.GetDocument(ctx, docID)
	if err != nil || document.ProcessingStatus != DocumentFailed {
		t.Fatalf("document = %+v, %v", document, err)
	}
	chunks, err := store.ChunksByDocument(ctx, testTenantID, docID)
	if err != nil || len(chunks) != 0 {
		t.Fatalf("chunks = %v, %v", chunks, err)
	}
	var events int64
	if err := db.Model(outbox.Models()[0]).Where("event_type = ?", EventDocumentIndexed).Count(&events).Error; err != nil || events != 0 {
		t.Fatalf("indexed events = %d, %v", events, err)
	}
	response, err := svc.Search(ctx, SearchInput{Query: "annual leave"})
	if err != nil || len(response.Results) != 0 {
		t.Fatalf("search = %+v, %v", response, err)
	}
	svc.parseBinary = func(_ context.Context, mime string, content []byte) ([]documentparser.Section, error) {
		if mime != documentparser.PDF || string(content) != string(raw) {
			t.Fatalf("parser got %q %q", mime, content)
		}
		return []documentparser.Section{{Text: "Annual leave policy", Page: 2}}, nil
	}
	document, err = svc.RetryDocumentIndexing(ctx, docID)
	if err != nil || document.ProcessingStatus != DocumentIndexed {
		t.Fatalf("retried document = %+v, %v", document, err)
	}
	response, err = svc.Search(ctx, SearchInput{Query: "annual leave"})
	if err != nil || len(response.Results) != 1 || response.Results[0].Page == nil || *response.Results[0].Page != 2 {
		t.Fatalf("search after retry = %+v, %v", response, err)
	}
}

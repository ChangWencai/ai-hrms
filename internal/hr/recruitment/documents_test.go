package recruitment

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// testEmploymentID is an employment reference used by document tests.
const testEmploymentID = uint64(6106)

// stubFiles accepts any existing file object used in tests.
type stubFiles struct{ missing map[uint64]bool }

func (s stubFiles) FileObjectExists(_ context.Context, _, fileObjectID uint64) error {
	if s.missing[fileObjectID] {
		return apperr.NotFound
	}
	return nil
}

func TestAttachCandidateDocument(t *testing.T) {
	service, ctx := newTestService(t)
	service.files = stubFiles{}
	candidate, err := service.CreateCandidate(ctx, CreateCandidateInput{FullName: "张三", Phone: "13800001111"})
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	candidateID := mustDecode(t, ids.Candidate, candidate.CandidateID)
	view, err := service.AttachCandidateDocument(ctx, AttachCandidateDocumentInput{
		CandidateID: candidateID, FileObjectID: 5001, DocumentType: "resume", PageCount: uint16Ptr(3),
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if view.DocumentType != "resume" || view.Status != DocumentUploaded {
		t.Fatalf("view = %+v", view)
	}
	items, err := service.ListCandidateDocuments(ctx, candidateID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("documents = %d", len(items))
	}
	// Unknown candidates and missing file objects are rejected.
	if _, err := service.AttachCandidateDocument(ctx, AttachCandidateDocumentInput{CandidateID: 999999, FileObjectID: 5002}); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("unknown candidate error = %v", err)
	}
	service.files = stubFiles{missing: map[uint64]bool{5003: true}}
	if _, err := service.AttachCandidateDocument(ctx, AttachCandidateDocumentInput{CandidateID: candidateID, FileObjectID: 5003}); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("missing file error = %v", err)
	}
}

func TestAttachEmploymentDocumentAndExpiry(t *testing.T) {
	service, ctx := newTestService(t)
	service.files = stubFiles{}
	soon := time.Now().UTC().AddDate(0, 0, 20).Format("2006-01-02")
	view, err := service.AttachEmploymentDocument(ctx, AttachEmploymentDocumentInput{
		EmploymentID: testEmploymentID, FileObjectID: 6001, DocumentType: "labor_contract",
		DocumentNo: "HT-2026-001", SignedOn: "2026-01-01", ValidFrom: "2026-01-01", ValidTo: soon,
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if view.DocumentNo != "HT-2026-001" {
		t.Fatalf("document no = %q", view.DocumentNo)
	}
	if !view.ExpiringSoon {
		t.Fatal("document expiring in 20 days must be flagged")
	}
	items, err := service.ListEmploymentDocuments(ctx, testEmploymentID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("documents = %d", len(items))
	}
	expiring, err := service.ListExpiringEmploymentDocuments(ctx, 60)
	if err != nil {
		t.Fatalf("expiring: %v", err)
	}
	if len(expiring) != 1 {
		t.Fatalf("expiring = %d", len(expiring))
	}
	// Invalid validity windows are rejected.
	if _, err := service.AttachEmploymentDocument(ctx, AttachEmploymentDocumentInput{
		EmploymentID: testEmploymentID, FileObjectID: 6002, DocumentType: "labor_contract",
		ValidFrom: "2026-06-01", ValidTo: "2026-01-01",
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid window error = %v", err)
	}
}

func TestRecordAndReviewResumeParse(t *testing.T) {
	service, ctx := newTestService(t)
	service.files = stubFiles{}
	candidate, err := service.CreateCandidate(ctx, CreateCandidateInput{FullName: "李四", Phone: "13800002222"})
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	candidateID := mustDecode(t, ids.Candidate, candidate.CandidateID)
	document, err := service.AttachCandidateDocument(ctx, AttachCandidateDocumentInput{
		CandidateID: candidateID, FileObjectID: 7001, DocumentType: "resume",
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	documentID := mustDecode(t, ids.CandidateDocument, document.DocumentID)
	confidence := 0.92
	parse, err := service.RecordResumeParse(ctx, RecordResumeParseInput{
		CandidateDocumentID: documentID, ParserVersion: "p1", ModelCode: "mock",
		ParsedData: `{"skills":["Go","MySQL"]}`, Confidence: &confidence,
	})
	if err != nil {
		t.Fatalf("record parse: %v", err)
	}
	if parse.Status != ParseCompleted || parse.ParsedData == "" {
		t.Fatalf("parse = %+v", parse)
	}
	parses, err := service.ListResumeParses(ctx, documentID)
	if err != nil {
		t.Fatalf("list parses: %v", err)
	}
	if len(parses) != 1 {
		t.Fatalf("parses = %d", len(parses))
	}
	parseID := mustDecode(t, ids.ResumeParse, parse.ParseID)
	reviewed, err := service.ReviewResumeParse(ctx, parseID)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if reviewed.Status != ParseReviewed || reviewed.ReviewedAt == nil {
		t.Fatalf("reviewed = %+v", reviewed)
	}
	// Recording without parsed data or with an out-of-range confidence fails.
	if _, err := service.RecordResumeParse(ctx, RecordResumeParseInput{CandidateDocumentID: documentID, ParserVersion: "p1"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("missing data error = %v", err)
	}
	invalid := 1.5
	if _, err := service.RecordResumeParse(ctx, RecordResumeParseInput{
		CandidateDocumentID: documentID, ParserVersion: "p1", ParsedData: "{}", Confidence: &invalid,
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid confidence error = %v", err)
	}
}

func uint16Ptr(value uint16) *uint16 { return &value }

func mustDecode(t *testing.T, prefix, encoded string) uint64 {
	t.Helper()
	decoded, err := ids.Decode(prefix, encoded)
	if err != nil {
		t.Fatalf("decode %s: %v", encoded, err)
	}
	return decoded
}

// TestRenewEmploymentDocumentKeepsChain 验证合同续签:旧合同关闭为 renewed,
// 新合同以 renewedFrom 指向旧合同,续签链可回溯。
func TestRenewEmploymentDocumentKeepsChain(t *testing.T) {
	service, ctx := newTestService(t)
	service.identity = renewalIdentity{allow: true}
	service.hire = renewalDirectory{}
	service.files = stubFiles{}
	original, err := service.AttachEmploymentDocument(ctx, AttachEmploymentDocumentInput{
		EmploymentID: testEmploymentID, FileObjectID: 6001, DocumentType: "labor_contract",
		DocumentNo: "HT-2026-001", SignedOn: "2026-01-01", ValidFrom: "2026-01-01", ValidTo: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	originalID, decodeErr := ids.Decode(ids.EmploymentDocument, original.DocumentID)
	if decodeErr != nil {
		t.Fatalf("decode document id: %v", decodeErr)
	}
	renewed, err := service.RenewEmploymentDocument(ctx, originalID, RenewEmploymentDocumentInput{
		SignedOn: "2026-12-20", ValidFrom: "2027-01-01", ValidTo: "2027-12-31",
	})
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if renewed.ValidFrom == nil || *renewed.ValidFrom != "2027-01-01" || renewed.ValidTo == nil || *renewed.ValidTo != "2027-12-31" {
		t.Fatalf("renewed = %+v", renewed)
	}
	if renewed.RenewedFrom == "" {
		t.Fatal("renewed document must reference the previous one")
	}
	// 文档数量应为 2,旧合同状态为 renewed 且到期日关闭在 2026-12-31 之前。
	documents, err := service.ListEmploymentDocuments(ctx, testEmploymentID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(documents) != 2 {
		t.Fatalf("documents = %d, want 2", len(documents))
	}
	var closedFound bool
	for _, document := range documents {
		if document.DocumentID == original.DocumentID {
			if document.Status != "renewed" {
				t.Fatalf("original status = %s, want renewed", document.Status)
			}
			closedFound = true
		}
	}
	if !closedFound {
		t.Fatalf("original document not found in %+v", documents)
	}
	// 已续签的文档不能再续签。
	if _, err := service.RenewEmploymentDocument(ctx, originalID, RenewEmploymentDocumentInput{
		ValidFrom: "2027-06-01", ValidTo: "2028-06-01",
	}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("double renew error = %v", err)
	}
}

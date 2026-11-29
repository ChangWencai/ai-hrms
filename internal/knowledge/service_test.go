package knowledge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/blob"
	"example.com/aihr/hrms/internal/platform/embedding"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/platform/vectorstore"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(2001)
	testUserID       = uint64(3001)
	testMembershipID = uint64(4001)
	testOtherMember  = uint64(4002)
	testRoleID       = uint64(5001)
	testDepartmentID = uint64(6001)
)

type stubIdentity struct {
	roles       []uint64
	memberships map[uint64]struct{}
	roleSet     map[uint64]struct{}
}

func (s stubIdentity) AccessPrinciples(context.Context) (uint64, []uint64, error) {
	return testMembershipID, s.roles, nil
}

func (s stubIdentity) MembershipExists(_ context.Context, _ uint64, membershipID uint64) (bool, error) {
	_, ok := s.memberships[membershipID]
	return ok, nil
}

func (s stubIdentity) RoleExists(_ context.Context, _ uint64, roleID uint64) (bool, error) {
	_, ok := s.roleSet[roleID]
	return ok, nil
}

type stubEmployment struct{ departmentID uint64 }

func (s stubEmployment) SelfDepartmentID(context.Context) (uint64, bool) {
	return s.departmentID, s.departmentID != 0
}

type stubOrg struct{}

func (stubOrg) DepartmentExists(_ context.Context, _ uint64, departmentID uint64) (bool, error) {
	return departmentID == testDepartmentID, nil
}

func newTestService(t *testing.T) (*Service, *Store, context.Context, *gorm.DB) {
	t.Helper()
	dsn := "file:knowledge_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), outbox.Models()...)
	models = append(models, audit.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) {
		next++
		return 700000 + next, nil
	}
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	blobStore, err := blob.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatalf("blob: %v", err)
	}
	outboxWriter, err := outbox.NewWriter(nextID)
	if err != nil {
		t.Fatalf("outbox: %v", err)
	}
	identity := stubIdentity{
		roles:       []uint64{testRoleID},
		memberships: map[uint64]struct{}{testMembershipID: {}, testOtherMember: {}},
		roleSet:     map[uint64]struct{}{testRoleID: {}},
	}
	vectorIndex := vectorstore.NewMemory()
	embeddingProvider, err := embedding.NewHashProvider(64, "local-hash")
	if err != nil {
		t.Fatalf("embedding: %v", err)
	}
	service, err := NewService(Options{
		Store:            store,
		Cipher:           cipher,
		Blob:             blobStore,
		Outbox:           outboxWriter,
		Identity:         identity,
		Embedding:        embeddingProvider,
		Vectors:          vectorIndex,
		VectorCollection: "kb_chunks",
		Employment:       stubEmployment{departmentID: testDepartmentID},
		Org:              stubOrg{},
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID:     testTenantID,
		UserID:       testUserID,
		MembershipID: testMembershipID,
	})
	return service, store, ctx, db
}

func uploadAndIndex(t *testing.T, service *Service, ctx context.Context, baseID uint64, title, content string) string {
	t.Helper()
	session, err := service.UploadDocument(ctx, UploadDocumentInput{
		KnowledgeBaseID: baseID,
		Title:           title,
		MimeType:        "text/plain",
		ByteSize:        int64(len(content)),
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	fileID, err := ids.Decode(ids.FileObject, session.FileObjectID)
	if err != nil {
		t.Fatalf("decode file: %v", err)
	}
	token := session.RequiredHeaders["X-Upload-Token"]
	if err := service.StoreUploadedContent(ctx, fileID, token, []byte(content)); err != nil {
		t.Fatalf("store content: %v", err)
	}
	documentID, err := ids.Decode(ids.Document, session.DocumentID)
	if err != nil {
		t.Fatalf("decode document: %v", err)
	}
	digest := sha256Hex([]byte(content))
	if _, err := service.FinalizeDocument(ctx, documentID, FinalizeDocumentInput{
		ContentSHA256: digest,
		MimeType:      "text/plain",
		ByteSize:      int64(len(content)),
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	return session.DocumentID
}

func sha256Hex(content []byte) string {
	digest := sumSHA256(content)
	return hexEncode(digest)
}

func hexEncode(value []byte) string {
	const digits = "0123456789abcdef"
	builder := strings.Builder{}
	for _, b := range value {
		builder.WriteByte(digits[b>>4])
		builder.WriteByte(digits[b&0x0f])
	}
	return builder.String()
}

func TestKnowledgeUploadFinalizeAndSearch(t *testing.T) {
	service, _, ctx, _ := newTestService(t)
	base, err := service.CreateBase(ctx, CreateBaseInput{Code: "policies", Name: "公司制度"})
	if err != nil {
		t.Fatalf("create base: %v", err)
	}
	baseID, _ := ids.Decode(ids.KnowledgeBase, base.KnowledgeBaseID)
	documentID := uploadAndIndex(t, service, ctx, baseID, "年假制度", "员工每年享有带薪年假。年假申请需要直属上级审批。")

	document, err := service.GetDocument(ctx, mustDecode(t, ids.Document, documentID))
	if err != nil {
		t.Fatalf("get document: %v", err)
	}
	if document.ProcessingStatus != DocumentIndexed || document.ContentSHA256 != sha256Hex([]byte("员工每年享有带薪年假。年假申请需要直属上级审批。")) {
		t.Fatalf("indexed document = %+v", document)
	}

	results, err := service.Search(ctx, SearchInput{Query: "年假", TopK: 5})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results.Results) != 1 {
		t.Fatalf("search results = %+v", results)
	}
	if results.Results[0].DocumentID != documentID {
		t.Fatalf("result document = %s, want %s", results.Results[0].DocumentID, documentID)
	}
	citationID, err := ids.Decode(ids.Citation, results.Results[0].CitationID)
	if err != nil {
		t.Fatalf("decode citation: %v", err)
	}
	citation, err := service.GetCitation(ctx, citationID)
	if err != nil {
		t.Fatalf("get citation: %v", err)
	}
	if !strings.Contains(citation.Content, "年假") {
		t.Fatalf("citation content = %q", citation.Content)
	}
	// A query with no matching term returns nothing instead of guessing.
	empty, err := service.Search(ctx, SearchInput{Query: "报销流程"})
	if err != nil {
		t.Fatalf("empty search: %v", err)
	}
	if len(empty.Results) != 0 {
		t.Fatalf("unrelated search returned %+v", empty.Results)
	}
}

func mustDecode(t *testing.T, prefix, value string) uint64 {
	t.Helper()
	decoded, err := ids.Decode(prefix, value)
	if err != nil {
		t.Fatalf("decode %s: %v", value, err)
	}
	return decoded
}

func TestKnowledgeACLControlsSearchAndCitations(t *testing.T) {
	service, _, ctx, _ := newTestService(t)
	base, err := service.CreateBase(ctx, CreateBaseInput{Code: "hr", Name: "人事制度", DefaultVisibility: VisibilityRestricted})
	if err != nil {
		t.Fatalf("create base: %v", err)
	}
	baseID, _ := ids.Decode(ids.KnowledgeBase, base.KnowledgeBaseID)
	documentID := uploadAndIndex(t, service, ctx, baseID, "薪酬制度", "薪酬按月发放，绩效奖金按季度发放。")

	// No grant yet: the restricted document is invisible to its own uploader.
	results, err := service.Search(ctx, SearchInput{Query: "薪酬"})
	if err != nil {
		t.Fatalf("search before ACL: %v", err)
	}
	if len(results.Results) != 0 {
		t.Fatalf("restricted document leaked before ACL: %+v", results.Results)
	}

	view, err := service.ReplaceACL(ctx, mustDecode(t, ids.Document, documentID), []ACLGrantInput{
		{PrincipalType: PrincipalMembership, PrincipalID: testOtherMember},
	})
	if err != nil {
		t.Fatalf("replace acl: %v", err)
	}
	if view.ACLVersion != 2 || len(view.ACL) != 1 {
		t.Fatalf("acl view = %+v", view)
	}
	// Still no access: the grant targets another membership.
	if results, err = service.Search(ctx, SearchInput{Query: "薪酬"}); err != nil || len(results.Results) != 0 {
		t.Fatalf("search with foreign grant = %+v, %v", results, err)
	}
	// Granting the caller's role opens access.
	if _, err := service.ReplaceACL(ctx, mustDecode(t, ids.Document, documentID), []ACLGrantInput{
		{PrincipalType: PrincipalRole, PrincipalID: testRoleID},
	}); err != nil {
		t.Fatalf("replace acl by role: %v", err)
	}
	results, err = service.Search(ctx, SearchInput{Query: "薪酬"})
	if err != nil {
		t.Fatalf("search with role grant: %v", err)
	}
	if len(results.Results) != 1 {
		t.Fatalf("role grant results = %+v", results)
	}
	// Revoking the role makes the old citation unusable.
	if _, err := service.ReplaceACL(ctx, mustDecode(t, ids.Document, documentID), nil); err != nil {
		t.Fatalf("revoke acl: %v", err)
	}
	citationID := mustDecode(t, ids.Citation, results.Results[0].CitationID)
	if _, err := service.GetCitation(ctx, citationID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("citation after revoke error = %v", err)
	}
	// Invalid principals are rejected.
	if _, err := service.ReplaceACL(ctx, mustDecode(t, ids.Document, documentID), []ACLGrantInput{
		{PrincipalType: PrincipalMembership, PrincipalID: 999999},
	}); err == nil {
		t.Fatal("unknown membership principal should be rejected")
	}
}

func TestKnowledgeFinalizeValidatesContent(t *testing.T) {
	service, _, ctx, _ := newTestService(t)
	base, _ := service.CreateBase(ctx, CreateBaseInput{Code: "misc", Name: "其他"})
	baseID, _ := ids.Decode(ids.KnowledgeBase, base.KnowledgeBaseID)
	content := "制度正文"
	session, err := service.UploadDocument(ctx, UploadDocumentInput{
		KnowledgeBaseID: baseID, Title: "制度", MimeType: "text/plain", ByteSize: int64(len(content)),
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	documentID, _ := ids.Decode(ids.Document, session.DocumentID)
	fileID, _ := ids.Decode(ids.FileObject, session.FileObjectID)
	// Finalize before upload fails with a clear state error.
	if _, err := service.FinalizeDocument(ctx, documentID, FinalizeDocumentInput{ContentSHA256: sha256Hex([]byte(content))}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("finalize before upload error = %v", err)
	}
	// A wrong upload token is rejected.
	if err := service.StoreUploadedContent(ctx, fileID, "bad.token", []byte(content)); err == nil {
		t.Fatal("invalid upload token should be rejected")
	}
	// A wrong content hash is rejected after a valid upload.
	token := session.RequiredHeaders["X-Upload-Token"]
	if err := service.StoreUploadedContent(ctx, fileID, token, []byte(content)); err != nil {
		t.Fatalf("store content: %v", err)
	}
	if _, err := service.FinalizeDocument(ctx, documentID, FinalizeDocumentInput{ContentSHA256: sha256Hex([]byte("其他内容"))}); !apperr.Is(err, "CONTENT_HASH_MISMATCH") {
		t.Fatalf("hash mismatch error = %v", err)
	}
	// Unsupported MIME types are rejected at upload time.
	if _, err := service.UploadDocument(ctx, UploadDocumentInput{
		KnowledgeBaseID: baseID, Title: "图片", MimeType: "image/png", ByteSize: 10,
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("unsupported mime error = %v", err)
	}
}

var (
	_ = errors.New
	_ = time.Now
	_ = types.JSON{}
)

func TestSyncDocumentVectorsFeedsExternalIndex(t *testing.T) {
	service, _, ctx, _ := newTestService(t)
	vectorIndex := service.vectors
	base, err := service.CreateBase(ctx, CreateBaseInput{Code: "policies", Name: "公司制度"})
	if err != nil {
		t.Fatalf("create base: %v", err)
	}
	baseID, decodeErr := ids.Decode(ids.KnowledgeBase, base.KnowledgeBaseID)
	if decodeErr != nil {
		t.Fatalf("decode base: %v", decodeErr)
	}
	documentEncoded := uploadAndIndex(t, service, ctx, baseID, "年假制度", "员工每年享有带薪年假。年假申请需要直属上级审批。")
	documentID, err := ids.Decode(ids.Document, documentEncoded)
	if err != nil {
		t.Fatalf("decode document: %v", err)
	}
	if err := service.SyncDocumentVectors(ctx, testTenantID, documentID); err != nil {
		t.Fatalf("sync: %v", err)
	}
	scope := vectorstore.SearchScope{TenantID: testTenantID, DocumentVersions: []string{documentVersionKey(Document{ID: documentID, VersionNo: 1})}, EmbeddingModel: service.embedding.ModelCode()}
	hits, err := vectorIndex.Search(ctx, "kb_chunks", make([]float32, 64), 5, scope)
	if err != nil || len(hits) == 0 {
		t.Fatalf("external index = %+v, %v", hits, err)
	}
	if err := service.SyncDocumentVectors(ctx, testTenantID, documentID); err != nil {
		t.Fatalf("re-sync: %v", err)
	}
	again, _ := vectorIndex.Search(ctx, "kb_chunks", make([]float32, 64), 100, scope)
	if len(again) != len(hits) {
		t.Fatalf("idempotency broken: %d vs %d", len(again), len(hits))
	}
}
func TestReconcileVectorsSyncsFinalizedDocuments(t *testing.T) {
	service, _, ctx, _ := newTestService(t)
	vectorIndex := service.vectors
	base, err := service.CreateBase(ctx, CreateBaseInput{Code: "policies", Name: "公司制度"})
	if err != nil {
		t.Fatalf("create base: %v", err)
	}
	baseID, _ := ids.Decode(ids.KnowledgeBase, base.KnowledgeBaseID)
	documentID := mustDecode(t, ids.Document, uploadAndIndex(t, service, ctx, baseID, "年假制度", "员工每年享有带薪年假。"))
	scope := vectorstore.SearchScope{TenantID: testTenantID, DocumentVersions: []string{documentVersionKey(Document{ID: documentID, VersionNo: 1})}, EmbeddingModel: service.embedding.ModelCode()}
	synced, err := service.ReconcileVectors(ctx, 10)
	if err != nil || synced != 1 {
		t.Fatalf("reconcile = %d, %v", synced, err)
	}
	hits, _ := vectorIndex.Search(ctx, "kb_chunks", make([]float32, 64), 5, scope)
	if len(hits) == 0 {
		t.Fatal("reconcile did not populate the external index")
	}
	if _, err := service.ReconcileVectors(ctx, 10); err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	again, _ := vectorIndex.Search(ctx, "kb_chunks", make([]float32, 64), 100, scope)
	if len(again) != len(hits) {
		t.Fatalf("idempotency broken: %d vs %d", len(again), len(hits))
	}
	if !service.VectorIndexEnabled() {
		t.Fatal("vector index should be enabled in tests")
	}
}

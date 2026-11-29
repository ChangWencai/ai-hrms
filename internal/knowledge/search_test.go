package knowledge

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/vectorstore"
)

type searchIndex struct {
	vectorstore.Index
	search func(vectorstore.SearchScope) ([]vectorstore.Hit, error)
}

func (f searchIndex) Search(_ context.Context, _ string, _ []float32, _ int, scope vectorstore.SearchScope) ([]vectorstore.Hit, error) {
	return f.search(scope)
}

func TestSearchVectorScopeAndRehydration(t *testing.T) {
	svc, store, ctx, _ := newTestService(t)
	base := func(ctx context.Context, code, visibility string) uint64 {
		t.Helper()
		b, err := svc.CreateBase(ctx, CreateBaseInput{Code: code, Name: code, DefaultVisibility: visibility})
		if err != nil {
			t.Fatal(err)
		}
		return mustDecode(t, ids.KnowledgeBase, b.KnowledgeBaseID)
	}
	add := func(ctx context.Context, tenantID, baseID uint64, title, content string) (uint64, vectorstore.Hit) {
		t.Helper()
		doc := mustDecode(t, ids.Document, uploadAndIndex(t, svc, ctx, baseID, title, content))
		chunks, err := store.ChunksByDocument(ctx, tenantID, doc)
		if err != nil || len(chunks) != 1 {
			t.Fatalf("chunks = %v, %v", chunks, err)
		}
		return doc, vectorstore.Hit{ID: strconv.FormatUint(chunks[0].ID, 10), Score: .9}
	}
	update := func(id uint64, fields map[string]any) {
		t.Helper()
		if err := store.UpdateDocument(nil, testTenantID, id, fields); err != nil {
			t.Fatal(err)
		}
	}
	policies := base(ctx, "policies", VisibilityRestricted)
	otherBase := base(ctx, "other-base", VisibilityTenant)
	otherTenant := tenant.WithContext(ctx, tenant.Context{TenantID: testTenantID + 1, UserID: testUserID, MembershipID: testMembershipID})
	foreignBase := base(otherTenant, "policies", VisibilityTenant)
	semantic, semanticHit := add(ctx, testTenantID, policies, "Time off", "Paid vacation entitlement")
	lexical, _ := add(ctx, testTenantID, policies, "Leave", "Employee leave")
	revoked, revokedHit := add(ctx, testTenantID, policies, "Revoked", "Leave revoked")
	changed, changedHit := add(ctx, testTenantID, policies, "Changed version", "Leave changed")
	denied, deniedHit := add(ctx, testTenantID, policies, "Denied", "Leave denied")
	future, futureHit := add(ctx, testTenantID, policies, "Future", "Leave future")
	archived, archivedHit := add(ctx, testTenantID, policies, "Archived", "Leave archived")
	_, otherBaseHit := add(ctx, testTenantID, otherBase, "Other base", "Leave elsewhere")
	_, foreignHit := add(otherTenant, testTenantID+1, foreignBase, "Other tenant", "Leave foreign")
	for i, doc := range []uint64{semantic, lexical, revoked, changed, future, archived, denied} {
		grants := []ACLGrantInput{{PrincipalType: PrincipalMembership, PrincipalID: testMembershipID}}
		switch i {
		case 0:
			grants[0] = ACLGrantInput{PrincipalType: PrincipalRole, PrincipalID: testRoleID}
		case 1:
			grants[0] = ACLGrantInput{PrincipalType: PrincipalDepartment, PrincipalID: testDepartmentID}
		case 6:
			grants[0].PrincipalID = testOtherMember
		}
		if _, err := svc.ReplaceACL(ctx, doc, grants); err != nil {
			t.Fatal(err)
		}
	}
	update(future, map[string]any{"effective_from": time.Now().UTC().AddDate(0, 1, 0)})
	update(archived, map[string]any{"archived_at": time.Now().UTC()})
	calls := 0
	svc.vectors = searchIndex{search: func(scope vectorstore.SearchScope) ([]vectorstore.Hit, error) {
		calls++
		want := map[string]bool{}
		for _, id := range []uint64{semantic, lexical, revoked, changed} {
			want[strconv.FormatUint(id, 10)+":1"] = true
		}
		got := map[string]bool{}
		for _, key := range scope.DocumentVersions {
			got[key] = true
		}
		if scope.TenantID != testTenantID || scope.EmbeddingModel != svc.embedding.ModelCode() || !reflect.DeepEqual(got, want) {
			t.Fatalf("scope = %+v, want only the four initially accessible document versions %v", scope, want)
		}
		if _, err := svc.ReplaceACL(ctx, revoked, nil); err != nil {
			t.Fatal(err)
		}
		update(changed, map[string]any{"version_no": 2})
		return []vectorstore.Hit{deniedHit, futureHit, archivedHit, otherBaseHit, foreignHit, revokedHit, changedHit,
			{ID: "99999", Score: 1}, semanticHit, semanticHit}, nil
	}}
	results, err := svc.Search(ctx, SearchInput{Query: "leave", KnowledgeBaseIDs: []uint64{policies}, TopK: 3})
	if err != nil || calls != 1 || len(results.Results) != 2 || results.HasMore {
		t.Fatalf("search = %+v, err=%v, vector calls=%d", results, err, calls)
	}
	got := map[string]string{}
	for _, result := range results.Results {
		got[result.DocumentID] = result.Snippet
	}
	want := map[string]string{ids.Encode(ids.Document, semantic): "Paid vacation entitlement", ids.Encode(ids.Document, lexical): "Employee leave"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

func TestSearchVectorFailureFallsBackToAuthorizedLexical(t *testing.T) {
	svc, _, ctx, _ := newTestService(t)
	b, err := svc.CreateBase(ctx, CreateBaseInput{Code: "policies", Name: "Policies"})
	if err != nil {
		t.Fatal(err)
	}
	baseID := mustDecode(t, ids.KnowledgeBase, b.KnowledgeBaseID)
	doc := uploadAndIndex(t, svc, ctx, baseID, "Leave", "Employee leave policy")
	calls := 0
	svc.vectors = searchIndex{search: func(vectorstore.SearchScope) ([]vectorstore.Hit, error) {
		calls++
		return nil, errors.New("vector unavailable")
	}}
	res, err := svc.Search(ctx, SearchInput{Query: "leave"})
	if err != nil || calls != 1 || len(res.Results) != 1 || res.Results[0].DocumentID != doc {
		t.Fatalf("fallback = %+v, err=%v, vector calls=%d", res, err, calls)
	}
	res, err = svc.Search(ctx, SearchInput{Query: "leave", KnowledgeBaseIDs: []uint64{42}})
	if err != nil || calls != 1 || len(res.Results) != 0 {
		t.Fatalf("empty scope search = %+v, err=%v, vector calls=%d", res, err, calls)
	}
}

func TestReconcileVectorsWalksBeyondFirstBatch(t *testing.T) {
	svc, _, ctx, _ := newTestService(t)
	base, err := svc.CreateBase(ctx, CreateBaseInput{Code: "policies", Name: "Policies"})
	if err != nil {
		t.Fatal(err)
	}
	baseID := mustDecode(t, ids.KnowledgeBase, base.KnowledgeBaseID)
	first := mustDecode(t, ids.Document, uploadAndIndex(t, svc, ctx, baseID, "First", "Annual policy"))
	second := mustDecode(t, ids.Document, uploadAndIndex(t, svc, ctx, baseID, "Second", "Vacation policy"))
	for range 2 {
		if count, err := svc.ReconcileVectors(ctx, 1); err != nil || count != 1 {
			t.Fatalf("reconcile = %d, %v", count, err)
		}
	}
	scope := vectorstore.SearchScope{TenantID: testTenantID, EmbeddingModel: svc.embedding.ModelCode(), DocumentVersions: []string{
		strconv.FormatUint(first, 10) + ":1", strconv.FormatUint(second, 10) + ":1",
	}}
	v, err := svc.embedding.Embed(ctx, "policy")
	if err != nil {
		t.Fatal(err)
	}
	hits, err := svc.vectors.Search(ctx, svc.vectorCollection, v, 5, scope)
	if err != nil || len(hits) != 2 {
		t.Fatalf("reconciliation never reached the second document: %v, %v", hits, err)
	}
}

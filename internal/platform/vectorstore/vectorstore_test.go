package vectorstore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQdrantSendsExpectedRequests(t *testing.T) {
	var upserted struct {
		Points []struct{ ID json.RawMessage }
	}
	var searchBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/collections/kb_chunks/points":
			if r.URL.Query().Get("wait") != "true" {
				t.Errorf("upsert must wait: %s", r.URL.RawQuery)
			}
			_ = json.NewDecoder(r.Body).Decode(&upserted)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/collections/kb_chunks/points/query":
			_ = json.NewDecoder(r.Body).Decode(&searchBody)
			_, _ = w.Write([]byte(`{"result":{"points":[{"id":18446744073709551615,"score":0.93},{"id":2,"score":0.71}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/collections/kb_chunks/points/delete":
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	index, err := NewQdrant(QdrantConfig{BaseURL: server.Listener.Addr().String(), APIKey: "secret"})
	if err != nil {
		t.Fatalf("new qdrant: %v", err)
	}
	ctx := context.Background()
	if err := index.Upsert(ctx, "kb_chunks", []Point{{ID: "18446744073709551615", Vector: []float32{0.1, 0.2}, Payload: map[string]any{"documentId": "doc_1"}}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if len(upserted.Points) != 1 || string(upserted.Points[0].ID) != "18446744073709551615" {
		t.Fatalf("upsert body = %v", upserted)
	}
	scope := SearchScope{TenantID: 7, DocumentVersions: []string{"100:2"}, EmbeddingModel: "test-model"}
	hits, err := index.Search(ctx, "kb_chunks", []float32{0.1, 0.2}, 2, scope)
	if err != nil || len(hits) != 2 || hits[0].ID != "18446744073709551615" || hits[0].Score == 0 {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	if searchBody["limit"].(float64) != 2 {
		t.Fatalf("search limit = %v", searchBody["limit"])
	}
	filter, _ := json.Marshal(searchBody["filter"])
	if string(filter) != `{"must":[{"key":"tenantId","match":{"value":7}},{"key":"documentVersion","match":{"any":["100:2"]}},{"key":"embeddingModel","match":{"value":"test-model"}}]}` || searchBody["with_payload"] != false || searchBody["with_vector"] != false {
		t.Fatalf("search must be scoped and return IDs only: %v", searchBody)
	}
	if err := index.Delete(ctx, "kb_chunks", []string{"2"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestQdrantReportsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	index, _ := NewQdrant(QdrantConfig{BaseURL: server.URL})
	if err := index.Upsert(context.Background(), "kb", []Point{{ID: "a"}}); err == nil {
		t.Fatal("5xx must surface an error")
	}
	if _, err := NewQdrant(QdrantConfig{}); err == nil {
		t.Fatal("empty base URL must be rejected")
	}
}

func TestMemoryIndexRanking(t *testing.T) {
	index := NewMemory()
	ctx := context.Background()
	_ = index.Upsert(ctx, "kb", []Point{
		{ID: "close", Vector: []float32{1, 0}, Payload: scopedPayload(7, "100:2")},
		{ID: "far", Vector: []float32{0, 1}, Payload: scopedPayload(7, "100:2")},
		{ID: "wrong-version", Vector: []float32{1, 0}, Payload: scopedPayload(7, "100:1")},
		{ID: "wrong-tenant", Vector: []float32{1, 0}, Payload: scopedPayload(8, "100:2")},
	})
	scope := SearchScope{TenantID: 7, DocumentVersions: []string{"100:2"}, EmbeddingModel: "test-model"}
	hits, err := index.Search(ctx, "kb", []float32{1, 0}, 1, scope)
	if err != nil || len(hits) != 1 || hits[0].ID != "close" {
		t.Fatalf("memory search = %+v, %v", hits, err)
	}
	_ = index.Delete(ctx, "kb", []string{"close"})
	hits, _ = index.Search(ctx, "kb", []float32{1, 0}, 5, scope)
	if len(hits) != 1 || hits[0].ID != "far" {
		t.Fatalf("after delete = %+v", hits)
	}
}

func scopedPayload(tenant uint64, document string) map[string]any {
	return map[string]any{"tenantId": tenant, "documentVersion": document, "embeddingModel": "test-model"}
}

func TestQdrantCreatesMissingCollectionAndSkipsEmptyScope(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch len(calls) {
		case 1:
			w.WriteHeader(http.StatusNotFound)
		case 2:
			var config map[string]map[string]any
			if err := json.NewDecoder(r.Body).Decode(&config); err != nil || config["vectors"]["size"] != float64(2) || config["vectors"]["distance"] != "Cosine" {
				t.Errorf("collection config = %v, %v", config, err)
			}
		}
	}))
	defer server.Close()
	index, err := NewQdrant(QdrantConfig{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if hits, err := index.Search(ctx, "kb", []float32{1, 0}, 1, SearchScope{TenantID: 1, EmbeddingModel: "test-model"}); err != nil || len(hits) != 0 {
		t.Fatalf("empty scope = %v, %v", hits, err)
	}
	if err := index.Upsert(ctx, "kb", []Point{{ID: "1", Vector: []float32{1, 0}}}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[0] != "/collections/kb/points" || calls[1] != "/collections/kb" || calls[2] != calls[0] {
		t.Fatalf("requests = %v", calls)
	}
}

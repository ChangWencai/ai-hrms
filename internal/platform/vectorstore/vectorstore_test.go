package vectorstore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQdrantSendsExpectedRequests(t *testing.T) {
	var upserted map[string]any
	var searchBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/collections/kb_chunks/points":
			if r.URL.Query().Get("wait") != "true" {
				t.Errorf("upsert must wait: %s", r.URL.RawQuery)
			}
			_ = json.NewDecoder(r.Body).Decode(&upserted)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/collections/kb_chunks/points/search":
			_ = json.NewDecoder(r.Body).Decode(&searchBody)
			_, _ = w.Write([]byte(`{"result":[{"id":"chunk_1","score":0.93},{"id":"chunk_2","score":0.71}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/collections/kb_chunks/points/delete":
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	index, err := NewQdrant(QdrantConfig{BaseURL: server.URL, APIKey: "secret"})
	if err != nil {
		t.Fatalf("new qdrant: %v", err)
	}
	ctx := context.Background()
	if err := index.Upsert(ctx, "kb_chunks", []Point{{ID: "chunk_1", Vector: []float32{0.1, 0.2}, Payload: map[string]any{"documentId": "doc_1"}}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if points, ok := upserted["points"].([]any); !ok || len(points) != 1 {
		t.Fatalf("upsert body = %v", upserted)
	}
	hits, err := index.Search(ctx, "kb_chunks", []float32{0.1, 0.2}, 2)
	if err != nil || len(hits) != 2 || hits[0].ID != "chunk_1" || hits[0].Score == 0 {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	if searchBody["limit"].(float64) != 2 {
		t.Fatalf("search limit = %v", searchBody["limit"])
	}
	if err := index.Delete(ctx, "kb_chunks", []string{"chunk_2"}); err != nil {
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
		{ID: "close", Vector: []float32{1, 0}},
		{ID: "far", Vector: []float32{0, 1}},
	})
	hits, err := index.Search(ctx, "kb", []float32{1, 0}, 1)
	if err != nil || len(hits) != 1 || hits[0].ID != "close" {
		t.Fatalf("memory search = %+v, %v", hits, err)
	}
	_ = index.Delete(ctx, "kb", []string{"close"})
	hits, _ = index.Search(ctx, "kb", []float32{1, 0}, 5)
	if len(hits) != 1 || hits[0].ID != "far" {
		t.Fatalf("after delete = %+v", hits)
	}
}

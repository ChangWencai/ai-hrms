package embedding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIProviderParsesEmbedding(t *testing.T) {
	var path, auth, model string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model, _ = body["model"].(string)
		_, _ = w.Write([]byte(`{"data":[{"embedding":[0.1,0.2,0.3]}]}`))
	}))
	defer server.Close()

	provider, err := NewOpenAIProvider(OpenAIConfig{BaseURL: server.URL, APIKey: "sk-test", Model: "text-embedding-3-small", Dimension: 3})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	vector, err := provider.Embed(context.Background(), "年假制度")
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(vector) != 3 || vector[0] != 0.1 {
		t.Fatalf("vector = %v", vector)
	}
	if path != "/embeddings" || auth != "Bearer sk-test" || model != "text-embedding-3-small" {
		t.Fatalf("request = %s %s %s", path, auth, model)
	}
	if provider.Dimension() != 3 || provider.ModelCode() != "text-embedding-3-small" {
		t.Fatalf("metadata = %d %s", provider.Dimension(), provider.ModelCode())
	}
}

func TestOpenAIProviderRejectsFailures(t *testing.T) {
	if _, err := NewOpenAIProvider(OpenAIConfig{}); err == nil {
		t.Fatal("empty config must be rejected")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	provider, _ := NewOpenAIProvider(OpenAIConfig{BaseURL: server.URL, Model: "m", Dimension: 3})
	if _, err := provider.Embed(context.Background(), "x"); err == nil {
		t.Fatal("empty data must surface an error")
	}
}

// Package vectorstore abstracts the external vector index. The Qdrant driver
// speaks the REST API so no SDK dependency is required; the memory driver keeps
// local development and tests self-contained.
package vectorstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Point is one indexed vector.
type Point struct {
	ID      string         `json:"id"`
	Vector  []float32      `json:"vector"`
	Payload map[string]any `json:"payload,omitempty"`
}

// Hit is one search result.
type Hit struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

// SearchScope is the authoritative tenant and document-version allowlist.
// An empty scope never searches the collection.
type SearchScope struct {
	TenantID         uint64
	DocumentVersions []string
	EmbeddingModel   string
}

func (s SearchScope) empty() bool {
	return s.TenantID == 0 || len(s.DocumentVersions) == 0 || s.EmbeddingModel == ""
}

// Index stores and searches vectors.
type Index interface {
	Upsert(ctx context.Context, collection string, points []Point) error
	Search(ctx context.Context, collection string, vector []float32, limit int, scope SearchScope) ([]Hit, error)
	Delete(ctx context.Context, collection string, ids []string) error
}

// QdrantConfig configures the Qdrant driver.
type QdrantConfig struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// Qdrant is a REST client for a Qdrant collection.
type Qdrant struct {
	baseURL string
	apiKey  string
	client  *http.Client
	timeout time.Duration
}

// NewQdrant builds the Qdrant driver.
func NewQdrant(config QdrantConfig) (*Qdrant, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("qdrant base URL is required")
	}
	if !strings.Contains(baseURL, "://") {
		baseURL = "http://" + baseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return nil, errors.New("invalid qdrant base URL")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Qdrant{baseURL: baseURL, apiKey: config.APIKey, client: client, timeout: timeout}, nil
}

// Upsert writes points into a collection.
func (q *Qdrant) Upsert(ctx context.Context, collection string, points []Point) error {
	if len(points) == 0 {
		return nil
	}
	rows := make([]map[string]any, 0, len(points))
	for _, point := range points {
		rows = append(rows, map[string]any{"id": pointID(point.ID), "vector": point.Vector, "payload": point.Payload})
	}
	body := map[string]any{"points": rows}
	collectionPath := "/collections/" + url.PathEscape(collection)
	pointsPath := collectionPath + "/points?wait=true"
	err := q.call(ctx, http.MethodPut, pointsPath, body, nil)
	var rejected statusError
	if !errors.As(err, &rejected) || rejected != http.StatusNotFound || len(points[0].Vector) == 0 {
		return err
	}
	create := map[string]any{"vectors": map[string]any{"size": len(points[0].Vector), "distance": "Cosine"}}
	if err := q.call(ctx, http.MethodPut, collectionPath, create, nil); err != nil &&
		(!errors.As(err, &rejected) || rejected != http.StatusConflict) {
		return err
	}
	return q.call(ctx, http.MethodPut, pointsPath, body, nil)
}

// Search returns the nearest neighbours of a vector.
func (q *Qdrant) Search(ctx context.Context, collection string, vector []float32, limit int, scope SearchScope) ([]Hit, error) {
	if scope.empty() {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	body := map[string]any{
		"query": vector, "limit": limit, "with_payload": false, "with_vector": false,
		"filter": map[string]any{"must": []map[string]any{
			{"key": "tenantId", "match": map[string]any{"value": scope.TenantID}},
			{"key": "documentVersion", "match": map[string]any{"any": scope.DocumentVersions}},
			{"key": "embeddingModel", "match": map[string]any{"value": scope.EmbeddingModel}},
		}},
	}
	var response struct {
		Result struct {
			Points []struct {
				ID    json.RawMessage `json:"id"`
				Score float64         `json:"score"`
			} `json:"points"`
		} `json:"result"`
	}
	if err := q.call(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/query", body, &response); err != nil {
		return nil, err
	}
	hits := make([]Hit, 0, len(response.Result.Points))
	for _, point := range response.Result.Points {
		var id string
		if len(point.ID) > 0 && point.ID[0] == '"' {
			if json.Unmarshal(point.ID, &id) != nil {
				continue
			}
		} else {
			var numeric uint64
			if json.Unmarshal(point.ID, &numeric) != nil || numeric == 0 {
				continue
			}
			id = strconv.FormatUint(numeric, 10)
		}
		hits = append(hits, Hit{ID: id, Score: point.Score})
	}
	return hits, nil
}

// Delete removes points by identifier.
func (q *Qdrant) Delete(ctx context.Context, collection string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	points := make([]any, 0, len(ids))
	for _, id := range ids {
		points = append(points, pointID(id))
	}
	body := map[string]any{"points": points}
	return q.call(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/delete?wait=true", body, nil)
}

func pointID(id string) any {
	if numeric, err := strconv.ParseUint(id, 10, 64); err == nil {
		return numeric
	}
	return id // Qdrant also accepts UUIDs.
}

type statusError int

func (e statusError) Error() string {
	return "vector store rejected the request with status " + strconv.Itoa(int(e))
}

func (q *Qdrant) call(ctx context.Context, method, path string, body, out any) error {
	callCtx, cancel := context.WithTimeout(ctx, q.timeout)
	defer cancel()
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(callCtx, method, q.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if q.apiKey != "" {
		request.Header.Set("api-key", q.apiKey)
	}
	response, err := q.client.Do(request)
	if err != nil {
		return errors.New("vector store is unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return statusError(response.StatusCode)
	}
	if out == nil {
		_, err := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		return err
	}
	return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(out)
}

// Memory is an in-process index used for local development and tests.
type Memory struct {
	mu     sync.RWMutex
	points map[string]map[string]Point
}

// NewMemory builds an empty in-process index.
func NewMemory() *Memory { return &Memory{points: map[string]map[string]Point{}} }

// Upsert writes points into the collection.
func (m *Memory) Upsert(_ context.Context, collection string, points []Point) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.points[collection]
	if !ok {
		stored = map[string]Point{}
		m.points[collection] = stored
	}
	for _, point := range points {
		stored[point.ID] = point
	}
	return nil
}

// Search returns the nearest neighbours by cosine similarity.
func (m *Memory) Search(_ context.Context, collection string, vector []float32, limit int, scope SearchScope) ([]Hit, error) {
	if scope.empty() {
		return nil, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 10
	}
	hits := make([]Hit, 0, len(m.points[collection]))
	versions := make(map[string]bool, len(scope.DocumentVersions))
	for _, version := range scope.DocumentVersions {
		versions[version] = true
	}
	for id, point := range m.points[collection] {
		version, _ := point.Payload["documentVersion"].(string)
		if point.Payload["tenantId"] != scope.TenantID || point.Payload["embeddingModel"] != scope.EmbeddingModel || !versions[version] {
			continue
		}
		hits = append(hits, Hit{ID: id, Score: cosine(vector, point.Vector)})
	}
	sort.Slice(hits, func(left, right int) bool {
		if hits[left].Score == hits[right].Score {
			return hits[left].ID < hits[right].ID
		}
		return hits[left].Score > hits[right].Score
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// Delete removes points by identifier.
func (m *Memory) Delete(_ context.Context, collection string, ids []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range ids {
		delete(m.points[collection], id)
	}
	return nil
}

func cosine(left, right []float32) float64 {
	if len(left) != len(right) || len(left) == 0 {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for index := range left {
		dot += float64(left[index]) * float64(right[index])
		leftNorm += float64(left[index]) * float64(left[index])
		rightNorm += float64(right[index]) * float64(right[index])
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (sqrt(leftNorm) * sqrt(rightNorm))
}

func sqrt(value float64) float64 {
	if value <= 0 {
		return 0
	}
	guess := value
	for range 32 {
		guess = 0.5 * (guess + value/guess)
	}
	return guess
}

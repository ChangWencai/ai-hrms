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

// Index stores and searches vectors.
type Index interface {
	Upsert(ctx context.Context, collection string, points []Point) error
	Search(ctx context.Context, collection string, vector []float32, limit int) ([]Hit, error)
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
	body := map[string]any{"points": points}
	return q.call(ctx, http.MethodPut, "/collections/"+collection+"/points?wait=true", body, nil)
}

// Search returns the nearest neighbours of a vector.
func (q *Qdrant) Search(ctx context.Context, collection string, vector []float32, limit int) ([]Hit, error) {
	if limit <= 0 {
		limit = 10
	}
	body := map[string]any{"vector": vector, "limit": limit, "with_payload": false}
	var response struct {
		Result []Hit `json:"result"`
	}
	if err := q.call(ctx, http.MethodPost, "/collections/"+collection+"/points/search", body, &response); err != nil {
		return nil, err
	}
	return response.Result, nil
}

// Delete removes points by identifier.
func (q *Qdrant) Delete(ctx context.Context, collection string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	body := map[string]any{"points": ids}
	return q.call(ctx, http.MethodPost, "/collections/"+collection+"/points/delete?wait=true", body, nil)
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
	payload, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return errors.New("vector store rejected the request with status " + strconv.Itoa(response.StatusCode))
	}
	if out == nil || len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, out)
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
func (m *Memory) Search(_ context.Context, collection string, vector []float32, limit int) ([]Hit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 10
	}
	hits := make([]Hit, 0, len(m.points[collection]))
	for id, point := range m.points[collection] {
		hits = append(hits, Hit{ID: id, Score: cosine(vector, point.Vector)})
	}
	sort.Slice(hits, func(left, right int) bool { return hits[left].Score > hits[right].Score })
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

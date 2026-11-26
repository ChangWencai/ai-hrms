package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenAIConfig configures an OpenAI-compatible embeddings endpoint.
type OpenAIConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Dimension  int
	HTTPClient *http.Client
	Timeout    time.Duration
}

// OpenAI calls POST {baseURL}/embeddings on an OpenAI-compatible service.
type OpenAI struct {
	baseURL   string
	apiKey    string
	model     string
	dimension int
	client    *http.Client
	timeout   time.Duration
}

// NewOpenAIProvider builds the OpenAI-compatible embedding provider.
func NewOpenAIProvider(config OpenAIConfig) (*OpenAI, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	model := strings.TrimSpace(config.Model)
	if baseURL == "" || model == "" {
		return nil, errors.New("embedding base URL and model are required")
	}
	if config.Dimension <= 0 {
		return nil, errors.New("embedding dimension must be positive")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &OpenAI{baseURL: baseURL, apiKey: config.APIKey, model: model, dimension: config.Dimension, client: client, timeout: timeout}, nil
}

// Dimension returns the configured vector size.
func (p *OpenAI) Dimension() int { return p.dimension }

// ModelCode identifies the model for stored chunk metadata.
func (p *OpenAI) ModelCode() string { return p.model }

// Embed requests one vector for the text.
func (p *OpenAI) Embed(ctx context.Context, text string) ([]float32, error) {
	callCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	payload, err := json.Marshal(map[string]any{"model": p.model, "input": text})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(callCtx, http.MethodPost, p.baseURL+"/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, errors.New("embedding provider is unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, errors.New("embedding provider rejected the request")
	}
	var decoded struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil || len(decoded.Data) == 0 || len(decoded.Data[0].Embedding) == 0 {
		return nil, errors.New("embedding provider returned an invalid payload")
	}
	vector := decoded.Data[0].Embedding
	if len(vector) != p.dimension {
		return nil, errors.New("embedding dimension does not match the configured model")
	}
	return vector, nil
}

package ai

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

// modelFailure is a stable, safe failure code, without provider response data.
type modelFailure string

func (e modelFailure) Error() string { return string(e) }

const (
	modelUnavailable     modelFailure = "MODEL_UNAVAILABLE"
	modelRequestRejected modelFailure = "MODEL_REQUEST_REJECTED"
	modelResponseInvalid modelFailure = "MODEL_RESPONSE_INVALID"
)

// OpenAIGatewayConfig configures an OpenAI-compatible chat completion gateway.
type OpenAIGatewayConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
	// MaxOutputTokens caps one completion. Zero omits the field so the provider
	// default applies instead of sending max_tokens=0, which some providers reject.
	MaxOutputTokens int
	// ThinkingMode controls the provider reasoning switch: "enabled", "disabled",
	// or "" to omit the field. Omission keeps plain OpenAI-compatible providers
	// working (unknown parameters can be rejected); DeepSeek defaults to thinking
	// on, so it must be set to "disabled" explicitly.
	ThinkingMode string
	HTTPClient   *http.Client
}

// OpenAIGateway plans tool calls through a chat completion model. The model must
// answer with a JSON object `{"toolCalls":[{"code":"...","arguments":{}}],"notes":"..."}`
// and unknown tool codes are dropped so the runtime only executes registered
// tools; the runtime still enforces permissions.
type OpenAIGateway struct {
	baseURL         string
	apiKey          string
	model           string
	timeout         time.Duration
	maxOutputTokens int
	thinkingMode    string
	client          *http.Client
}

// NewOpenAIGateway builds the chat completion gateway.
func NewOpenAIGateway(config OpenAIGatewayConfig) (*OpenAIGateway, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	model := strings.TrimSpace(config.Model)
	if baseURL == "" || model == "" {
		return nil, errors.New("model base URL and name are required")
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	maxTokens := config.MaxOutputTokens
	if maxTokens < 0 {
		maxTokens = 0
	}
	return &OpenAIGateway{
		baseURL: baseURL, apiKey: config.APIKey, model: model,
		timeout: timeout, maxOutputTokens: maxTokens,
		thinkingMode: normaliseThinkingMode(config.ThinkingMode), client: client,
	}, nil
}

// normaliseThinkingMode keeps only the two supported values; anything else
// means "omit the field".
func normaliseThinkingMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "enabled":
		return "enabled"
	case "disabled":
		return "disabled"
	default:
		return ""
	}
}

// Plan asks the model for tool calls and answer notes.
func (g *OpenAIGateway) Plan(ctx context.Context, request PlanRequest) (PlanResponse, error) {
	callCtx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	fields := map[string]any{
		"model": g.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt(request.Tools)},
			{"role": "user", "content": userPrompt(request)},
		},
		"temperature":     0,
		"response_format": map[string]string{"type": "json_object"},
	}
	if g.maxOutputTokens > 0 {
		fields["max_tokens"] = g.maxOutputTokens
	}
	// 显式声明思考模式:提供方默认值不一(DeepSeek 默认开启),不写会拿到
	// 思维链并挤占 max_tokens;留空则不发送,兼容不支持该参数的提供方。
	if g.thinkingMode != "" {
		fields["thinking"] = map[string]string{"type": g.thinkingMode}
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return PlanResponse{}, modelRequestRejected
	}
	httpRequest, err := http.NewRequestWithContext(callCtx, http.MethodPost, g.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return PlanResponse{}, modelRequestRejected
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	if g.apiKey != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+g.apiKey)
	}
	response, err := g.client.Do(httpRequest)
	if err != nil {
		return PlanResponse{}, modelUnavailable
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError {
		return PlanResponse{}, modelUnavailable
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return PlanResponse{}, modelRequestRejected
	}
	const maxBody = 4 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil {
		return PlanResponse{}, modelUnavailable
	}
	if len(body) > maxBody {
		return PlanResponse{}, modelResponseInvalid
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     uint64 `json:"prompt_tokens"`
			CompletionTokens uint64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &completion); err != nil || len(completion.Choices) == 0 {
		return PlanResponse{}, modelResponseInvalid
	}
	plan, err := parsePlan(completion.Choices[0].Message.Content, request.Tools)
	if err != nil {
		return PlanResponse{}, modelResponseInvalid
	}
	plan.Usage = TokenUsage{
		InputTokens:  completion.Usage.PromptTokens,
		OutputTokens: completion.Usage.CompletionTokens,
	}
	return plan, nil
}

// parsePlan decodes the model JSON and keeps only registered tool codes.
func parsePlan(content string, tools []ToolSpec) (PlanResponse, error) {
	var decoded struct {
		ToolCalls []struct {
			Code      string         `json:"code"`
			Arguments map[string]any `json:"arguments"`
		} `json:"toolCalls"`
		Notes string `json:"notes"`
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(content), "```"), "```"))
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil || decoded.ToolCalls == nil {
		return PlanResponse{}, modelResponseInvalid
	}
	allowed := make(map[string]struct{}, len(tools))
	for _, tool := range tools {
		allowed[tool.Code] = struct{}{}
	}
	plan := PlanResponse{Notes: strings.TrimSpace(decoded.Notes)}
	for _, call := range decoded.ToolCalls {
		code := strings.TrimSpace(call.Code)
		if _, ok := allowed[code]; !ok {
			continue
		}
		if call.Arguments == nil {
			call.Arguments = map[string]any{}
		}
		plan.ToolCalls = append(plan.ToolCalls, ToolCall{Code: code, Arguments: call.Arguments})
	}
	return plan, nil
}

func systemPrompt(tools []ToolSpec) string {
	schemas := make(map[string]map[string]any, len(tools))
	for _, tool := range tools {
		schemas[tool.Code] = tool.InputSchema
	}
	encoded, _ := json.Marshal(schemas)
	return "你是企业 HR 助手。只依据工具结果回答，不得编造制度或数字。" +
		"可用工具及其 arguments 格式：" + string(encoded) +
		"。请仅输出 JSON：{\"toolCalls\":[{\"code\":\"工具码\",\"arguments\":{}}],\"notes\":\"给用户的简要说明\"}。"
}

func userPrompt(request PlanRequest) string {
	var builder strings.Builder
	if request.ReferenceDate != "" {
		builder.WriteString("参考日期（UTC）：")
		builder.WriteString(request.ReferenceDate)
		builder.WriteByte('\n')
	}
	builder.WriteString("用户问题：")
	builder.WriteString(request.Query)
	if len(request.Memories) > 0 {
		builder.WriteString("\n已知偏好：")
		builder.WriteString(strings.Join(request.Memories, "；"))
	}
	if len(request.Evidence) > 0 {
		builder.WriteString("\n可引用证据：")
		builder.WriteString(strings.Join(request.Evidence, "；"))
	}
	return builder.String()
}

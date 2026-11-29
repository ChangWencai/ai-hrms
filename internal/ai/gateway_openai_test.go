package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIGatewayPlansRegisteredToolsOnly(t *testing.T) {
	var auth, model string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model, _ = body["model"].(string)
		plan := `{"toolCalls":[{"code":"knowledge.search","arguments":{"query":"年假"}},{"code":"unknown.tool","arguments":{}}],"notes":"查询制度"}`
		response, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": plan}}},
		})
		_, _ = w.Write(response)
	}))
	defer server.Close()

	gateway, err := NewOpenAIGateway(OpenAIGatewayConfig{BaseURL: server.URL, APIKey: "sk-test", Model: "gpt-4o-mini"})
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	plan, err := gateway.Plan(context.Background(), PlanRequest{
		Query: "年假怎么算？",
		Tools: []ToolSpec{{Code: ToolKnowledgeSearch, RiskLevel: RiskL1}},
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.ToolCalls) != 1 || plan.ToolCalls[0].Code != ToolKnowledgeSearch {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.ToolCalls[0].Arguments["query"] != "年假" || plan.Notes != "查询制度" {
		t.Fatalf("plan payload = %+v", plan)
	}
	if auth != "Bearer sk-test" || model != "gpt-4o-mini" {
		t.Fatalf("request metadata = %s %s", auth, model)
	}
}

func TestOpenAIGatewayRejectsMalformedPlan(t *testing.T) {
	if _, err := NewOpenAIGateway(OpenAIGatewayConfig{}); err == nil {
		t.Fatal("empty config must be rejected")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": "不是 JSON"}}},
		})
		_, _ = w.Write(response)
	}))
	defer server.Close()
	gateway, _ := NewOpenAIGateway(OpenAIGatewayConfig{BaseURL: server.URL, Model: "m"})
	if _, err := gateway.Plan(context.Background(), PlanRequest{Query: "x"}); err == nil {
		t.Fatal("malformed plan must surface an error")
	}
}

// 单次调用必须带上配置的输出上限,否则模型按提供方默认长度生成,
// 成本与延迟不受 HR_MODEL_MAX_OUTPUT_TOKENS 控制。
func TestOpenAIGatewaySendsMaxOutputTokens(t *testing.T) {
	var raw any
	var present bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, present = body["max_tokens"]
		response, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": `{"toolCalls":[],"notes":""}`}}},
		})
		_, _ = w.Write(response)
	}))
	defer server.Close()

	gateway, err := NewOpenAIGateway(OpenAIGatewayConfig{
		BaseURL: server.URL, Model: "deepseek-chat", MaxOutputTokens: 256,
	})
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	if _, err := gateway.Plan(context.Background(), PlanRequest{Query: "年假"}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !present {
		t.Fatal("request body is missing max_tokens")
	}
	value, ok := raw.(float64)
	if !ok || value != 256 {
		t.Fatalf("max_tokens = %v, want 256", raw)
	}
}

// 未配置(0)时不能发送 max_tokens=0:部分提供方会把 0 当作"最多 0 个 token"直接拒绝。
func TestOpenAIGatewayOmitsMaxOutputTokensWhenUnset(t *testing.T) {
	var present bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, present = body["max_tokens"]
		response, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": `{"toolCalls":[],"notes":""}`}}},
		})
		_, _ = w.Write(response)
	}))
	defer server.Close()

	gateway, err := NewOpenAIGateway(OpenAIGatewayConfig{BaseURL: server.URL, Model: "deepseek-chat"})
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	if _, err := gateway.Plan(context.Background(), PlanRequest{Query: "年假"}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if present {
		t.Fatal("unset max output tokens must be omitted from the request")
	}
}

// 留空时不发送 thinking 字段:纯 OpenAI 兼容提供方可能拒绝未知参数。
func TestOpenAIGatewayOmitsThinkingByDefault(t *testing.T) {
	thinking, present := captureThinking(t, OpenAIGatewayConfig{BaseURL: "http://placeholder", Model: "gpt-4o-mini"})
	if present {
		t.Fatalf("thinking field must be omitted, got type %q", thinking)
	}
}

// DeepSeek 思考模式默认开启,思维链会先消耗 max_tokens,导致 content 为空,
// 进而被 JSON 解析失败掩盖成"静默降级到 Mock";配置 disabled 必须显式下发。
func TestOpenAIGatewayDisablesThinkingWhenConfigured(t *testing.T) {
	thinking, _ := captureThinking(t, OpenAIGatewayConfig{
		BaseURL: "http://placeholder", Model: "deepseek-flash", ThinkingMode: "disabled",
	})
	if thinking != "disabled" {
		t.Fatalf("thinking.type = %q, want disabled", thinking)
	}
}

func TestOpenAIGatewayEnablesThinkingWhenConfigured(t *testing.T) {
	thinking, _ := captureThinking(t, OpenAIGatewayConfig{
		BaseURL: "http://placeholder", Model: "deepseek-flash", ThinkingMode: "enabled",
	})
	if thinking != "enabled" {
		t.Fatalf("thinking.type = %q, want enabled", thinking)
	}
}

// captureThinking runs one Plan call against a stub server and returns
// request.body["thinking"]["type"].
func captureThinking(t *testing.T, config OpenAIGatewayConfig) (string, bool) {
	t.Helper()
	var captured string
	var present bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if thinking, ok := body["thinking"].(map[string]any); ok {
			present = true
			captured, _ = thinking["type"].(string)
		}
		response, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": `{"toolCalls":[],"notes":""}`}}},
		})
		_, _ = w.Write(response)
	}))
	defer server.Close()

	config.BaseURL = server.URL
	gateway, err := NewOpenAIGateway(config)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	if _, err := gateway.Plan(context.Background(), PlanRequest{Query: "年假"}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	return captured, present
}

// 提供方返回的 usage 必须被解析出来,否则账单与配额只能看到 0 token。
func TestOpenAIGatewayParsesUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": `{"toolCalls":[],"notes":""}`}}},
			"usage": map[string]any{
				"prompt_tokens":     123,
				"completion_tokens": 45,
				"total_tokens":      168,
			},
		})
		_, _ = w.Write(response)
	}))
	defer server.Close()

	gateway, err := NewOpenAIGateway(OpenAIGatewayConfig{BaseURL: server.URL, Model: "deepseek-flash"})
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	plan, err := gateway.Plan(context.Background(), PlanRequest{Query: "年假"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Usage.InputTokens != 123 || plan.Usage.OutputTokens != 45 {
		t.Fatalf("usage = %+v, want input 123 output 45", plan.Usage)
	}
}

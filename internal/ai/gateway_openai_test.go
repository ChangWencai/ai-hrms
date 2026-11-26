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

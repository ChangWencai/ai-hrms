package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type countingPlanner struct{ calls int }

func (p *countingPlanner) Plan(ctx context.Context, req PlanRequest) (PlanResponse, error) {
	p.calls++
	return NewMockGateway().Plan(ctx, req)
}

func TestRemoteModelFailureDoesNotRunMockPlan(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"unavailable", 503, "private provider diagnostic", "MODEL_UNAVAILABLE"},
		{"rejected", 401, "private provider diagnostic", "MODEL_REQUEST_REJECTED"},
		{"invalid plan", 200, `{"choices":[{"message":{"content":"{}"}}]}`, "MODEL_RESPONSE_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			primary, err := NewOpenAIGateway(OpenAIGatewayConfig{BaseURL: server.URL, Model: "test"})
			if err != nil {
				t.Fatal(err)
			}
			mock := &countingPlanner{}
			wrapper, err := NewFallbackGateway(primary, mock, nil)
			if err != nil {
				t.Fatal(err)
			}
			env := newTestEnv(t, []string{"ai.use"})
			env.service.gateway = wrapper
			runID := queueToolTestRun(t, env, "remote-failure")
			if n, err := env.service.ProcessRunsOnce(env.ctx); n != 1 || err != nil {
				t.Fatalf("process = %d, %v", n, err)
			}
			run, err := env.service.GetRun(env.ctx, runID)
			if err != nil || run.Status != RunFailed || run.ErrorCode == nil || *run.ErrorCode != tc.want || run.ResultText != nil || mock.calls != 0 {
				t.Fatalf("run = %+v, error = %v, mock calls = %d", run, err, mock.calls)
			}
			events, err := env.service.RunEvents(env.ctx, runID, 0)
			if err != nil {
				t.Fatal(err)
			}
			terminal := events[len(events)-1]
			body, err := env.service.EventPayload(terminal)
			if err != nil {
				t.Fatal(err)
			}
			var event struct{ ErrorCode string }
			if err := json.Unmarshal([]byte(body), &event); err != nil || terminal.EventType != "run.failed" || event.ErrorCode != tc.want {
				t.Fatalf("terminal event = %s %s, %v", terminal.EventType, body, err)
			}
		})
	}
}

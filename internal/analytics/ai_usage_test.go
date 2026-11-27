package analytics

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/ai"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// stubAIUsage reports fixed token consumption.
type stubAIUsage struct {
	stats ai.UsageStats
}

func (s stubAIUsage) UsageStats(context.Context, time.Time, time.Time) (ai.UsageStats, error) {
	return s.stats, nil
}

// TestAITokenMetricReportsUsage covers PRD SAAS-004: usage reporting must include
// AI token consumption. The records were written but never surfaced anywhere.
func TestAITokenMetricReportsUsage(t *testing.T) {
	usage := stubAIUsage{stats: ai.UsageStats{
		InputTokens: 1200, OutputTokens: 800, CachedTokens: 100,
		Daily: []ai.UsageDailyPoint{
			{Date: "2026-11-01", InputTokens: 700, OutputTokens: 500},
			{Date: "2026-11-02", InputTokens: 500, OutputTokens: 300},
		},
	}}
	service, err := NewService(Options{
		Workforce: &stubWorkforce{}, Leave: &stubLeave{}, Org: stubOrg{}, AIUsage: usage,
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})

	catalog, err := service.Catalog(ctx)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	found := false
	for _, definition := range catalog {
		if definition.Code == MetricAITokens {
			found = true
			if definition.Unit != "Token" {
				t.Fatalf("unit = %q", definition.Unit)
			}
		}
	}
	if !found {
		t.Fatalf("AI token metric missing from the catalog: %+v", catalog)
	}

	result, err := service.Query(ctx, QueryInput{
		Metrics: []string{MetricAITokens}, FromDate: "2026-11-01", ToDate: "2026-11-30",
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(result.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(result.Results))
	}
	metric := result.Results[0]
	if metric.Total != "2000" {
		t.Fatalf("total tokens = %q, want 2000", metric.Total)
	}
	if len(metric.Points) != 2 {
		t.Fatalf("daily points = %d, want 2", len(metric.Points))
	}
	if metric.Points[0].Value != "1200" {
		t.Fatalf("first day tokens = %q, want 1200", metric.Points[0].Value)
	}
}

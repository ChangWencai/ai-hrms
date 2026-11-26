package embedding

import (
	"context"
	"math"
	"testing"
)

func TestHashProviderNormalizesAndIsDeterministic(t *testing.T) {
	provider, err := NewHashProvider(64, "")
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	first, err := provider.Embed(context.Background(), "员工每年享有带薪年假")
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	second, _ := provider.Embed(context.Background(), "员工每年享有带薪年假")
	if len(first) != 64 || provider.Dimension() != 64 || provider.ModelCode() != "local-hash" {
		t.Fatalf("unexpected provider shape: %d %s", len(first), provider.ModelCode())
	}
	var norm float64
	for index := range first {
		if first[index] != second[index] {
			t.Fatalf("embedding is not deterministic at %d", index)
		}
		norm += float64(first[index]) * float64(first[index])
	}
	if math.Abs(norm-1) > 1e-5 {
		t.Fatalf("vector is not normalized: %f", norm)
	}
}

func TestCosineRanksRelatedTextHigher(t *testing.T) {
	provider, _ := NewHashProvider(256, "local-hash")
	query, _ := provider.Embed(context.Background(), "年假余额")
	related, _ := provider.Embed(context.Background(), "员工年假余额与请假规则")
	unrelated, _ := provider.Embed(context.Background(), "报销流程与发票抬头")
	if Cosine(query, related) <= Cosine(query, unrelated) {
		t.Fatalf("related similarity %f should exceed unrelated %f", Cosine(query, related), Cosine(query, unrelated))
	}
}

func TestHashProviderRejectsBadDimension(t *testing.T) {
	if _, err := NewHashProvider(0, ""); err == nil {
		t.Fatal("zero dimension should be rejected")
	}
}

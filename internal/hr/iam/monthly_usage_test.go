package iam

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

type usageSources struct {
	checkTenant func(uint64)
	asOf        time.Time
	from, to    time.Time
	active      int64
	parsed      int64
	bytes       int64
	parseErr    error
	storageErr  error
}

func (s *usageSources) CountActiveEmployees(_ context.Context, tenantID uint64, now time.Time) (int64, error) {
	s.checkTenant(tenantID)
	s.asOf = now
	return s.active, nil
}

func (s *usageSources) CountSuccessfulDocumentParses(_ context.Context, tenantID uint64, from, to time.Time) (int64, error) {
	s.checkTenant(tenantID)
	s.from, s.to = from, to
	return s.parsed, s.parseErr
}

func TestBackfillMonthlyDocumentParsesUpdatesOnlyTheClosedTenantPeriod(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()
	tenantID := mustTenantID(t, env.register(t, "计量补录", "管理员", "13800000000"))
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	now := end
	env.service.now = func() time.Time { return now }
	sources := &usageSources{parsed: 4, checkTenant: func(id uint64) {
		if id != tenantID {
			t.Fatalf("usage tenant = %d, want %d", id, tenantID)
		}
	}}
	env.service.SetMonthlyUsageSources(nil, sources)

	historical := TenantUsageMonthly{
		TenantID: tenantID, ID: 1, PeriodStart: start, ParsedDocuments: 1,
		ActiveEmployees: 8, FileBytes: 7200, AIRuns: 2, AIInputTokens: 12, AIOutputTokens: 4,
	}
	current := TenantUsageMonthly{TenantID: tenantID, ID: 2, PeriodStart: end, ParsedDocuments: 5}
	otherTenant := TenantUsageMonthly{TenantID: tenantID + 1, ID: 3, PeriodStart: start, ParsedDocuments: 6}
	for _, row := range []TenantUsageMonthly{historical, current, otherTenant} {
		if err := env.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	find := func(want TenantUsageMonthly) TenantUsageMonthly {
		t.Helper()
		var got TenantUsageMonthly
		if err := env.db.Where("tenant_id = ? AND period_start = ?", want.TenantID, want.PeriodStart).Take(&got).Error; err != nil {
			t.Fatal(err)
		}
		return got
	}
	backfill := func(period time.Time, wantErr error) {
		t.Helper()
		err := env.service.BackfillMonthlyDocumentParses(ctx, tenantID, period)
		if wantErr == apperr.BadRequest && err != nil && apperr.From(err).Code == apperr.BadRequest.Code {
			return
		}
		if !errors.Is(err, wantErr) {
			t.Fatalf("backfill(%v) = %v, want %v", period, err, wantErr)
		}
	}

	// A new month in Shanghai is not yet a closed month in UTC.
	now = end.Add(-7 * time.Hour).In(time.FixedZone("UTC+8", 8*3600))
	backfill(start, apperr.BadRequest)
	now = end
	backfill(end, apperr.BadRequest)
	backfill(start.AddDate(0, 0, 1), apperr.BadRequest)
	backfill(start.AddDate(0, -1, 0), apperr.NotFound)
	if !sources.from.IsZero() {
		t.Fatal("rejected periods must not query the source")
	}

	backfill(start, nil)
	if sources.from != start || sources.to != end || !sources.asOf.IsZero() {
		t.Fatalf("unexpected source calls: parse [%v, %v), workforce %v", sources.from, sources.to, sources.asOf)
	}
	first := find(historical)
	if first.ParsedDocuments != 4 || first.ActiveEmployees != 8 || first.FileBytes != 7200 ||
		first.AIRuns != 2 || first.AIInputTokens != 12 || first.AIOutputTokens != 4 ||
		find(current).ParsedDocuments != 5 || find(otherTenant).ParsedDocuments != 6 {
		t.Fatalf("unexpected usage after backfill: %+v", first)
	}
	backfill(start, nil)
	if got := find(historical); !got.UpdatedAt.Equal(first.UpdatedAt) || got.ParsedDocuments != 4 {
		t.Fatalf("unchanged count rewrote the row: %+v", got)
	}
	sources.parsed, sources.parseErr = 0, errors.New("parse counts unavailable")
	backfill(start, sources.parseErr)
	if got := find(historical); got.ParsedDocuments != 4 {
		t.Fatalf("source failure changed usage: %+v", got)
	}
	sources.parseErr = nil
	backfill(start, nil)
	if got := find(historical); got.ParsedDocuments != 0 {
		t.Fatalf("known zero did not replace the count: %+v", got)
	}
}

func (s *usageSources) SumStoredFileBytes(_ context.Context, tenantID uint64) (int64, error) {
	s.checkTenant(tenantID)
	return s.bytes, s.storageErr
}

func TestPlatformMonthlyUsageRefreshReplacesGaugesAndPreservesAI(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	tenantID := mustTenantID(t, env.register(t, "计量验证", "管理员", "13800000000"))
	now := time.Date(2026, 12, 1, 1, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	env.service.now = func() time.Time { return now }
	sources := &usageSources{active: 8, parsed: 3, bytes: 7200, checkTenant: func(id uint64) {
		if id != tenantID {
			t.Fatalf("usage tenant = %d, want %d", id, tenantID)
		}
	}}
	env.service.SetMonthlyUsageSources(sources, sources)
	for _, when := range []time.Time{start.AddDate(0, -1, 0), end} {
		if err := env.service.AddTenantUsage(ctx, tenantID, when, 999, 888); err != nil {
			t.Fatal(err)
		}
	}
	view := func(active, parsed, bytes, runs, input, output int64) {
		t.Helper()
		got, err := env.service.GetPlatformTenantUsage(ctx, tenantID)
		if err != nil || got.PeriodStart != "2026-11-01" || got.ActiveEmployees != active || got.ParsedDocuments != parsed ||
			got.FileBytes != bytes || got.AIRuns != runs || got.AIInputTokens != input || got.AIOutputTokens != output {
			t.Fatalf("usage = %+v, %v; want active=%d parsed=%d bytes=%d runs=%d in=%d out=%d", got, err, active, parsed, bytes, runs, input, output)
		}
	}
	view(8, 3, 7200, 0, 0, 0) // No AI yet: the other sources must still create this month's row.
	if !sources.asOf.Equal(now) || sources.asOf.Location() != time.UTC || sources.from != start || sources.to != end {
		t.Fatalf("unexpected period: %v [%v, %v)", sources.asOf, sources.from, sources.to)
	}
	if err := env.service.AddTenantUsage(ctx, tenantID, now, 12, 4); err != nil {
		t.Fatal(err)
	}
	sources.active, sources.parsed, sources.bytes = 7, 4, 6000
	view(7, 4, 6000, 1, 12, 4)
	view(7, 4, 6000, 1, 12, 4)

	failure := errors.New("storage unavailable")
	sources.active, sources.storageErr = 0, failure
	if _, err := env.service.GetPlatformTenantUsage(ctx, tenantID); !errors.Is(err, failure) {
		t.Fatalf("source error = %v, want %v", err, failure)
	}
	var persisted TenantUsageMonthly
	if err := env.db.Where("tenant_id = ? AND period_start = ?", tenantID, start).Take(&persisted).Error; err != nil ||
		persisted.ActiveEmployees != 7 || persisted.AIRuns != 1 || persisted.FileBytes != 6000 {
		t.Fatalf("failed refresh changed persisted totals: %+v, %v", persisted, err)
	}
}

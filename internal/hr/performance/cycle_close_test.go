package performance

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// TestCloseCycleArchivesResults guards PERF-005: a finished cycle must be
// closable so its results are archived as history. Before this action existed a
// cycle could be opened but never closed.
func TestCloseCycleArchivesResults(t *testing.T) {
	service, ctx := newTestService(t)
	cycle, err := service.CreateCycle(ctx, CreateCycleInput{
		Code: "2026H2", Name: "2026 下半年", CycleType: "half_yearly",
		StartsOn: "2026-07-01", EndsOn: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	cycleID, err := ids.Decode(ids.PerfCycle, cycle.CycleID)
	if err != nil {
		t.Fatalf("decode cycle: %v", err)
	}
	// A draft cycle cannot be archived directly.
	if _, err := service.CloseCycle(ctx, cycleID); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("close draft error = %v", err)
	}
	if _, err := service.OpenCycle(ctx, cycleID); err != nil {
		t.Fatalf("open cycle: %v", err)
	}
	closed, err := service.CloseCycle(ctx, cycleID)
	if err != nil {
		t.Fatalf("close cycle: %v", err)
	}
	if closed.Status != CycleClosed {
		t.Fatalf("status = %s, want %s", closed.Status, CycleClosed)
	}
	// Closing twice is idempotent.
	again, err := service.CloseCycle(ctx, cycleID)
	if err != nil {
		t.Fatalf("close again: %v", err)
	}
	if again.Status != CycleClosed {
		t.Fatalf("second close status = %s", again.Status)
	}
	// Archived cycles cannot be reopened.
	if _, err := service.OpenCycle(ctx, cycleID); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("reopen archived error = %v", err)
	}
}

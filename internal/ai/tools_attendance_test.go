package ai

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestAttendanceToolsAnswerPersonalQueries covers the ATT-007 assistant scope:
// the assistant must be able to read the caller's punches and summarise
// attendance exceptions, not only leave balances.
func TestAttendanceToolsAnswerPersonalQueries(t *testing.T) {
	environment := newTestEnv(t, nil)
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})

	recordsText, _, err := environment.service.executeTool(ctx,
		ToolCall{Code: ToolAttendanceRecords, Arguments: map[string]any{}},
		ToolSpec{Code: ToolAttendanceRecords}, nil)
	if err != nil {
		t.Fatalf("records tool: %v", err)
	}
	if !strings.Contains(recordsText, "打卡记录") || !strings.Contains(recordsText, "2026-12-01") {
		t.Fatalf("records answer = %q", recordsText)
	}

	exceptionsText, _, err := environment.service.executeTool(ctx,
		ToolCall{Code: ToolAttendanceExceptions, Arguments: map[string]any{}},
		ToolSpec{Code: ToolAttendanceExceptions}, nil)
	if err != nil {
		t.Fatalf("exceptions tool: %v", err)
	}
	if !strings.Contains(exceptionsText, "迟到 1 次") {
		t.Fatalf("exceptions answer = %q", exceptionsText)
	}

	// Both tools must be part of the published catalogue so the model can use them.
	codes := map[string]bool{}
	for _, spec := range builtinTools() {
		codes[spec.Code] = true
	}
	for _, code := range []string{ToolAttendanceRecords, ToolAttendanceExceptions} {
		if !codes[code] {
			t.Fatalf("tool %q is not published", code)
		}
	}
}

package ai

import (
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
)

func TestToolArgumentsFollowRegisteredObjectSchema(t *testing.T) {
	leave, _ := specByCode(ToolLeaveSubmit)
	valid := map[string]any{"leaveTypeCode": "annual", "startAt": "2027-01-01", "endAt": "2027-01-02", "reason": "休假"}
	if err := validateToolArguments(leave, valid); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string]map[string]any{
		"missing":      {"leaveTypeCode": "annual"},
		"extra":        {"leaveTypeCode": "annual", "startAt": "2027-01-01", "endAt": "2027-01-02", "reason": "休假", "unexpected": true},
		"wrong type":   {"leaveTypeCode": "annual", "startAt": []string{"2027-01-01"}, "endAt": "2027-01-02", "reason": "休假"},
		"blank reason": {"leaveTypeCode": "annual", "startAt": "2027-01-01", "endAt": "2027-01-02", "reason": " "},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateToolArguments(leave, args); !apperr.Is(err, "VALIDATION_FAILED") {
				t.Fatalf("expected validation failure: %v", err)
			}
		})
	}
	search, _ := specByCode(ToolKnowledgeSearch)
	if err := validateToolArguments(search, map[string]any{"query": "年假", "topK": 3.25}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("fractional integer accepted: %v", err)
	}
	if err := validateToolArguments(search, map[string]any{"query": "年假", "topK": 3.0}); err != nil {
		t.Fatal(err)
	}
}

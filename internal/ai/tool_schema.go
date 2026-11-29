package ai

import (
	"encoding/json"
	"math"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// Built-in tools accept closed JSON objects. Domain services still validate
// dates, identifiers, access and business state before acting on valid inputs.
func objectInputSchema(kinds map[string]any, required ...string) map[string]any {
	properties := make(map[string]any, len(kinds))
	for name, kind := range kinds {
		properties[name] = map[string]any{"type": kind}
	}
	for _, name := range required {
		rule, ok := properties[name].(map[string]any)
		if ok && rule["type"] == "string" {
			rule["minLength"] = 1
		}
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func requireToolFields(code string) []string {
	switch code {
	case ToolKnowledgeSearch:
		return []string{"query"}
	case ToolLeavePreview:
		return []string{"leaveTypeCode", "startAt", "endAt"}
	case ToolLeaveSubmit:
		return []string{"leaveTypeCode", "startAt", "endAt", "reason"}
	case ToolAdjustmentSubmit:
		return []string{"punchType", "punchAt", "reason"}
	case ToolInterviewQuestions, ToolInterviewSummary:
		return []string{"interviewId"}
	case ToolCandidateMatch:
		return []string{"candidateId", "requisitionId"}
	case ToolPayrollCost:
		return []string{"fromMonth", "toMonth"}
	default:
		return nil
	}
}

func validateToolArguments(spec ToolSpec, arguments map[string]any) error {
	properties, ok := spec.InputSchema["properties"].(map[string]any)
	if !ok || spec.InputSchema["type"] != "object" || spec.InputSchema["additionalProperties"] != false {
		return apperr.DependencyUnavailable.WithDetail("工具参数规范不可用。")
	}
	required, _ := spec.InputSchema["required"].([]string)
	for _, name := range required {
		if _, exists := arguments[name]; !exists {
			return invalidToolArguments()
		}
	}
	for name, value := range arguments {
		rule, ok := properties[name].(map[string]any)
		if !ok {
			return invalidToolArguments()
		}
		switch rule["type"] {
		case "string":
			text, isText := value.(string)
			if !isText || (rule["minLength"] == 1 && strings.TrimSpace(text) == "") {
				return invalidToolArguments()
			}
		case "integer", "number":
			var number float64
			switch v := value.(type) {
			case int:
				number = float64(v)
			case float64:
				number = v
			case json.Number:
				parsed, err := v.Float64()
				if err != nil {
					return invalidToolArguments()
				}
				number = parsed
			default:
				return invalidToolArguments()
			}
			if math.IsNaN(number) || math.IsInf(number, 0) || (rule["type"] == "integer" && math.Trunc(number) != number) {
				return invalidToolArguments()
			}
		default:
			return apperr.DependencyUnavailable.WithDetail("工具参数规范包含不支持的类型。")
		}
	}
	return nil
}

func invalidToolArguments() error {
	return apperr.Validation(apperr.FieldError{Field: "arguments", Code: "INVALID_TOOL_ARGUMENTS", Message: "工具参数缺失或与注册的格式不符。"})
}

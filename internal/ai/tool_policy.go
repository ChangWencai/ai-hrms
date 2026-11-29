package ai

import (
	"context"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// AISettingsReader provides live tenant settings. The IAM service implements it.
type AISettingsReader interface {
	GetAISettings(context.Context) (iam.AISettingsView, error)
}

func (s *Service) toolPolicy(ctx context.Context) (iam.AISettingsView, error) {
	if s.aiSettings == nil {
		return iam.AISettingsView{}, nil
	}
	settings, err := s.aiSettings.GetAISettings(ctx)
	if err != nil {
		return iam.AISettingsView{}, apperr.DependencyUnavailable.WithDetail("无法读取当前 AI 工具策略。")
	}
	return settings, nil
}

// Flags narrow existing authorization. An explicit false wins, including when
// old and new UI keys coexist. Missing flags retain the existing defaults.
func toolEnabled(features map[string]bool, spec ToolSpec) bool {
	disabled := func(key string) bool {
		enabled, set := features[key]
		return set && !enabled
	}
	if disabled(spec.Code) || (spec.RiskLevel == RiskL3 && disabled("write_tools")) {
		return false
	}
	switch spec.Code {
	case ToolKnowledgeSearch:
		return !disabled("policy_qa") && !disabled("knowledgeQa")
	case ToolLeaveBalance:
		return !disabled("business_query") && !disabled("leaveAssistant")
	case ToolLeavePreview, ToolLeaveSubmit:
		return !disabled("leave_draft") && !disabled("leaveAssistant")
	default:
		return !disabled("business_query") || spec.RiskLevel == RiskL3
	}
}

func withToolPolicyVersion(ctx context.Context, version string) context.Context {
	actor, err := tenant.FromContext(ctx)
	if err != nil || version == "" {
		return ctx
	}
	actor.PolicyVersion = version
	return tenant.WithContext(ctx, actor)
}

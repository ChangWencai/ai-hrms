package ai

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// GuardrailEvent records a policy decision taken while executing a run.
type GuardrailEvent struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentRunID            *uint64   `gorm:"column:agent_run_id"`
	EventType             string    `gorm:"column:event_type;size:48;not null"`
	PolicyCode            string    `gorm:"column:policy_code;size:64;not null"`
	Decision              string    `gorm:"column:decision;size:24;not null"`
	SafeSummaryCiphertext []byte    `gorm:"column:safe_summary_ciphertext;type:varbinary(4096)"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (GuardrailEvent) TableName() string { return "ai_guardrail_events" }

// recordGuardrail stores a blocked tool call. Failures are logged only: policy
// enforcement already happened, so audit recording must not fail the run.
func (s *Service) recordGuardrail(ctx context.Context, tenantID, runID uint64, toolCode, reason string) {
	id, err := s.store.NewID()
	if err != nil {
		return
	}
	record := GuardrailEvent{
		TenantID: tenantID, ID: id, AgentRunID: &runID,
		EventType: "tool.denied", PolicyCode: toolCode, Decision: "blocked",
	}
	if sealed, sealErr := s.cipher.EncryptString(reason); sealErr == nil {
		record.SafeSummaryCiphertext = sealed
	}
	if err := s.store.DB().WithContext(ctx).Create(&record).Error; err != nil {
		s.log.Warn("could not record guardrail event", "runId", runID, "error", err.Error())
	}
}

// GuardrailEventView is the API projection of a guardrail decision.
type GuardrailEventView struct {
	EventID    string    `json:"eventId"`
	RunID      *string   `json:"runId,omitempty"`
	EventType  string    `json:"eventType"`
	PolicyCode string    `json:"policyCode"`
	Decision   string    `json:"decision"`
	Summary    string    `json:"summary,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// ListGuardrailEvents returns the tenant's recent guardrail decisions.
func (s *Service) ListGuardrailEvents(ctx context.Context, limit int) ([]GuardrailEventView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var records []GuardrailEvent
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", actor.TenantID).
		Order("created_at DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, apperr.Internal
	}
	views := make([]GuardrailEventView, 0, len(records))
	for _, record := range records {
		view := GuardrailEventView{
			EventID: ids.Encode(ids.Message, record.ID), EventType: record.EventType,
			PolicyCode: record.PolicyCode, Decision: record.Decision, CreatedAt: record.CreatedAt,
		}
		if record.AgentRunID != nil {
			encoded := ids.Encode(ids.Run, *record.AgentRunID)
			view.RunID = &encoded
		}
		if len(record.SafeSummaryCiphertext) > 0 {
			if summary, decryptErr := s.cipher.DecryptString(record.SafeSummaryCiphertext); decryptErr == nil {
				view.Summary = summary
			}
		}
		views = append(views, view)
	}
	return views, nil
}

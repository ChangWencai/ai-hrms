package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

func sha256Sum(content []byte) []byte {
	digest := sha256.Sum256(content)
	return digest[:]
}

// MemoryView is the API projection of one memory item.
type MemoryView struct {
	MemoryID    string     `json:"memoryId"`
	MemoryType  string     `json:"memoryType"`
	Content     string     `json:"content"`
	Status      string     `json:"status"`
	ConsentedAt *time.Time `json:"consentedAt,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// CreateMemoryInput stores one consented preference.
type CreateMemoryInput struct {
	MemoryType          string
	Content             string
	RetentionPolicyCode string
}

// ListMemory lists the caller's memory items.
func (s *Service) ListMemory(ctx context.Context) ([]MemoryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Memories(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]MemoryView, 0, len(items))
	for _, item := range items {
		content, decryptErr := s.cipher.DecryptString(item.ContentCiphertext)
		if decryptErr != nil {
			content = ""
		}
		result = append(result, MemoryView{
			MemoryID:    ids.Encode(ids.Memory, item.ID),
			MemoryType:  item.MemoryType,
			Content:     content,
			Status:      item.Status,
			ConsentedAt: item.UserConsentedAt,
			ExpiresAt:   item.ExpiresAt,
			CreatedAt:   item.CreatedAt,
		})
	}
	return result, nil
}

// CreateMemory stores a consented preference explicitly provided by the user.
func (s *Service) CreateMemory(ctx context.Context, input CreateMemoryInput) (MemoryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return MemoryView{}, err
	}
	content := strings.TrimSpace(input.Content)
	if content == "" || len([]rune(content)) > 500 {
		return MemoryView{}, apperr.Validation(apperr.FieldError{Field: "content", Code: "INVALID_CONTENT", Message: "记忆内容不能为空且不超过 500 个字符。"})
	}
	memoryType := strings.TrimSpace(input.MemoryType)
	if memoryType == "" {
		memoryType = "preference"
	}
	switch memoryType {
	case "preference", "working_style", "language":
	default:
		return MemoryView{}, apperr.Validation(apperr.FieldError{Field: "memoryType", Code: "INVALID_TYPE", Message: "记忆类型仅支持 preference、working_style 或 language。"})
	}
	retention := strings.TrimSpace(input.RetentionPolicyCode)
	if retention == "" {
		retention = "default_180d"
	}
	sealed, err := s.cipher.EncryptString(content)
	if err != nil {
		return MemoryView{}, apperr.Internal
	}
	contentHash := sha256Sum([]byte(content))
	now := s.now().UTC()
	policyVersion := "1"
	member := actor.MembershipID
	memoryID, err := s.store.NewID()
	if err != nil {
		return MemoryView{}, apperr.Internal
	}
	record := MemoryItem{
		TenantID:             actor.TenantID,
		ID:                   memoryID,
		MemoryScope:          "member",
		MemoryType:           memoryType,
		Sensitivity:          "internal",
		SubjectMembershipID:  &member,
		ContentCiphertext:    sealed,
		ContentHash:          contentHash,
		RetentionPolicyCode:  retention,
		UserConsentedAt:      &now,
		ConsentPolicyVersion: &policyVersion,
		Status:               "active",
	}
	if err := s.store.CreateMemory(nil, record); err != nil {
		return MemoryView{}, apperr.From(err)
	}
	return MemoryView{
		MemoryID:    ids.Encode(ids.Memory, memoryID),
		MemoryType:  memoryType,
		Content:     content,
		Status:      record.Status,
		ConsentedAt: record.UserConsentedAt,
		CreatedAt:   now,
	}, nil
}

// UpdateMemory replaces the content of one memory item.
func (s *Service) UpdateMemory(ctx context.Context, memoryID uint64, content *string) (MemoryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return MemoryView{}, err
	}
	record, err := s.store.MemoryByID(ctx, actor.TenantID, memoryID)
	if err != nil {
		return MemoryView{}, apperr.From(err)
	}
	if record.SubjectMembershipID == nil || *record.SubjectMembershipID != actor.MembershipID {
		return MemoryView{}, apperr.NotFound
	}
	updates := map[string]any{}
	contentText := ""
	if content != nil {
		contentText = strings.TrimSpace(*content)
		if contentText == "" || len([]rune(contentText)) > 500 {
			return MemoryView{}, apperr.Validation(apperr.FieldError{Field: "content", Code: "INVALID_CONTENT", Message: "记忆内容不能为空且不超过 500 个字符。"})
		}
		sealed, cipherErr := s.cipher.EncryptString(contentText)
		if cipherErr != nil {
			return MemoryView{}, apperr.Internal
		}
		updates["content_ciphertext"] = sealed
		updates["content_hash"] = sha256Sum([]byte(contentText))
	}
	if len(updates) > 0 {
		if err := s.store.UpdateMemory(nil, actor.TenantID, memoryID, updates); err != nil {
			return MemoryView{}, apperr.From(err)
		}
	}
	if contentText == "" {
		if decrypted, decryptErr := s.cipher.DecryptString(record.ContentCiphertext); decryptErr == nil {
			contentText = decrypted
		}
	}
	return MemoryView{
		MemoryID:    ids.Encode(ids.Memory, memoryID),
		MemoryType:  record.MemoryType,
		Content:     contentText,
		Status:      record.Status,
		ConsentedAt: record.UserConsentedAt,
		ExpiresAt:   record.ExpiresAt,
		CreatedAt:   record.CreatedAt,
	}, nil
}

// DeleteMemory withdraws one memory item.
func (s *Service) DeleteMemory(ctx context.Context, memoryID uint64) error {
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	record, err := s.store.MemoryByID(ctx, actor.TenantID, memoryID)
	if err != nil {
		return apperr.From(err)
	}
	if record.SubjectMembershipID == nil || *record.SubjectMembershipID != actor.MembershipID {
		return apperr.NotFound
	}
	if err := s.store.UpdateMemory(nil, actor.TenantID, memoryID, map[string]any{"status": "withdrawn"}); err != nil {
		return apperr.From(err)
	}
	return nil
}

// EventPayload decrypts and returns a run event payload for SSE delivery.
func (s *Service) EventPayload(event RunEvent) (string, error) {
	payload, err := s.cipher.Decrypt(event.PayloadCiphertext)
	if err != nil {
		return "", apperr.Internal
	}
	if !json.Valid(payload) {
		return "", apperr.Internal
	}
	return string(payload), nil
}

// RunEvents lists events after a sequence number for the owning member.
func (s *Service) RunEvents(ctx context.Context, runID, after uint64) ([]RunEvent, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	run, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if run.InitiatingMembershipID != actor.MembershipID {
		return nil, apperr.NotFound
	}
	events, err := s.store.RunEvents(ctx, actor.TenantID, runID, after, 200)
	if err != nil {
		return nil, apperr.From(err)
	}
	return events, nil
}

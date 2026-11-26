package ai

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Feedback is one user rating of an assistant answer.
type Feedback struct {
	TenantID                uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                      uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ConversationID          uint64    `gorm:"column:conversation_id;not null"`
	MessageID               *uint64   `gorm:"column:message_id"`
	SubmittedByMembershipID uint64    `gorm:"column:submitted_by_membership_id;not null"`
	Rating                  *int16    `gorm:"column:rating"`
	FeedbackCiphertext      []byte    `gorm:"column:feedback_ciphertext;type:varbinary(4096)"`
	CreatedAt               time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Feedback) TableName() string { return "ai_feedback" }

// SubmitFeedbackInput rates one assistant answer.
type SubmitFeedbackInput struct {
	ConversationID uint64
	MessageID      uint64
	Rating         int16
	Comment        string
}

// FeedbackView is the API projection of a feedback record.
type FeedbackView struct {
	FeedbackID     string    `json:"feedbackId"`
	ConversationID string    `json:"conversationId"`
	MessageID      *string   `json:"messageId,omitempty"`
	Rating         int16     `json:"rating"`
	Comment        string    `json:"comment,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}

// SubmitFeedback records the caller's rating for an answer. Ratings are limited to
// -1 / 0 / 1 and comments are stored encrypted.
func (s *Service) SubmitFeedback(ctx context.Context, input SubmitFeedbackInput) (FeedbackView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return FeedbackView{}, err
	}
	if input.Rating < -1 || input.Rating > 1 {
		return FeedbackView{}, apperr.Validation(apperr.FieldError{Field: "rating", Code: "OUT_OF_RANGE", Message: "评分仅支持 -1、0 或 1。"})
	}
	conversation, err := s.store.ConversationByID(ctx, actor.TenantID, input.ConversationID)
	if err != nil {
		return FeedbackView{}, apperr.From(err)
	}
	if conversation.OwnerMembershipID != actor.MembershipID {
		return FeedbackView{}, apperr.NotFound
	}
	var messageID *uint64
	if input.MessageID != 0 {
		messageID = &input.MessageID
	}
	feedbackID, err := s.store.NewID()
	if err != nil {
		return FeedbackView{}, apperr.Internal
	}
	record := Feedback{
		TenantID: actor.TenantID, ID: feedbackID, ConversationID: conversation.ID, MessageID: messageID,
		SubmittedByMembershipID: actor.MembershipID, Rating: &input.Rating,
	}
	if trimmed := strings.TrimSpace(input.Comment); trimmed != "" {
		sealed, sealErr := s.cipher.EncryptString(trimmed)
		if sealErr != nil {
			return FeedbackView{}, apperr.Internal
		}
		record.FeedbackCiphertext = sealed
	}
	if err := s.store.DB().WithContext(ctx).Create(&record).Error; err != nil {
		return FeedbackView{}, apperr.Internal
	}
	view := FeedbackView{
		FeedbackID: ids.Encode(ids.Message, record.ID), ConversationID: ids.Encode(ids.Conversation, record.ConversationID),
		Rating: input.Rating, Comment: strings.TrimSpace(input.Comment), CreatedAt: record.CreatedAt,
	}
	if record.MessageID != nil {
		encoded := ids.Encode(ids.Message, *record.MessageID)
		view.MessageID = &encoded
	}
	return view, nil
}

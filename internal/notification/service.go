package notification

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// WorkflowInitiator resolves the membership that started a workflow instance.
type WorkflowInitiator interface {
	InstanceInitiator(ctx context.Context, tenantID, instanceID uint64) (uint64, bool)
}

// Options configures the notification service.
type Options struct {
	Store    *Store
	Cipher   *secrets.Cipher
	Workflow WorkflowInitiator
	Audit    *audit.Store
	Log      *slog.Logger
}

// Service implements the notification inbox.
type Service struct {
	store    *Store
	cipher   *secrets.Cipher
	workflow WorkflowInitiator
	audit    *audit.Store
	log      *slog.Logger
	now      func() time.Time
}

// NewService builds the notification service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("notification store is required")
	case options.Cipher == nil:
		return nil, errors.New("notification cipher is required")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: options.Store, cipher: options.Cipher, workflow: options.Workflow, audit: options.Audit, log: logger, now: time.Now}, nil
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

// View is the API projection of one notification.
type View struct {
	NotificationID  string     `json:"notificationId"`
	TemplateCode    *string    `json:"templateCode,omitempty"`
	Title           string     `json:"title"`
	Body            string     `json:"body"`
	Status          string     `json:"status"`
	BusinessRefType *string    `json:"businessRefType,omitempty"`
	BusinessRefID   *string    `json:"businessRefId,omitempty"`
	DeepLink        *string    `json:"deepLink,omitempty"`
	ReadAt          *time.Time `json:"readAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// NotifyInput creates one in-app notification.
type NotifyInput struct {
	RecipientMembershipID uint64
	TemplateCode          string
	Title                 string
	Body                  string
	BusinessRefType       string
	BusinessRefID         *uint64
	DeepLink              string
}

// Notify stores a notification and marks it delivered to the in-app inbox.
func (s *Service) Notify(ctx context.Context, tx *gorm.DB, tenantID uint64, input NotifyInput) error {
	if input.RecipientMembershipID == 0 {
		return nil
	}
	// 尊重租户的通知开关:被关闭的分类不再投递(缺失行视为启用)。
	enabled, enabledErr := s.categoryEnabled(ctx, tx, tenantID, input.TemplateCode)
	if enabledErr != nil {
		return apperr.From(enabledErr)
	}
	if !enabled {
		return nil
	}
	title := strings.TrimSpace(input.Title)
	body := strings.TrimSpace(input.Body)
	if title == "" {
		return apperr.Validation(apperr.FieldError{Field: "title", Code: "REQUIRED", Message: "通知标题不能为空。"})
	}
	sealedTitle, err := s.cipher.EncryptString(title)
	if err != nil {
		return apperr.Internal
	}
	var sealedBody []byte
	if body != "" {
		sealedBody, err = s.cipher.EncryptString(body)
		if err != nil {
			return apperr.Internal
		}
	}
	id, err := s.store.NewID()
	if err != nil {
		return apperr.Internal
	}
	now := s.now().UTC()
	template := input.TemplateCode
	if template == "" {
		template = "custom"
	}
	var refType *string
	if input.BusinessRefType != "" {
		value := input.BusinessRefType
		refType = &value
	}
	record := Notification{
		TenantID:              tenantID,
		ID:                    id,
		RecipientMembershipID: input.RecipientMembershipID,
		ChannelCode:           ChannelInApp,
		TemplateCode:          &template,
		TitleCiphertext:       sealedTitle,
		BodyCiphertext:        sealedBody,
		BusinessRefType:       refType,
		BusinessRefID:         input.BusinessRefID,
		Status:                StatusSent,
		SentAt:                &now,
	}
	return s.store.Create(tx, record)
}

// ListInput filters the caller's inbox.
type ListInput struct {
	UnreadOnly bool
	Status     string
	Limit      int
}

// ListResult is the inbox page plus the unread badge count.
type ListResult struct {
	Items       []View `json:"items"`
	UnreadCount int64  `json:"unreadCount"`
}

// List returns the caller's notifications.
func (s *Service) List(ctx context.Context, input ListInput) (ListResult, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ListResult{}, err
	}
	records, err := s.store.List(ctx, actor.TenantID, actor.MembershipID, input.UnreadOnly, input.Status, input.Limit)
	if err != nil {
		return ListResult{}, apperr.From(err)
	}
	unread, err := s.store.UnreadCount(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return ListResult{}, apperr.From(err)
	}
	items := make([]View, 0, len(records))
	for _, record := range records {
		items = append(items, s.view(record))
	}
	return ListResult{Items: items, UnreadCount: unread}, nil
}

func (s *Service) view(record Notification) View {
	view := View{
		NotificationID:  ids.Encode(ids.Notification, record.ID),
		TemplateCode:    record.TemplateCode,
		BusinessRefType: record.BusinessRefType,
		Status:          record.Status,
		ReadAt:          record.ReadAt,
		CreatedAt:       record.CreatedAt,
	}
	if len(record.TitleCiphertext) > 0 {
		if title, err := s.cipher.DecryptString(record.TitleCiphertext); err == nil {
			view.Title = title
		}
	}
	if len(record.BodyCiphertext) > 0 {
		if body, err := s.cipher.DecryptString(record.BodyCiphertext); err == nil {
			view.Body = body
		}
	}
	if record.BusinessRefID != nil {
		encoded := ids.Encode(ids.Reference, *record.BusinessRefID)
		view.BusinessRefID = &encoded
		if record.BusinessRefType != nil {
			view.DeepLink = deepLink(*record.BusinessRefType, *record.BusinessRefID)
		}
	}
	return view
}

// deepLink maps a business reference to the front-end route.
func deepLink(refType string, refID uint64) *string {
	var path string
	switch refType {
	case "workflow_task":
		path = "/workflow/tasks/" + ids.Encode(ids.WorkflowTask, refID)
	case "workflow_instance":
		path = "/workflow/instances/" + ids.Encode(ids.WorkflowInst, refID)
	default:
		return nil
	}
	return &path
}

// MarkRead marks one notification read for its owner.
func (s *Service) MarkRead(ctx context.Context, notificationID uint64) (View, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return View{}, err
	}
	record, err := s.store.ByID(ctx, actor.TenantID, notificationID)
	if err != nil {
		return View{}, apperr.From(err)
	}
	if record.RecipientMembershipID != actor.MembershipID {
		return View{}, apperr.NotFound
	}
	now := s.now().UTC()
	if _, err := s.store.MarkRead(nil, actor.TenantID, notificationID, actor.MembershipID, now); err != nil {
		return View{}, apperr.From(err)
	}
	updated, err := s.store.ByID(ctx, actor.TenantID, notificationID)
	if err != nil {
		return View{}, apperr.From(err)
	}
	return s.view(updated), nil
}

// MarkAllReadResult reports how many notifications turned read.
type MarkAllReadResult struct {
	Updated int64 `json:"updated"`
}

// MarkAllRead marks the caller's whole inbox read.
func (s *Service) MarkAllRead(ctx context.Context) (MarkAllReadResult, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return MarkAllReadResult{}, err
	}
	updated, err := s.store.MarkAllRead(nil, actor.TenantID, actor.MembershipID, s.now().UTC())
	if err != nil {
		return MarkAllReadResult{}, apperr.From(err)
	}
	return MarkAllReadResult{Updated: updated}, nil
}

package integration

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// EventRow is one outbox row read for delivery.
type EventRow struct {
	ID            uint64    `gorm:"column:id"`
	EventID       []byte    `gorm:"column:event_id"`
	EventType     string    `gorm:"column:event_type"`
	EventVersion  uint16    `gorm:"column:event_version"`
	AggregateType string    `gorm:"column:aggregate_type"`
	AggregateID   uint64    `gorm:"column:aggregate_id"`
	PayloadJSON   []byte    `gorm:"column:payload_json"`
	OccurredAt    time.Time `gorm:"column:occurred_at"`
	PublishedAt   time.Time `gorm:"column:published_at"`
}

// Options builds a Service.
type Options struct {
	Store          *Store
	Cipher         *secrets.Cipher
	Audit          *audit.Store
	Client         *http.Client
	AllowedOrigins []string
	Now            func() time.Time
	Log            *slog.Logger
}

// Service implements outbound webhook subscriptions.
type Service struct {
	store   *Store
	cipher  *secrets.Cipher
	audit   *audit.Store
	client  *http.Client
	now     func() time.Time
	log     *slog.Logger
	origins map[string]struct{}
}

// NewService builds the integration service.
func NewService(options Options) (*Service, error) {
	if options.Store == nil {
		return nil, errors.New("integration service requires a store")
	}
	now := options.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	client := options.Client
	var origins map[string]struct{}
	if client == nil {
		var err error
		origins, err = webhookOrigins(options.AllowedOrigins)
		if err != nil {
			return nil, err
		}
		client = safeWebhookClient()
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: options.Store, cipher: options.Cipher, audit: options.Audit, client: client, now: now, log: logger, origins: origins}, nil
}

// SubscriptionView is the API projection.
type SubscriptionView struct {
	SubscriptionID  string   `json:"subscriptionId"`
	Name            string   `json:"name"`
	TargetURL       string   `json:"targetUrl"`
	EventTypes      []string `json:"eventTypes"`
	Status          string   `json:"status"`
	LastStatus      string   `json:"lastStatus,omitempty"`
	LastError       string   `json:"lastError,omitempty"`
	LastDeliveredAt string   `json:"lastDeliveredAt,omitempty"`
	Version         uint64   `json:"version"`
	CreatedAt       string   `json:"createdAt"`
}

// CreateInput is the create/update payload.
type CreateInput struct {
	Name       string   `json:"name"`
	TargetURL  string   `json:"targetUrl"`
	Secret     string   `json:"secret"`
	EventTypes []string `json:"eventTypes"`
}

// Create registers a new subscription.
func (s *Service) Create(ctx context.Context, input CreateInput) (SubscriptionView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return SubscriptionView{}, apperr.From(err)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "REQUIRED", Message: "订阅名称不能为空。"})
	}
	target, err := validateTargetURL(input.TargetURL)
	if err != nil {
		return SubscriptionView{}, err
	}
	if s.origins != nil && !allowTarget(target, s.origins) {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "targetUrl", Code: "TARGET_NOT_ALLOWED", Message: "回调地址必须使用管理员允许的 HTTPS 来源。"})
	}
	secret := strings.TrimSpace(input.Secret)
	if s.origins != nil && secret == "" {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "secret", Code: "REQUIRED", Message: "必须提供 Webhook 签名密钥。"})
	}
	eventTypes := normalizeEventTypes(input.EventTypes)
	if len(eventTypes) == 0 {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "eventTypes", Code: "REQUIRED", Message: "至少订阅一个事件类型。"})
	}
	payload, marshalErr := json.Marshal(eventTypes)
	if marshalErr != nil {
		return SubscriptionView{}, apperr.Internal
	}
	id, idErr := s.store.NextID()
	if idErr != nil {
		return SubscriptionView{}, apperr.Internal
	}
	record := Subscription{
		TenantID: actor.TenantID, ID: id, Name: name, TargetURL: target,
		EventTypesJSON: payload, Status: StatusActive, Version: 1,
	}
	if secret != "" {
		if s.cipher == nil {
			return SubscriptionView{}, apperr.Internal.WithDetail("未配置加密组件，无法保存签名密钥。")
		}
		encrypted, encryptErr := s.cipher.Encrypt([]byte(secret))
		if encryptErr != nil {
			return SubscriptionView{}, apperr.Internal
		}
		record.SecretCiphertext = encrypted
	}
	if createErr := s.store.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.store.Create(tx, record); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, "integration.webhook.create", id)
	}); createErr != nil {
		return SubscriptionView{}, apperr.From(createErr)
	}
	// Create 时 record 未回读,用同一时钟补齐时间字段,避免响应出现零值时间。
	if record.CreatedAt.IsZero() {
		record.CreatedAt = s.now()
	}
	record.UpdatedAt = record.CreatedAt
	return s.view(record), nil
}

// List returns a tenant's subscriptions.
func (s *Service) List(ctx context.Context) ([]SubscriptionView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, apperr.From(err)
	}
	records, err := s.store.ListByTenant(ctx, actor.TenantID)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]SubscriptionView, 0, len(records))
	for _, record := range records {
		views = append(views, s.view(record))
	}
	return views, nil
}

// Delete removes a subscription.
func (s *Service) Delete(ctx context.Context, rawID string) error {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return apperr.From(err)
	}
	id, decodeErr := ids.Decode(ids.Webhook, rawID)
	if decodeErr != nil {
		return apperr.NotFound
	}
	if deleteErr := s.store.Delete(ctx, actor.TenantID, id); deleteErr != nil {
		return apperr.From(deleteErr)
	}
	return nil
}

// Dispatch delivers pending outbox events to active subscriptions of a tenant.
//
// 单次尝试语义:失败只记录 last_status 与 last_error 并保留游标不变,
// 下一轮调度会重试同一批事件(至多 limit 条),不做指数退避。
func (s *Service) Dispatch(ctx context.Context, tenantID uint64) (int, error) {
	subscriptions, err := s.store.ActiveByTenant(ctx, tenantID)
	if err != nil {
		return 0, apperr.From(err)
	}
	delivered := 0
	for _, subscription := range subscriptions {
		delivered += s.dispatchOne(ctx, tenantID, subscription)
	}
	return delivered, nil
}

// RunDispatcher is owned by the worker. For a given subscription it never
// sends the next event until the previous delivery's checkpoint is persisted.
func (s *Service) RunDispatcher(ctx context.Context, interval time.Duration) {
	if len(s.origins) == 0 {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var tenantID, id uint64
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rows, err := s.store.activeBatch(ctx, tenantID, id, 25)
			if err != nil {
				s.log.WarnContext(ctx, "could not read active webhook subscriptions")
				continue
			}
			for _, subscription := range rows {
				if ctx.Err() != nil {
					return
				}
				// Limit the time one unhealthy destination can take from others.
				sendCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
				s.dispatchOne(sendCtx, subscription.TenantID, subscription)
				cancel()
				tenantID, id = subscription.TenantID, subscription.ID
			}
			if len(rows) < 25 {
				tenantID, id = 0, 0
			}
		}
	}
}

func (s *Service) dispatchOne(ctx context.Context, tenantID uint64, subscription Subscription) int {
	eventTypes := decodeEventTypes(subscription.EventTypesJSON)
	rows, err := s.store.RecentEvents(ctx, tenantID, subscription, 50)
	if err != nil {
		return 0
	}
	count := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		if !matchesEventType(eventTypes, row.EventType) {
			if err := s.store.Advance(ctx, tenantID, subscription.ID, row); err != nil {
				return count
			}
			continue
		}
		event := Event{
			EventID:   hex.EncodeToString(row.EventID),
			EventType: row.EventType, EventVersion: int(row.EventVersion),
			AggregateType: row.AggregateType,
			AggregateID:   fmt.Sprintf("%d", row.AggregateID),
			OccurredAt:    row.OccurredAt.UTC().Format(time.RFC3339),
			Payload:       string(row.PayloadJSON),
		}
		status, detail := s.deliver(ctx, subscription, event)
		var nextCursor *EventRow
		if status == DeliverySucceeded {
			nextCursor = &row
		}
		if markErr := s.store.MarkDelivery(ctx, tenantID, subscription.ID, nextCursor, status, detail); markErr != nil {
			s.log.WarnContext(ctx, "webhook delivery could not be recorded", "subscription", subscription.ID)
			return count
		}
		if status != DeliverySucceeded {
			// 失败时停在当前事件,保留游标以便下一轮重试。
			return count
		}
		count++
	}
	return count
}

func (s *Service) deliver(ctx context.Context, subscription Subscription, event Event) (string, string) {
	if s.origins != nil && !allowTarget(subscription.TargetURL, s.origins) {
		return DeliveryFailed, "webhook target is not on the approved HTTPS origin list"
	}
	if s.origins != nil && len(subscription.SecretCiphertext) == 0 {
		return DeliveryFailed, "webhook signing key is required"
	}
	body, err := json.Marshal(event)
	if err != nil {
		return DeliveryFailed, "payload could not be encoded"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, subscription.TargetURL, bytes.NewReader(body))
	if err != nil {
		return DeliveryFailed, "target url is invalid"
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Webhook-Event", event.EventType)
	request.Header.Set("X-Webhook-Id", event.EventID)
	if len(subscription.SecretCiphertext) > 0 {
		if s.cipher == nil {
			return DeliveryFailed, "webhook signing key is unavailable"
		}
		secret, decryptErr := s.cipher.Decrypt(subscription.SecretCiphertext)
		if decryptErr != nil {
			return DeliveryFailed, "webhook signing key is unavailable"
		}
		mac := hmac.New(sha256.New, secret)
		mac.Write(body)
		request.Header.Set("X-Webhook-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	response, err := s.client.Do(request)
	if err != nil {
		return DeliveryFailed, "could not contact webhook target"
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return DeliveryFailed, truncate(fmt.Sprintf("目标返回 HTTP %d", response.StatusCode))
	}
	return DeliverySucceeded, ""
}

func (s *Service) view(record Subscription) SubscriptionView {
	view := SubscriptionView{
		SubscriptionID: ids.Encode(ids.Webhook, record.ID),
		Name:           record.Name, TargetURL: record.TargetURL,
		EventTypes: decodeEventTypes(record.EventTypesJSON),
		Status:     record.Status, Version: record.Version,
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339),
	}
	if record.LastStatus != nil {
		view.LastStatus = *record.LastStatus
	}
	if record.LastError != nil {
		view.LastError = *record.LastError
	}
	if record.LastDeliveredAt != nil {
		view.LastDeliveredAt = record.LastDeliveredAt.UTC().Format(time.RFC3339)
	}
	return view
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, action string, id uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{
		ActionCode: action, ResourceType: "webhook_subscription", ResourceID: id,
	})
}

func validateTargetURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", apperr.Validation(apperr.FieldError{Field: "targetUrl", Code: "INVALID_URL", Message: "回调地址必须是完整的 http(s) URL。"})
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", apperr.Validation(apperr.FieldError{Field: "targetUrl", Code: "INVALID_SCHEME", Message: "回调地址只支持 http 或 https。"})
	}
	return trimmed, nil
}

func normalizeEventTypes(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		result = append(result, trimmed)
	}
	return result
}

func decodeEventTypes(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return []string{}
	}
	return values
}

func matchesEventType(patterns []string, eventType string) bool {
	for _, pattern := range patterns {
		if pattern == "*" || pattern == eventType {
			return true
		}
		if strings.HasSuffix(pattern, ".*") && strings.HasPrefix(eventType, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}

func truncate(value string) string {
	if len(value) > 500 {
		return value[:500]
	}
	return value
}

package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/notification"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// Options configures the billing service.
type Options struct {
	Store *Store
	Audit *audit.Store
	Now   func() time.Time
}

// Service implements plan and subscription management.
type Service struct {
	store    *Store
	audit    *audit.Store
	now      func() time.Time
	owners   OwnerSource
	notifier Notifier
	logger   *slog.Logger
}

// NewService validates and builds the service.
func NewService(options Options) (*Service, error) {
	if options.Store == nil {
		return nil, apperr.Internal.WithDetail("billing store is required")
	}
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{store: options.Store, audit: options.Audit, now: options.Now}, nil
}

// PlanView is the API projection of one plan.
type PlanView struct {
	PlanID            string  `json:"planId"`
	PlanCode          string  `json:"planCode"`
	Name              string  `json:"name"`
	Description       string  `json:"description,omitempty"`
	MonthlyPriceCents uint64  `json:"monthlyPriceCents"`
	Currency          string  `json:"currency"`
	SeatQuota         *uint32 `json:"seatQuota,omitempty"`
	AIRunsPerMonth    *uint64 `json:"aiRunsPerMonth,omitempty"`
	AITokenQuota      *uint64 `json:"aiTokenQuota,omitempty"`
	Status            string  `json:"status"`
}

// SubscriptionView is the API projection of one subscription.
type SubscriptionView struct {
	SubscriptionID string  `json:"subscriptionId"`
	TenantID       string  `json:"tenantId"`
	PlanID         string  `json:"planId"`
	PlanCode       string  `json:"planCode,omitempty"`
	PlanName       string  `json:"planName,omitempty"`
	SeatQuota      *uint32 `json:"seatQuota,omitempty"`
	AIRunsPerMonth *uint64 `json:"aiRunsPerMonth,omitempty"`
	AITokenQuota   *uint64 `json:"aiTokenQuota,omitempty"`
	Status         string  `json:"status"`
	StartsOn       string  `json:"startsOn"`
	EndsOn         *string `json:"endsOn,omitempty"`
	BillingPeriod  string  `json:"billingPeriod"`
	RenewalMode    string  `json:"renewalMode"`
	// ExpiringSoon 表示订阅在提醒窗口内到期;DaysUntilExpiry 为剩余天数。
	ExpiringSoon    bool      `json:"expiringSoon"`
	DaysUntilExpiry *int      `json:"daysUntilExpiry,omitempty"`
	AllowedActions  []string  `json:"allowedActions"`
	CreatedAt       time.Time `json:"createdAt"`
}

// CreatePlanInput creates one plan.
type CreatePlanInput struct {
	Code              string
	Name              string
	Description       string
	MonthlyPriceCents uint64
	Currency          string
	SeatQuota         uint32
	AIRunsPerMonth    uint64
	AITokenQuota      uint64
}

// planFeatures is the payload stored in features_json.
type planFeatures struct {
	Description string `json:"description,omitempty"`
}

// CreatePlan creates a platform pricing plan.
func (s *Service) CreatePlan(ctx context.Context, input CreatePlanInput) (PlanView, error) {
	code := strings.TrimSpace(input.Code)
	if code == "" || len(code) > 64 {
		return PlanView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "套餐编码不能为空且不超过 64 个字符。"})
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len([]rune(name)) > 128 {
		return PlanView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "套餐名称不能为空且不超过 128 个字符。"})
	}
	if _, err := s.store.PlanByCode(ctx, code); err == nil {
		return PlanView{}, apperr.InvalidState.WithDetail("套餐编码已存在。")
	} else if !errors.Is(err, apperr.NotFound) {
		return PlanView{}, apperr.From(err)
	}
	id, err := s.store.NewID()
	if err != nil {
		return PlanView{}, apperr.Internal
	}
	currency := strings.TrimSpace(input.Currency)
	if currency == "" {
		currency = "CNY"
	}
	limits := PlanLimits{MonthlyPriceCents: input.MonthlyPriceCents, Currency: currency}
	if input.SeatQuota > 0 {
		limits.MaxEmployees = &input.SeatQuota
	}
	if input.AIRunsPerMonth > 0 {
		limits.AIRunsPerMonth = &input.AIRunsPerMonth
	}
	if input.AITokenQuota > 0 {
		limits.AITokenQuota = &input.AITokenQuota
	}
	limitsJSON, marshalErr := json.Marshal(limits)
	if marshalErr != nil {
		return PlanView{}, apperr.Internal
	}
	featuresJSON, marshalErr := json.Marshal(planFeatures{Description: strings.TrimSpace(input.Description)})
	if marshalErr != nil {
		return PlanView{}, apperr.Internal
	}
	record := Plan{
		ID: id, Code: code, Name: name, Status: PlanActive,
		LimitsJSON: limitsJSON, FeaturesJSON: featuresJSON,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreatePlan(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "billing.plan.create", "saas_plan", id)
	})
	if err != nil {
		return PlanView{}, apperr.From(err)
	}
	return planView(record), nil
}

// UpdatePlanInput patches a plan.
type UpdatePlanInput struct {
	Name              string
	Description       string
	MonthlyPriceCents *uint64
	SeatQuota         *uint32
	AIRunsPerMonth    *uint64
	AITokenQuota      *uint64
	Status            string
}

// UpdatePlan patches one plan.
func (s *Service) UpdatePlan(ctx context.Context, planID uint64, input UpdatePlanInput) (PlanView, error) {
	record, err := s.store.PlanByID(ctx, planID)
	if err != nil {
		return PlanView{}, apperr.From(err)
	}
	updates := map[string]any{}
	if name := strings.TrimSpace(input.Name); name != "" {
		if len([]rune(name)) > 128 {
			return PlanView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "套餐名称不超过 128 个字符。"})
		}
		updates["name"] = name
	}
	limits := decodeLimits(record.LimitsJSON)
	features := decodeFeatures(record.FeaturesJSON)
	limitsChanged := false
	if input.MonthlyPriceCents != nil {
		limits.MonthlyPriceCents = *input.MonthlyPriceCents
		limitsChanged = true
	}
	if input.SeatQuota != nil {
		limits.MaxEmployees = quotaOrUnlimited(*input.SeatQuota)
		limitsChanged = true
	}
	if input.AIRunsPerMonth != nil {
		limits.AIRunsPerMonth = quotaOrUnlimited(*input.AIRunsPerMonth)
		limitsChanged = true
	}
	if input.AITokenQuota != nil {
		limits.AITokenQuota = quotaOrUnlimited(*input.AITokenQuota)
		limitsChanged = true
	}
	if limitsChanged {
		payload, marshalErr := json.Marshal(limits)
		if marshalErr != nil {
			return PlanView{}, apperr.Internal
		}
		updates["limits_json"] = payload
	}
	if description := strings.TrimSpace(input.Description); description != "" {
		features.Description = description
		payload, marshalErr := json.Marshal(features)
		if marshalErr != nil {
			return PlanView{}, apperr.Internal
		}
		updates["features_json"] = payload
	}
	if status := strings.TrimSpace(input.Status); status != "" {
		if status != PlanActive && status != PlanRetired {
			return PlanView{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_STATUS", Message: "套餐状态仅支持 active 或 retired。"})
		}
		updates["status"] = status
	}
	if len(updates) == 0 {
		return PlanView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "NO_CHANGE", Message: "没有需要更新的字段。"})
	}
	if err := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdatePlan(tx, planID, updates); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "billing.plan.update", "saas_plan", planID)
	}); err != nil {
		return PlanView{}, apperr.From(err)
	}
	updated, err := s.store.PlanByID(ctx, planID)
	if err != nil {
		return PlanView{}, apperr.From(err)
	}
	return planView(updated), nil
}

// ListPlans lists plans.
func (s *Service) ListPlans(ctx context.Context, status string) ([]PlanView, error) {
	records, err := s.store.Plans(ctx, status)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]PlanView, 0, len(records))
	for _, record := range records {
		views = append(views, planView(record))
	}
	return views, nil
}

// AssignSubscriptionInput sets a tenant's subscription.
type AssignSubscriptionInput struct {
	PlanID        uint64
	StartsOn      string
	EndsOn        string
	BillingPeriod string
	RenewalMode   string
}

// AssignSubscription replaces the tenant's active subscription while keeping
// the previous period as history.
func (s *Service) AssignSubscription(ctx context.Context, tenantID uint64, input AssignSubscriptionInput) (SubscriptionView, error) {
	if tenantID == 0 {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "tenantId", Code: "REQUIRED", Message: "租户标识不能为空。"})
	}
	plan, err := s.store.PlanByID(ctx, input.PlanID)
	if err != nil {
		return SubscriptionView{}, apperr.From(err)
	}
	if plan.Status != PlanActive {
		return SubscriptionView{}, apperr.InvalidState.WithDetail("已下架的套餐不能用于新订阅。")
	}
	now := s.now().UTC()
	startsAt, err := parseDateOr(input.StartsOn, truncateDate(now))
	if err != nil {
		return SubscriptionView{}, err
	}
	var endsAt *time.Time
	if strings.TrimSpace(input.EndsOn) != "" {
		parsed, parseErr := time.Parse("2006-01-02", strings.TrimSpace(input.EndsOn))
		if parseErr != nil {
			return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "endsOn", Code: "INVALID_DATE", Message: "结束日期需为 YYYY-MM-DD。"})
		}
		if parsed.Before(startsAt) {
			return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "endsOn", Code: "INVALID_PERIOD", Message: "结束日期不能早于开始日期。"})
		}
		endsAt = &parsed
	}
	period := strings.TrimSpace(input.BillingPeriod)
	if period == "" {
		period = PeriodMonthly
	}
	if period != PeriodMonthly && period != PeriodAnnual {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "billingPeriod", Code: "INVALID_PERIOD", Message: "计费周期仅支持 monthly 或 annual。"})
	}
	subscriptionID, err := s.store.NewID()
	if err != nil {
		return SubscriptionView{}, apperr.Internal
	}
	record := Subscription{
		TenantID: tenantID, ID: subscriptionID, PlanID: plan.ID, Status: SubscriptionActive,
		StartsAt: startsAt, EndsAt: endsAt, BillingPeriod: period,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if closeErr := s.closeCurrent(ctx, tx, tenantID, startsAt); closeErr != nil {
			return closeErr
		}
		if createErr := s.store.CreateSubscription(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "billing.subscription.assign", "tenant_subscription", subscriptionID)
	})
	if err != nil {
		return SubscriptionView{}, apperr.From(err)
	}
	return s.subscriptionView(record, plan), nil
}

// RenewInput extends the current subscription.
type RenewInput struct {
	Months        int
	BillingPeriod string
}

// Renew extends the tenant's current subscription by whole months.
func (s *Service) Renew(ctx context.Context, tenantID uint64, input RenewInput) (SubscriptionView, error) {
	months := input.Months
	if months <= 0 {
		months = 12
	}
	if months > 36 {
		return SubscriptionView{}, apperr.Validation(apperr.FieldError{Field: "months", Code: "INVALID_MONTHS", Message: "单次续费不超过 36 个月。"})
	}
	if tenantID == 0 {
		actor, err := tenant.FromContext(ctx)
		if err != nil {
			return SubscriptionView{}, apperr.From(err)
		}
		tenantID = actor.TenantID
	}
	current, err := s.store.CurrentSubscription(ctx, tenantID)
	if err != nil {
		return SubscriptionView{}, apperr.From(err)
	}
	base := truncateDate(s.now().UTC())
	if current.EndsAt != nil && current.EndsAt.After(base) {
		base = truncateDate(*current.EndsAt)
	}
	renewed := base.AddDate(0, months, 0)
	if err := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateSubscription(tx, tenantID, current.ID, map[string]any{
			"ends_at": renewed,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "billing.subscription.renew", "tenant_subscription", current.ID)
	}); err != nil {
		return SubscriptionView{}, apperr.From(err)
	}
	current.EndsAt = &renewed
	plan, planErr := s.store.PlanByID(ctx, current.PlanID)
	if planErr != nil {
		return s.subscriptionView(current, Plan{}), nil
	}
	return s.subscriptionView(current, plan), nil
}

// CurrentSubscription returns the tenant's active subscription.
func (s *Service) CurrentSubscription(ctx context.Context, tenantID uint64) (SubscriptionView, error) {
	if tenantID == 0 {
		actor, err := tenant.FromContext(ctx)
		if err != nil {
			return SubscriptionView{}, apperr.From(err)
		}
		tenantID = actor.TenantID
	}
	current, err := s.store.CurrentSubscription(ctx, tenantID)
	if err != nil {
		return SubscriptionView{}, apperr.From(err)
	}
	plan, planErr := s.store.PlanByID(ctx, current.PlanID)
	if planErr != nil {
		return s.subscriptionView(current, Plan{}), nil
	}
	return s.subscriptionView(current, plan), nil
}

// History lists a tenant's subscription history.
func (s *Service) History(ctx context.Context, tenantID uint64) ([]SubscriptionView, error) {
	if tenantID == 0 {
		actor, err := tenant.FromContext(ctx)
		if err != nil {
			return nil, apperr.From(err)
		}
		tenantID = actor.TenantID
	}
	records, err := s.store.SubscriptionsByTenant(ctx, tenantID)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]SubscriptionView, 0, len(records))
	for _, record := range records {
		plan, planErr := s.store.PlanByID(ctx, record.PlanID)
		if planErr != nil {
			plan = Plan{}
		}
		views = append(views, s.subscriptionView(record, plan))
	}
	return views, nil
}

// closeCurrent closes the tenant's active subscription one day before the new
// period starts, so periods never overlap.
func (s *Service) closeCurrent(ctx context.Context, tx *gorm.DB, tenantID uint64, startsAt time.Time) error {
	current, err := s.store.CurrentSubscriptionTx(tx, tenantID)
	if err != nil {
		if errors.Is(err, apperr.NotFound) {
			return nil
		}
		return err
	}
	closed := startsAt.AddDate(0, 0, -1)
	if !closed.After(current.StartsAt) {
		closed = current.StartsAt
	}
	return s.store.UpdateSubscription(tx, tenantID, current.ID, map[string]any{
		"status": SubscriptionSuperseded, "ends_at": closed,
	})
}

func (s *Service) subscriptionView(record Subscription, plan Plan) SubscriptionView {
	limits := decodeLimits(plan.LimitsJSON)
	view := SubscriptionView{
		SubscriptionID: ids.Encode(ids.Subscription, record.ID),
		TenantID:       formatID(record.TenantID),
		PlanID:         formatID(record.PlanID),
		PlanCode:       plan.Code,
		PlanName:       plan.Name,
		SeatQuota:      positiveQuota(limits.MaxEmployees),
		AIRunsPerMonth: positiveQuota(limits.AIRunsPerMonth),
		AITokenQuota:   positiveQuota(limits.AITokenQuota),
		Status:         record.Status,
		StartsOn:       record.StartsAt.Format("2006-01-02"),
		BillingPeriod:  record.BillingPeriod,
		RenewalMode:    RenewalManual,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	if record.EndsAt != nil {
		endsOn := record.EndsAt.Format("2006-01-02")
		view.EndsOn = &endsOn
		days := int(record.EndsAt.Sub(truncateDate(s.now().UTC())).Hours() / 24)
		view.DaysUntilExpiry = &days
		view.ExpiringSoon = days >= 0 && days <= ExpiryReminderDays
	}
	if record.Status == SubscriptionActive || record.Status == SubscriptionTrial {
		view.AllowedActions = append(view.AllowedActions, "renew")
	}
	return view
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

func planView(record Plan) PlanView {
	limits := decodeLimits(record.LimitsJSON)
	features := decodeFeatures(record.FeaturesJSON)
	return PlanView{
		PlanID:            formatID(record.ID),
		PlanCode:          record.Code,
		Name:              record.Name,
		Description:       features.Description,
		MonthlyPriceCents: limits.MonthlyPriceCents,
		Currency:          currencyOr(limits.Currency),
		SeatQuota:         positiveQuota(limits.MaxEmployees),
		AIRunsPerMonth:    positiveQuota(limits.AIRunsPerMonth),
		AITokenQuota:      positiveQuota(limits.TokenQuota()),
		Status:            record.Status,
	}
}

func quotaOrUnlimited[T ~uint32 | ~uint64](quota T) *T {
	if quota == 0 {
		return nil
	}
	return &quota
}

func positiveQuota[T ~uint32 | ~uint64](quota *T) *T {
	if quota == nil || *quota == 0 {
		return nil
	}
	return quota
}

func decodeLimits(raw json.RawMessage) PlanLimits {
	limits := PlanLimits{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &limits)
	}
	return limits
}

func decodeFeatures(raw json.RawMessage) planFeatures {
	features := planFeatures{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &features)
	}
	return features
}

func currencyOr(value string) string {
	if strings.TrimSpace(value) == "" {
		return "CNY"
	}
	return value
}

func formatID(value uint64) string {
	return strconv.FormatUint(value, 10)
}

func parseDateOr(raw string, fallback time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return time.Time{}, apperr.Validation(apperr.FieldError{Field: "startsOn", Code: "INVALID_DATE", Message: "开始日期需为 YYYY-MM-DD。"})
	}
	return parsed, nil
}

func truncateDate(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

// ExpiringSubscriptionView pairs a subscription with its tenant identity.
type ExpiringSubscriptionView struct {
	SubscriptionView
	TenantCode string `json:"tenantCode,omitempty"`
	TenantName string `json:"tenantName,omitempty"`
}

// ExpiringSubscriptions lists subscriptions that expire within the reminder
// window, so the platform can follow up before they lapse (SAAS-003 到期提醒).
func (s *Service) ExpiringSubscriptions(ctx context.Context, withinDays int) ([]ExpiringSubscriptionView, error) {
	if withinDays <= 0 || withinDays > 180 {
		withinDays = ExpiryReminderDays
	}
	records, err := s.store.ExpiringSubscriptions(ctx, truncateDate(s.now().UTC()), withinDays)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]ExpiringSubscriptionView, 0, len(records))
	for _, record := range records {
		plan, planErr := s.store.PlanByID(ctx, record.PlanID)
		if planErr != nil {
			plan = Plan{}
		}
		views = append(views, ExpiringSubscriptionView{SubscriptionView: s.subscriptionView(record, plan)})
	}
	return views, nil
}

// OwnerSource resolves the memberships that should receive a reminder.
type OwnerSource interface {
	OwnerMembershipIDs(ctx context.Context, tenantID uint64) ([]uint64, error)
}

// Notifier delivers in-app notifications.
type Notifier interface {
	Notify(ctx context.Context, tx *gorm.DB, tenantID uint64, input notification.NotifyInput) error
}

// ReminderTemplateCode is the notification template used for expiry reminders.
const ReminderTemplateCode = "billing.subscription.expiring"

// SetReminderSources wires the expiry-reminder dependencies. They are optional:
// without them the scan still reports expiring subscriptions but sends nothing.
func (s *Service) SetReminderSources(owners OwnerSource, notifier Notifier) {
	s.owners = owners
	s.notifier = notifier
}

// RemindExpiringSubscriptions sends in-app reminders to tenant owners for
// subscriptions expiring inside the reminder window (PRD SAAS-003 到期提醒).
//
// Dedupe is per tenant per day: a tenant that already received today's reminder
// is skipped, so running the scan more than once a day does not spam owners.
func (s *Service) RemindExpiringSubscriptions(ctx context.Context, withinDays int) (int, error) {
	if s.owners == nil || s.notifier == nil {
		return 0, nil
	}
	expiring, err := s.ExpiringSubscriptions(ctx, withinDays)
	if err != nil {
		return 0, err
	}
	today := truncateDate(s.now().UTC())
	sent := 0
	for _, item := range expiring {
		tenantID, parseErr := strconv.ParseUint(item.TenantID, 10, 64)
		if parseErr != nil {
			continue
		}
		already, checkErr := s.store.SubscriptionReminderSentToday(ctx, tenantID, ReminderTemplateCode, today)
		if checkErr != nil {
			s.loggerOrDefault().Warn("could not check subscription reminder", "tenantId", tenantID, "error", checkErr.Error())
			continue
		}
		if already {
			continue
		}
		ownerIDs, ownerErr := s.owners.OwnerMembershipIDs(ctx, tenantID)
		if ownerErr != nil {
			s.loggerOrDefault().Warn("could not resolve tenant owners", "tenantId", tenantID, "error", ownerErr.Error())
			continue
		}
		endsOn := ""
		if item.EndsOn != nil {
			endsOn = *item.EndsOn
		}
		body := fmt.Sprintf("当前套餐「%s」将于 %s 到期，请及时续费以免影响使用。", displayPlanName(item), endsOn)
		for _, membershipID := range ownerIDs {
			if notifyErr := s.notifier.Notify(ctx, nil, tenantID, notification.NotifyInput{
				RecipientMembershipID: membershipID,
				TemplateCode:          ReminderTemplateCode,
				Title:                 "订阅即将到期",
				Body:                  body,
				BusinessRefType:       "tenant_subscription",
				DeepLink:              "/settings/subscription",
			}); notifyErr != nil {
				s.loggerOrDefault().Warn("could not send subscription reminder", "tenantId", tenantID, "membershipId", membershipID, "error", notifyErr.Error())
				continue
			}
			sent++
		}
	}
	return sent, nil
}

func displayPlanName(item ExpiringSubscriptionView) string {
	if strings.TrimSpace(item.PlanName) != "" {
		return item.PlanName
	}
	if strings.TrimSpace(item.PlanCode) != "" {
		return item.PlanCode
	}
	return "当前套餐"
}

func (s *Service) loggerOrDefault() *slog.Logger {
	if s.logger == nil {
		return slog.Default()
	}
	return s.logger
}

// InvoiceView is the API projection of one invoice.
type InvoiceView struct {
	InvoiceID        string  `json:"invoiceId"`
	TenantID         string  `json:"tenantId"`
	InvoiceNo        string  `json:"invoiceNo"`
	PeriodStart      string  `json:"periodStart"`
	PeriodEnd        string  `json:"periodEnd"`
	Status           string  `json:"status"`
	PlanCode         string  `json:"planCode,omitempty"`
	PlanAmountCents  uint64  `json:"planAmountCents"`
	AIRuns           uint64  `json:"aiRuns"`
	AITokens         uint64  `json:"aiTokens"`
	AIAmountCents    uint64  `json:"aiAmountCents"`
	TotalAmountCents uint64  `json:"totalAmountCents"`
	Currency         string  `json:"currency"`
	IssuedAt         string  `json:"issuedAt"`
	PaidAt           *string `json:"paidAt,omitempty"`
}

// AIUnitPricePerThousandCents is the price applied to AI tokens beyond the plan
// quota. Kept as a constant because pricing comes from the platform contract,
// not from tenant configuration.
const AIUnitPricePerThousandCents = 2

// GenerateInvoice creates (or returns) the monthly bill of one tenant.
//
// 金额口径:套餐月费 + 超出套餐额度的 AI Token 费用。已是本年度账单时直接返回,
// 保证同一租户同一周期只有一张账单(唯一键在同一事务内兜底)。
func (s *Service) GenerateInvoice(ctx context.Context, tenantID uint64, period string) (InvoiceView, error) {
	if tenantID == 0 {
		return InvoiceView{}, apperr.Validation(apperr.FieldError{Field: "tenantId", Code: "REQUIRED", Message: "租户标识不能为空。"})
	}
	periodStart, err := parsePeriod(period, s.now().UTC())
	if err != nil {
		return InvoiceView{}, err
	}
	if existing, lookupErr := s.store.InvoiceByPeriod(ctx, tenantID, periodStart); lookupErr == nil {
		return invoiceView(existing), nil
	} else if !errors.Is(lookupErr, apperr.NotFound) {
		return InvoiceView{}, apperr.From(lookupErr)
	}
	planAmount := uint64(0)
	currency := "CNY"
	planCode := ""
	planQuota := uint64(0)
	periodEnd := periodStart.AddDate(0, 1, -1)
	subscriptions, subErr := s.store.SubscriptionsByTenant(ctx, tenantID)
	if subErr != nil {
		return InvoiceView{}, apperr.From(subErr)
	}
	var coveringSubscription *Subscription
	for i := range subscriptions {
		subscription := &subscriptions[i]
		if subscription.StartsAt.After(periodEnd) ||
			(subscription.EndsAt != nil && subscription.EndsAt.Before(periodStart)) {
			continue
		}
		if coveringSubscription != nil {
			return InvoiceView{}, apperr.InvalidState.WithDetail("账期内存在多个套餐订阅，需先明确变更月份的计费规则。")
		}
		if subscription.StartsAt.After(periodStart) ||
			(subscription.EndsAt != nil && subscription.EndsAt.Before(periodEnd)) {
			return InvoiceView{}, apperr.InvalidState.WithDetail("订阅未覆盖完整账期，需先明确变更月份的计费规则。")
		}
		coveringSubscription = subscription
	}
	if coveringSubscription != nil {
		if plan, planErr := s.store.PlanByID(ctx, coveringSubscription.PlanID); planErr == nil {
			limits := decodeLimits(plan.LimitsJSON)
			planCode = plan.Code
			planAmount = limits.MonthlyPriceCents
			currency = currencyOr(limits.Currency)
			if tokenQuota := limits.TokenQuota(); tokenQuota != nil {
				planQuota = *tokenQuota
			}
		} else {
			return InvoiceView{}, apperr.From(planErr)
		}
	}
	aiRuns, aiTokens, usageErr := s.store.MonthlyUsage(ctx, tenantID, periodStart)
	if usageErr != nil {
		return InvoiceView{}, apperr.From(usageErr)
	}
	billable := uint64(0)
	if aiTokens > planQuota {
		billable = aiTokens - planQuota
	}
	aiAmount := billable * AIUnitPricePerThousandCents / 1000
	invoiceID, idErr := s.store.NewID()
	if idErr != nil {
		return InvoiceView{}, apperr.Internal
	}
	record := Invoice{
		TenantID: tenantID, ID: invoiceID,
		InvoiceNo:   fmt.Sprintf("INV-%s-%d", periodStart.Format("200601"), tenantID%100000),
		PeriodStart: periodStart, PeriodEnd: periodEnd,
		Status:          InvoiceIssued,
		PlanAmountCents: planAmount, AIRuns: aiRuns, AITokens: aiTokens,
		AIAmountCents: aiAmount, TotalAmountCents: planAmount + aiAmount,
		Currency: currency, IssuedAt: s.now().UTC(),
	}
	if planCode != "" {
		record.PlanCode = &planCode
	}
	if createErr := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.store.CreateInvoice(tx, record); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, "billing.invoice.generate", "saas_invoice", invoiceID)
	}); createErr != nil {
		return InvoiceView{}, apperr.From(createErr)
	}
	return invoiceView(record), nil
}

// ListInvoices lists a tenant's bills.
func (s *Service) ListInvoices(ctx context.Context, tenantID uint64, limit int) ([]InvoiceView, error) {
	if tenantID == 0 {
		actor, err := tenant.FromContext(ctx)
		if err != nil {
			return nil, apperr.From(err)
		}
		tenantID = actor.TenantID
	}
	records, err := s.store.InvoicesByTenant(ctx, tenantID, limit)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]InvoiceView, 0, len(records))
	for _, record := range records {
		views = append(views, invoiceView(record))
	}
	return views, nil
}

func invoiceView(record Invoice) InvoiceView {
	view := InvoiceView{
		InvoiceID: ids.Encode(ids.Invoice, record.ID), TenantID: formatID(record.TenantID),
		InvoiceNo:       record.InvoiceNo,
		PeriodStart:     record.PeriodStart.Format("2006-01-02"),
		PeriodEnd:       record.PeriodEnd.Format("2006-01-02"),
		Status:          record.Status,
		PlanAmountCents: record.PlanAmountCents, AIRuns: record.AIRuns, AITokens: record.AITokens,
		AIAmountCents: record.AIAmountCents, TotalAmountCents: record.TotalAmountCents,
		Currency: record.Currency, IssuedAt: record.IssuedAt.Format(time.RFC3339),
	}
	if record.PlanCode != nil {
		view.PlanCode = *record.PlanCode
	}
	if record.PaidAt != nil {
		paidAt := record.PaidAt.Format(time.RFC3339)
		view.PaidAt = &paidAt
	}
	return view
}

// parsePeriod parses YYYY-MM into the first day of that month.
func parsePeriod(period string, fallback time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(period)
	if trimmed == "" {
		return time.Date(fallback.Year(), fallback.Month(), 1, 0, 0, 0, 0, time.UTC), nil
	}
	parsed, err := time.Parse("2006-01", trimmed)
	if err != nil {
		return time.Time{}, apperr.Validation(apperr.FieldError{Field: "period", Code: "INVALID_PERIOD", Message: "账期格式应为 YYYY-MM。"})
	}
	return parsed, nil
}

// AIRunLimit implements the ai service's PlanLimit contract: it reports the
// tenant plan's monthly AI run limit. ok=false means the tenant has no active
// plan limit, and the caller keeps running without a quota.
func (s *Service) AIRunLimit(ctx context.Context) (uint64, bool) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return 0, false
	}
	current, err := s.store.CurrentSubscription(ctx, actor.TenantID)
	if err != nil {
		return 0, false
	}
	plan, err := s.store.PlanByID(ctx, current.PlanID)
	if err != nil {
		return 0, false
	}
	limits := decodeLimits(plan.LimitsJSON)
	if limits.AIRunsPerMonth == nil {
		return 0, false
	}
	return *limits.AIRunsPerMonth, true
}

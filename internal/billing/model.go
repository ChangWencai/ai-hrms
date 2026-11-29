// Package billing 实现 SaaS 套餐与租户订阅管理。
//
// 表结构沿用数据库基线已有的 saas_plans / tenant_subscriptions /
// tenant_usage_monthly,本包只补齐服务与接口,不新增表:
//   - saas_plans 以 limits_json/features_json 承载价格与额度等弹性配置;
//   - tenant_subscriptions 以 starts_at/ends_at/billing_period 描述订阅期;
//   - 每次变更新增一行并关闭旧行,保留历史以便追溯与续费判断。
package billing

import (
	"encoding/json"
	"time"
)

// Plan status values.
const (
	PlanActive  = "active"
	PlanRetired = "retired"
)

// Subscription status values. Trial is created for every new tenant by the
// IAM provisioning flow, so it counts as a current subscription.
const (
	SubscriptionActive     = "active"
	SubscriptionTrial      = "trial"
	SubscriptionSuperseded = "superseded"
	SubscriptionExpired    = "expired"
	SubscriptionCanceled   = "canceled"
)

// Billing periods.
const (
	PeriodMonthly = "monthly"
	PeriodAnnual  = "annual"
)

// ExpiryReminderDays is the window in which a subscription is flagged as
// expiring soon (PRD SAAS-003 到期提醒).
const ExpiryReminderDays = 15

// Renewal modes are kept inside limits_json because the baseline table has no
// dedicated column for them.
const (
	RenewalManual = "manual"
	RenewalAuto   = "auto"
)

// PlanLimits mirrors the keys already used by provisioned plans and adds the
// pricing fields the billing API exposes. AI run limits and token quotas are
// separate units. Unknown keys are ignored on read.
type PlanLimits struct {
	MaxAdmins         *uint32 `json:"maxAdmins,omitempty"`
	MaxEmployees      *uint32 `json:"maxEmployees,omitempty"`
	AIRunsPerMonth    *uint64 `json:"aiRunsPerMonth,omitempty"`
	AITokenQuota      *uint64 `json:"aiTokenQuota,omitempty"`
	StorageBytes      *uint64 `json:"storageBytes,omitempty"`
	MonthlyPriceCents uint64  `json:"monthlyPriceCents,omitempty"`
	Currency          string  `json:"currency,omitempty"`
}

// TokenQuota returns the plan's token allowance. Legacy aiRunsPerMonth values
// remain run limits and must not be interpreted as tokens.
func (limits PlanLimits) TokenQuota() *uint64 {
	return limits.AITokenQuota
}

// Plan is one platform-level pricing plan bound to saas_plans.
type Plan struct {
	ID           uint64          `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code         string          `gorm:"column:code;size:64;not null;uniqueIndex:uq_saas_plans_code"`
	Name         string          `gorm:"column:name;size:128;not null"`
	Status       string          `gorm:"column:status;size:24;not null;default:active"`
	LimitsJSON   json.RawMessage `gorm:"column:limits_json;type:json"`
	FeaturesJSON json.RawMessage `gorm:"column:features_json;type:json"`
	CreatedAt    time.Time       `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time       `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Plan) TableName() string { return "saas_plans" }

// Subscription is one tenant subscription period bound to tenant_subscriptions.
type Subscription struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	PlanID                  uint64     `gorm:"column:plan_id;not null"`
	Status                  string     `gorm:"column:status;size:24;not null"`
	StartsAt                time.Time  `gorm:"column:starts_at;not null"`
	EndsAt                  *time.Time `gorm:"column:ends_at"`
	BillingPeriod           string     `gorm:"column:billing_period;size:24;not null"`
	ExternalSubscriptionRef *string    `gorm:"column:external_subscription_ref;size:128"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt               time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Subscription) TableName() string { return "tenant_subscriptions" }

// Models returns the billing models for the embedded development schema.
func Models() []any { return []any{&Plan{}, &Subscription{}, &Invoice{}} }

// Invoice status values.
const (
	InvoiceIssued = "issued"
	InvoicePaid   = "paid"
	InvoiceVoid   = "void"
)

// Invoice is one monthly SaaS bill bound to saas_invoices.
type Invoice struct {
	TenantID         uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID               uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	InvoiceNo        string     `gorm:"column:invoice_no;size:64;not null"`
	PeriodStart      time.Time  `gorm:"column:period_start;not null"`
	PeriodEnd        time.Time  `gorm:"column:period_end;not null"`
	Status           string     `gorm:"column:status;size:24;not null;default:issued"`
	PlanCode         *string    `gorm:"column:plan_code;size:64"`
	PlanAmountCents  uint64     `gorm:"column:plan_amount_cents;not null;default:0"`
	AIRuns           uint64     `gorm:"column:ai_runs;not null;default:0"`
	AITokens         uint64     `gorm:"column:ai_tokens;not null;default:0"`
	AIAmountCents    uint64     `gorm:"column:ai_amount_cents;not null;default:0"`
	TotalAmountCents uint64     `gorm:"column:total_amount_cents;not null;default:0"`
	Currency         string     `gorm:"column:currency;size:8;not null;default:CNY"`
	IssuedAt         time.Time  `gorm:"column:issued_at;autoCreateTime"`
	PaidAt           *time.Time `gorm:"column:paid_at"`
	CreatedAt        time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt        time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Invoice) TableName() string { return "saas_invoices" }

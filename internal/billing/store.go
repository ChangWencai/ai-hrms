package billing

import (
	"context"
	"errors"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
)

// Store persists SaaS plans and tenant subscriptions.
type Store struct {
	db    *gorm.DB
	newID func() (uint64, error)
}

// NewStore builds the store. A nil database is rejected so callers fail fast
// instead of panicking on the first query.
func NewStore(db *gorm.DB, newID func() (uint64, error)) (*Store, error) {
	if db == nil {
		return nil, apperr.Internal.WithDetail("billing store requires a database")
	}
	if newID == nil {
		return nil, apperr.Internal.WithDetail("billing store requires an id generator")
	}
	return &Store{db: db, newID: newID}, nil
}

// DB exposes the database for transaction composition inside the domain.
func (s *Store) DB() *gorm.DB { return s.db }

// NewID allocates one opaque identifier.
func (s *Store) NewID() (uint64, error) { return s.newID() }

// CreatePlan inserts one plan.
func (s *Store) CreatePlan(tx *gorm.DB, record Plan) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create saas plan")
	}
	return nil
}

// PlanByID loads one plan.
func (s *Store) PlanByID(ctx context.Context, id uint64) (Plan, error) {
	return s.plan(s.db.WithContext(ctx), id)
}

// PlanByCode loads one plan by its code.
func (s *Store) PlanByCode(ctx context.Context, code string) (Plan, error) {
	var record Plan
	err := s.db.WithContext(ctx).Where("code = ?", code).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Plan{}, apperr.NotFound
	}
	if err != nil {
		return Plan{}, errors.New("could not load saas plan")
	}
	return record, nil
}

// Plans lists plans, optionally filtered by status.
func (s *Store) Plans(ctx context.Context, status string) ([]Plan, error) {
	query := s.db.WithContext(ctx).Model(&Plan{})
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var records []Plan
	if err := query.Order("code ASC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list saas plans")
	}
	return records, nil
}

// UpdatePlan applies a partial update.
func (s *Store) UpdatePlan(tx *gorm.DB, id uint64, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	if err := s.conn(tx).Model(&Plan{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return errors.New("could not update saas plan")
	}
	return nil
}

func (s *Store) plan(db *gorm.DB, id uint64) (Plan, error) {
	var record Plan
	err := db.Where("id = ?", id).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Plan{}, apperr.NotFound
	}
	if err != nil {
		return Plan{}, errors.New("could not load saas plan")
	}
	return record, nil
}

// CreateSubscription inserts one subscription period.
func (s *Store) CreateSubscription(tx *gorm.DB, record Subscription) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create tenant subscription")
	}
	return nil
}

// SubscriptionsByTenant lists a tenant's subscription history, newest first.
func (s *Store) SubscriptionsByTenant(ctx context.Context, tenantID uint64) ([]Subscription, error) {
	var records []Subscription
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("starts_at DESC, id DESC").Find(&records).Error; err != nil {
		return nil, errors.New("could not list tenant subscriptions")
	}
	return records, nil
}

// CurrentSubscription loads the tenant's active subscription.
func (s *Store) CurrentSubscription(ctx context.Context, tenantID uint64) (Subscription, error) {
	return s.currentSubscription(s.db.WithContext(ctx), tenantID)
}

// CurrentSubscriptionTx loads the active subscription using the caller's
// transaction. It must be used inside a transaction: reusing the pool
// connection there would deadlock on a single-connection pool.
func (s *Store) CurrentSubscriptionTx(tx *gorm.DB, tenantID uint64) (Subscription, error) {
	return s.currentSubscription(s.conn(tx), tenantID)
}

func (s *Store) currentSubscription(db *gorm.DB, tenantID uint64) (Subscription, error) {
	var record Subscription
	err := db.
		Where("tenant_id = ? AND status IN ?", tenantID, []string{SubscriptionActive, SubscriptionTrial}).
		Order("starts_at DESC, id DESC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Subscription{}, apperr.NotFound
	}
	if err != nil {
		return Subscription{}, errors.New("could not load tenant subscription")
	}
	return record, nil
}

// UpdateSubscription applies a partial update inside a transaction.
func (s *Store) UpdateSubscription(tx *gorm.DB, tenantID, id uint64, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	if err := s.conn(tx).Model(&Subscription{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).Updates(updates).Error; err != nil {
		return errors.New("could not update tenant subscription")
	}
	return nil
}

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// ExpiringSubscriptions lists active or trial subscriptions ending within the
// given window.
func (s *Store) ExpiringSubscriptions(ctx context.Context, from time.Time, withinDays int) ([]Subscription, error) {
	var records []Subscription
	deadline := from.AddDate(0, 0, withinDays)
	if err := s.db.WithContext(ctx).
		Where("status IN ? AND ends_at IS NOT NULL AND ends_at >= ? AND ends_at <= ?",
			[]string{SubscriptionActive, SubscriptionTrial}, from, deadline).
		Order("ends_at ASC").Limit(200).Find(&records).Error; err != nil {
		return nil, errors.New("could not list expiring subscriptions")
	}
	return records, nil
}

// SubscriptionReminderSentToday reports whether an in-app reminder with the
// given template was already stored for the tenant today.
func (s *Store) SubscriptionReminderSentToday(ctx context.Context, tenantID uint64, templateCode string, since time.Time) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Table("notifications").
		Where("tenant_id = ? AND template_code = ? AND created_at >= ?", tenantID, templateCode, since).
		Count(&count).Error; err != nil {
		return false, errors.New("could not count subscription reminders")
	}
	return count > 0, nil
}

// CreateInvoice inserts one invoice.
func (s *Store) CreateInvoice(tx *gorm.DB, record Invoice) error {
	if err := s.conn(tx).Create(&record).Error; err != nil {
		return errors.New("could not create saas invoice")
	}
	return nil
}

// InvoiceByPeriod loads the invoice of one tenant period.
func (s *Store) InvoiceByPeriod(ctx context.Context, tenantID uint64, periodStart time.Time) (Invoice, error) {
	var record Invoice
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND period_start = ?", tenantID, periodStart).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Invoice{}, apperr.NotFound
	}
	if err != nil {
		return Invoice{}, errors.New("could not load saas invoice")
	}
	return record, nil
}

// InvoicesByTenant lists a tenant's invoices, newest first.
func (s *Store) InvoicesByTenant(ctx context.Context, tenantID uint64, limit int) ([]Invoice, error) {
	if limit <= 0 || limit > 200 {
		limit = 24
	}
	var records []Invoice
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).
		Order("period_start DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list saas invoices")
	}
	return records, nil
}

// MonthlyUsage reads the AI rollup of one tenant period.
func (s *Store) MonthlyUsage(ctx context.Context, tenantID uint64, periodStart time.Time) (aiRuns, aiTokens uint64, err error) {
	var row struct {
		AIRuns         uint64
		AIInputTokens  uint64
		AIOutputTokens uint64
	}
	dbErr := s.db.WithContext(ctx).Table("tenant_usage_monthly").
		Select("ai_runs, ai_input_tokens, ai_output_tokens").
		Where("tenant_id = ? AND period_start = ?", tenantID, periodStart).Take(&row).Error
	if errors.Is(dbErr, gorm.ErrRecordNotFound) {
		return 0, 0, nil
	}
	if dbErr != nil {
		return 0, 0, errors.New("could not load tenant usage")
	}
	return row.AIRuns, row.AIInputTokens + row.AIOutputTokens, nil
}

package notification

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// 通知分类:站内通知按业务含义分组,供租户在设置中逐类开关。
const (
	CategoryTaskAssigned   = "task_assigned"
	CategoryInstanceResult = "instance_result"
)

// categoryByTemplate maps a notification template to its settings category.
var categoryByTemplate = map[string]string{
	TemplateTaskAssigned:      CategoryTaskAssigned,
	TemplateInstanceApproved:  CategoryInstanceResult,
	TemplateInstanceRejected:  CategoryInstanceResult,
	TemplateInstanceCancelled: CategoryInstanceResult,
}

// NotificationSetting stores one tenant-level notification switch.
type NotificationSetting struct {
	TenantID     uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_notification_settings_category,priority:1"`
	ID           uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	CategoryCode string    `gorm:"column:category_code;size:48;not null;uniqueIndex:uq_notification_settings_category,priority:2"`
	Enabled      bool      `gorm:"column:enabled;not null"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the migration table.
func (NotificationSetting) TableName() string { return "notification_settings" }

// NotificationCategoryView is one switch in the settings screen.
type NotificationCategoryView struct {
	CategoryCode string `json:"categoryCode"`
	Label        string `json:"label"`
	Description  string `json:"description"`
	Enabled      bool   `json:"enabled"`
}

// allCategories lists every switchable category in display order.
var allCategories = []NotificationCategoryView{
	{CategoryCode: CategoryTaskAssigned, Label: "待办提醒", Description: "有待办需要我处理时通知我"},
	{CategoryCode: CategoryInstanceResult, Label: "审批结果", Description: "我提交的申请被通过、拒绝或撤销时通知我"},
}

// NotificationSettings returns every category with its current switch state.
// Missing rows mean enabled, so new categories need no data backfill.
func (s *Service) NotificationSettings(ctx context.Context) ([]NotificationCategoryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	var rows []NotificationSetting
	if err := s.store.DB().WithContext(ctx).
		Where("tenant_id = ?", actor.TenantID).Find(&rows).Error; err != nil {
		return nil, apperr.Internal
	}
	states := make(map[string]bool, len(rows))
	for _, row := range rows {
		states[row.CategoryCode] = row.Enabled
	}
	result := make([]NotificationCategoryView, 0, len(allCategories))
	for _, category := range allCategories {
		if enabled, ok := states[category.CategoryCode]; ok {
			category.Enabled = enabled
		} else {
			category.Enabled = true
		}
		result = append(result, category)
	}
	return result, nil
}

// UpdateNotificationSettingsInput carries the switches to change.
type UpdateNotificationSettingsInput struct {
	Categories []NotificationCategorySwitch
}

// NotificationCategorySwitch is one requested switch change.
type NotificationCategorySwitch struct {
	CategoryCode string
	Enabled      bool
}

// UpdateNotificationSettings upserts the given switches.
func (s *Service) UpdateNotificationSettings(ctx context.Context, input UpdateNotificationSettingsInput) ([]NotificationCategoryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(allCategories))
	for _, category := range allCategories {
		known[category.CategoryCode] = struct{}{}
	}
	for _, item := range input.Categories {
		if _, ok := known[item.CategoryCode]; !ok {
			return nil, apperr.Validation(apperr.FieldError{Field: "categories", Code: "UNKNOWN_CATEGORY", Message: "未知的通知分类：" + item.CategoryCode})
		}
	}
	if len(input.Categories) == 0 {
		return s.NotificationSettings(ctx)
	}
	if err := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range input.Categories {
			var existing NotificationSetting
			err := tx.Where("tenant_id = ? AND category_code = ?", actor.TenantID, item.CategoryCode).First(&existing).Error
			if err == nil {
				if updateErr := tx.Model(&NotificationSetting{}).
					Where("tenant_id = ? AND category_code = ?", actor.TenantID, item.CategoryCode).
					Update("enabled", item.Enabled).Error; updateErr != nil {
					return errors.New("could not update notification setting")
				}
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("could not read notification setting")
			}
			id, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			record := NotificationSetting{TenantID: actor.TenantID, ID: id, CategoryCode: item.CategoryCode, Enabled: item.Enabled}
			// Enabled 带 default 标签,GORM 插入时会跳过零值(false);显式 Select 才能
			// 把「关闭」真正写进去。
			if createErr := tx.Select("tenant_id", "id", "category_code", "enabled").Create(&record).Error; createErr != nil {
				return errors.New("could not create notification setting")
			}
		}
		return nil
	}); err != nil {
		return nil, apperr.From(err)
	}
	// 通知配置变更影响投递行为,必须留审计痕迹。
	if s.audit != nil {
		changes := make([]string, 0, len(input.Categories))
		for _, item := range input.Categories {
			state := "off"
			if item.Enabled {
				state = "on"
			}
			changes = append(changes, item.CategoryCode+"="+state)
		}
		if auditErr := s.audit.Execute(ctx, audit.Event{
			ActionCode:   "notification.settings.update",
			ResourceType: "notification_settings",
			ResourceID:   actor.MembershipID,
		}, func(*gorm.DB) error { return nil }); auditErr != nil {
			s.log.Warn("could not record notification settings audit",
				"categories", strings.Join(changes, ","), "error", auditErr.Error())
		}
	}
	return s.NotificationSettings(ctx)
}

// categoryEnabled reports whether a template's category is enabled for the tenant.
func (s *Service) categoryEnabled(ctx context.Context, tx *gorm.DB, tenantID uint64, templateCode string) (bool, error) {
	category, ok := categoryByTemplate[templateCode]
	if !ok {
		// Unknown or custom notifications are always delivered.
		return true, nil
	}
	db := s.store.DB()
	if tx != nil {
		db = tx
	}
	var row NotificationSetting
	err := db.WithContext(ctx).Where("tenant_id = ? AND category_code = ?", tenantID, category).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return row.Enabled, nil
}

var _ = tenant.FromContext

package notification

import (
	"testing"
)

// TestNotificationSettingsGateDelivery covers PRD 通知配置: switching a category
// off must stop that class of notification from being delivered, while other
// categories keep working.
func TestNotificationSettingsGateDelivery(t *testing.T) {
	service, _, ctx := newTestService(t)

	categories, err := service.NotificationSettings(ctx)
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if len(categories) == 0 {
		t.Fatal("settings must expose categories")
	}
	for _, category := range categories {
		if !category.Enabled {
			t.Fatalf("category %s must default to enabled", category.CategoryCode)
		}
	}

	// Disable 待办提醒 only.
	updated, err := service.UpdateNotificationSettings(ctx, UpdateNotificationSettingsInput{
		Categories: []NotificationCategorySwitch{{CategoryCode: CategoryTaskAssigned, Enabled: false}},
	})
	if err != nil {
		t.Fatalf("update settings: %v", err)
	}
	for _, category := range updated {
		if category.CategoryCode == CategoryTaskAssigned && category.Enabled {
			t.Fatalf("category still enabled after update: %+v", updated)
		}
	}
	if err := service.Notify(ctx, nil, testTenantID, NotifyInput{
		RecipientMembershipID: testMembershipID, TemplateCode: TemplateTaskAssigned,
		Title: "待办提醒", Body: "请处理",
	}); err != nil {
		t.Fatalf("notify: %v", err)
	}
	// 审批结果分类仍然投递。
	if err := service.Notify(ctx, nil, testTenantID, NotifyInput{
		RecipientMembershipID: testMembershipID, TemplateCode: TemplateInstanceApproved,
		Title: "审批通过", Body: "已通过",
	}); err != nil {
		t.Fatalf("notify approved: %v", err)
	}

	listed, err := service.List(ctx, ListInput{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed.Items) != 1 {
		t.Fatalf("delivered notifications = %d, want 1 (task reminder muted)", len(listed.Items))
	}

	// An unknown category is rejected instead of silently ignored.
	if _, err := service.UpdateNotificationSettings(ctx, UpdateNotificationSettingsInput{
		Categories: []NotificationCategorySwitch{{CategoryCode: "not_a_category", Enabled: false}},
	}); err == nil {
		t.Fatal("unknown category must be rejected")
	}
}

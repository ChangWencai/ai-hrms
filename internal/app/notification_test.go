package app_test

import (
	"context"
	"net/http"
	"testing"

	"example.com/aihr/hrms/internal/notification"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestHTTPNotificationInbox covers listing the caller's notifications, the
// unread badge, per-item read receipts and the mark-all-read action.
func TestHTTPNotificationInbox(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, tenantID := registerTenant(t, client, "通知测试企业", "13800009999")
	tenantNumeric, err := ids.Decode(ids.Tenant, tenantID)
	if err != nil {
		t.Fatalf("decode tenant: %v", err)
	}
	status, session := client.request(http.MethodGet, "/v1/session", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("session status = %d", status)
	}
	membershipID, err := ids.Decode(ids.Membership, stringField(t, session["activeMembership"].(map[string]any), "membershipId"))
	if err != nil {
		t.Fatalf("decode membership: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: tenantNumeric, UserID: membershipID, MembershipID: membershipID,
	})
	for index := 0; index < 2; index++ {
		if notifyErr := application.Notification.Notify(ctx, nil, tenantNumeric, notification.NotifyInput{
			RecipientMembershipID: membershipID,
			TemplateCode:          notification.TemplateTaskAssigned,
			Title:                 "你有新的审批待办",
			Body:                  "有一笔请假申请等待你审批。",
		}); notifyErr != nil {
			t.Fatalf("notify: %v", notifyErr)
		}
	}
	status, inbox := client.request(http.MethodGet, "/v1/tenants/"+tenantID+"/notifications", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, body = %v", status, inbox)
	}
	items := inbox["items"].([]any)
	if len(items) != 2 || inbox["unreadCount"].(float64) != 2 {
		t.Fatalf("inbox = %v", inbox)
	}
	notificationID := stringField(t, items[0].(map[string]any), "notificationId")
	status, read := client.request(http.MethodPost, "/v1/tenants/"+tenantID+"/notifications/"+notificationID+"/actions/mark-read", nil, accessToken)
	if status != http.StatusOK || read["readAt"] == nil {
		t.Fatalf("mark read = %d %v", status, read)
	}
	status, unread := client.request(http.MethodGet, "/v1/tenants/"+tenantID+"/notifications?unreadOnly=true", nil, accessToken)
	if status != http.StatusOK || len(unread["items"].([]any)) != 1 || unread["unreadCount"].(float64) != 1 {
		t.Fatalf("unread inbox = %d %v", status, unread)
	}
	status, marked := client.request(http.MethodPost, "/v1/tenants/"+tenantID+"/notifications/actions/mark-all-read", nil, accessToken)
	if status != http.StatusOK || marked["updated"].(float64) != 1 {
		t.Fatalf("mark all read = %d %v", status, marked)
	}
	status, final := client.request(http.MethodGet, "/v1/tenants/"+tenantID+"/notifications", nil, accessToken)
	if status != http.StatusOK || final["unreadCount"].(float64) != 0 {
		t.Fatalf("final inbox = %d %v", status, final)
	}
}

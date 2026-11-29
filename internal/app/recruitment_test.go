package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/hr/recruitment"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/workflow"
)

// TestHTTPRecruitmentFlow covers requisitions, candidates, applications,
// interviews and offers over the real HTTP surface.
func TestHTTPRecruitmentFlow(t *testing.T) {
	t.Setenv("HR_OUTBOX_INTERVAL", "1")
	baseURL, app := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, base, employeeID, _ := startLeaveTestTenant(t, client, baseURL, "招聘测试企业", "13800006666")

	status, departments := client.request(http.MethodGet, base+"/departments", nil, accessToken)
	if status != http.StatusOK || len(departments["items"].([]any)) == 0 {
		t.Fatalf("departments = %d %v", status, departments)
	}
	departmentID := stringField(t, departments["items"].([]any)[0].(map[string]any), "id")

	status, positions := client.request(http.MethodGet, base+"/positions", nil, accessToken)
	if status != http.StatusOK || len(positions["items"].([]any)) == 0 {
		t.Fatalf("positions = %d %v", status, positions)
	}
	positionID := stringField(t, positions["items"].([]any)[0].(map[string]any), "id")
	status, requisition := client.request(http.MethodPost, base+"/requisitions", map[string]any{
		"departmentId": departmentID, "positionId": positionID, "headcount": 2, "targetStartOn": "2026-12-01",
		"salaryMin": "20000", "salaryMax": "30000", "requirements": "三年以上经验",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create requisition = %d %v", status, requisition)
	}
	requisitionID := stringField(t, requisition, "requisitionId")
	if requisition["status"] != "draft" {
		t.Fatalf("requisition status = %v", requisition["status"])
	}
	status, submitted := client.request(http.MethodPost, base+"/requisitions/"+requisitionID+"/actions/submit", nil, accessToken)
	if status != http.StatusOK || submitted["status"] != "open" {
		t.Fatalf("submit requisition = %d %v", status, submitted)
	}

	status, candidate := client.request(http.MethodPost, base+"/candidates", map[string]any{
		"fullName": "王五", "phone": "13800008888", "email": "wangwu@example.com",
		"currentCompany": "某公司", "currentTitle": "工程师", "sourceCode": "referral",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create candidate = %d %v", status, candidate)
	}
	candidateID := stringField(t, candidate, "candidateId")
	status, listed := client.request(http.MethodGet, base+"/candidates", nil, accessToken)
	if status != http.StatusOK || len(listed["items"].([]any)) != 1 {
		t.Fatalf("list candidates = %d %v", status, listed)
	}

	status, application := client.request(http.MethodPost, base+"/applications", map[string]any{
		"candidateId": candidateID, "requisitionId": requisitionID,
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create application = %d %v", status, application)
	}
	applicationID := stringField(t, application, "applicationId")
	status, _ = client.request(http.MethodPost, base+"/applications/"+applicationID+"/actions/advance", map[string]any{"stage": "screening"}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("advance to screening = %d", status)
	}
	status, _ = client.request(http.MethodPost, base+"/applications/"+applicationID+"/actions/advance", map[string]any{"stage": "interview"}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("advance to interview = %d", status)
	}
	status, interview := client.request(http.MethodPost, base+"/applications/"+applicationID+"/interviews", map[string]any{
		"round": 1, "type": "technical",
		"startAt": "2026-12-03T09:00:00+08:00", "endAt": "2026-12-03T10:00:00+08:00",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("schedule interview = %d %v", status, interview)
	}
	interviewID := stringField(t, interview, "interviewId")
	status, feedback := client.request(http.MethodPost, base+"/interviews/"+interviewID+"/feedback", map[string]any{
		"recommendation": "hire", "feedback": "表现良好",
	}, accessToken)
	if status != http.StatusOK || feedback["status"] != "completed" {
		t.Fatalf("interview feedback = %d %v", status, feedback)
	}
	status, _ = client.request(http.MethodPost, base+"/applications/"+applicationID+"/actions/advance", map[string]any{"stage": "offer"}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("advance to offer = %d", status)
	}
	offerListPath := base + "/applications/" + applicationID + "/offers"
	status, empty := client.request(http.MethodGet, offerListPath, nil, accessToken)
	if items, ok := empty["items"].([]any); status != http.StatusOK || !ok || len(items) != 0 {
		t.Fatalf("empty offer list = %d %v", status, empty)
	}
	status, offer := client.request(http.MethodPost, offerListPath, map[string]any{
		"compensation": "25000", "currency": "CNY", "expiresAt": "2026-12-31",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create offer = %d %v", status, offer)
	}
	offerID := stringField(t, offer, "offerId")
	offerPath := base + "/offers/" + offerID + "/actions/"
	status, _ = client.request(http.MethodPost, offerPath+"issue", nil, accessToken)
	if status != http.StatusConflict {
		t.Fatalf("issue draft = %d", status)
	}
	tenantID := strings.TrimPrefix(base, "/v1/tenants/")
	employeeToken := inviteEmployeeAsMember(t, client, app, base, accessToken, tenantID, "xiaoyun@example.com", "13800006667", employeeID)
	status, _ = client.request(http.MethodGet, offerListPath, nil, employeeToken)
	if status != http.StatusForbidden {
		t.Fatalf("unprivileged list offers = %d", status)
	}
	otherToken, otherTenant := registerTenant(t, client, "跨租户招聘隔离", "13800006669")
	status, _ = client.request(http.MethodGet, "/v1/tenants/"+otherTenant+"/applications/"+applicationID+"/offers", nil, otherToken)
	if status != http.StatusNotFound {
		t.Fatalf("cross-tenant offer list = %d", status)
	}
	status, _ = client.request(http.MethodPost, offerPath+"submit", nil, employeeToken)
	if status != http.StatusForbidden {
		t.Fatalf("unprivileged submit = %d", status)
	}
	approverToken := inviteMemberWithRole(t, client, app, base, accessToken, tenantID, "offer-approver@example.com", "13800006668", "", "hr_admin")
	status, pending := client.request(http.MethodPost, offerPath+"submit", nil, accessToken)
	if status != http.StatusOK || pending["status"] != "pending_approval" {
		t.Fatalf("submit offer = %d %v", status, pending)
	}
	instanceRef := stringField(t, pending, "workflowInstanceId")
	assertListedOffer := func(wantStatus, wantAction string) {
		t.Helper()
		status, list := client.request(http.MethodGet, offerListPath, nil, accessToken)
		items, ok := list["items"].([]any)
		if status != http.StatusOK || !ok || len(items) != 1 {
			t.Fatalf("offer list = %d %v", status, list)
		}
		item := items[0].(map[string]any)
		if item["offerId"] != offerID || item["status"] != wantStatus || item["workflowInstanceId"] != instanceRef {
			t.Fatalf("listed offer = %v, want %s with instance %s", item, wantStatus, instanceRef)
		}
		for _, field := range []string{"compensation", "compensationCiphertext", "fileObjectId"} {
			if _, present := item[field]; present {
				t.Fatalf("offer list disclosed %s", field)
			}
		}
		actions, ok := item["allowedActions"].([]any)
		if !ok || (wantAction == "" && len(actions) != 0) || (wantAction != "" && (len(actions) != 1 || actions[0] != wantAction)) {
			t.Fatalf("listed actions = %v, want %q", item["allowedActions"], wantAction)
		}
	}
	assertListedOffer("pending_approval", "")
	status, replay := client.request(http.MethodPost, offerPath+"submit", nil, accessToken)
	if status != http.StatusOK || replay["workflowInstanceId"] != instanceRef {
		t.Fatalf("replay submission = %d %v", status, replay)
	}
	status, _ = client.request(http.MethodPost, offerPath+"issue", nil, accessToken)
	if status != http.StatusConflict {
		t.Fatalf("issue pending offer = %d", status)
	}
	status, tasks := client.request(http.MethodGet, base+"/workflows/tasks", nil, approverToken)
	if status != http.StatusOK || len(tasks["items"].([]any)) != 1 {
		t.Fatalf("offer approval tasks = %d %v", status, tasks)
	}
	task := tasks["items"].([]any)[0].(map[string]any)
	taskID := stringField(t, task, "taskId")
	actPath := base + "/workflows/tasks/" + taskID + "/actions/act"
	status, _ = client.request(http.MethodPost, actPath, map[string]any{"actionCode": "approve"}, accessToken)
	if status != http.StatusForbidden {
		t.Fatalf("self-approval = %d", status)
	}
	status, decision := client.request(http.MethodPost, actPath, map[string]any{"actionCode": "approve"}, approverToken)
	if status != http.StatusOK || decision["status"] != "approved" {
		t.Fatalf("approve offer = %d %v", status, decision)
	}
	db := app.Connections.DB
	instanceID, _ := ids.Decode(ids.WorkflowInst, instanceRef)
	tenantNum, _ := ids.Decode(ids.Tenant, tenantID)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var approvalEvent outbox.Event
	waitForOfferDelivery(t, ctx, "offer approval was not published", func() bool {
		if err := db.WithContext(ctx).Where("tenant_id = ? AND aggregate_id = ? AND event_type = ?", tenantNum, instanceID, workflow.EventInstanceCompleted).First(&approvalEvent).Error; err != nil {
			t.Fatalf("read approval event: %v", err)
		}
		return approvalEvent.PublishedAt != nil
	})
	assertListedOffer("approved", "issue")
	status, issued := client.request(http.MethodPost, base+"/offers/"+offerID+"/actions/issue", nil, accessToken)
	if status != http.StatusOK || issued["status"] != "issued" {
		t.Fatalf("issue offer = %d %v", status, issued)
	}
	if err := db.Exec(`CREATE TRIGGER reject_hire_link BEFORE UPDATE OF converted_employee_id ON candidates
		BEGIN SELECT RAISE(ABORT, 'candidate link temporarily unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	status, accepted := client.request(http.MethodPost, base+"/offers/"+offerID+"/actions/respond", map[string]any{"accepted": true}, accessToken)
	if status != http.StatusOK || accepted["status"] != "accepted" {
		t.Fatalf("respond offer = %d %v", status, accepted)
	}
	status, detail := client.request(http.MethodGet, base+"/applications/"+applicationID, nil, accessToken)
	if status != http.StatusOK || detail["stage"] != "hired" {
		t.Fatalf("application detail = %d %v", status, detail)
	}
	status, repeated := client.request(http.MethodPost, base+"/offers/"+offerID+"/actions/respond", map[string]any{"accepted": true}, accessToken)
	if status != http.StatusOK || repeated["status"] != "accepted" {
		t.Fatalf("repeat offer response = %d %v", status, repeated)
	}

	if err := app.Broker.Publish(ctx, messaging.Envelope{
		TenantID: approvalEvent.TenantID, EventID: approvalEvent.EventID, Type: approvalEvent.EventType,
		Source: messaging.SourceForType(approvalEvent.EventType), Time: approvalEvent.OccurredAt,
		AggregateVersion: approvalEvent.AggregateVersion, EventVersion: int(approvalEvent.EventVersion), Data: approvalEvent.PayloadJSON,
	}); err != nil {
		t.Fatalf("replay approval after acceptance: %v", err)
	}
	status, acceptedAgain := client.request(http.MethodPost, offerPath+"respond", map[string]any{"accepted": true}, accessToken)
	if status != http.StatusOK || acceptedAgain["status"] != "accepted" {
		t.Fatalf("approval replay must not revert acceptance = %d %v", status, acceptedAgain)
	}

	// The offer response commits before the worker provisions onboarding.
	var events []outbox.Event
	if err := db.Where("event_type = ?", recruitment.EventOfferAccepted).Find(&events).Error; err != nil || len(events) != 1 {
		t.Fatalf("offer acceptance events = %d, error = %v", len(events), err)
	}
	event := events[0]
	// Let the worker commit the Employee transaction while Recruitment's
	// writeback fails. The next delivery must reuse this exact draft.
	var firstDraft employee.OnboardingCase
	waitForOfferDelivery(t, ctx, "employee draft was not committed", func() bool {
		var attempted outbox.Event
		if err := db.WithContext(ctx).Where("tenant_id = ? AND id = ?", event.TenantID, event.ID).First(&attempted).Error; err != nil {
			t.Fatalf("check offer delivery attempts: %v", err)
		}
		if attempted.PublishAttempts == 0 {
			return false
		}
		if attempted.PublishedAt != nil {
			t.Fatal("offer was marked published while candidate writeback was blocked")
		}
		var drafts []employee.OnboardingCase
		if err := db.WithContext(ctx).Where("tenant_id = ?", event.TenantID).Find(&drafts).Error; err != nil {
			t.Fatalf("check onboarding draft: %v", err)
		}
		if len(drafts) > 1 {
			t.Fatalf("offer delivery created %d drafts", len(drafts))
		}
		if len(drafts) == 0 {
			return false
		}
		firstDraft = drafts[0]
		return true
	})
	if err := db.Exec("DROP TRIGGER reject_hire_link").Error; err != nil {
		t.Fatal(err)
	}
	waitForOfferDelivery(t, ctx, "offer acceptance was not processed", func() bool {
		var processed int64
		if err := db.WithContext(ctx).Model(&inbox.Record{}).
			Where("tenant_id = ? AND consumer_code = ? AND event_id = ? AND status = ?", event.TenantID, recruitment.OfferOnboardingConsumerCode, event.EventID, "processed").
			Count(&processed).Error; err != nil {
			t.Fatalf("check offer inbox: %v", err)
		}
		return processed == 1
	})

	// Redelivering the committed event must leave the tenant with one draft.
	if err := app.Broker.Publish(ctx, messaging.Envelope{
		TenantID: event.TenantID, EventID: event.EventID, Type: event.EventType,
		Source: messaging.SourceForType(event.EventType), Time: event.OccurredAt,
		AggregateVersion: event.AggregateVersion, EventVersion: int(event.EventVersion), Data: event.PayloadJSON,
	}); err != nil {
		t.Fatalf("redeliver offer acceptance: %v", err)
	}
	status, cases := client.request(http.MethodGet, base+"/onboarding-cases", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("onboarding cases = %d %v", status, cases)
	}
	items := cases["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("onboarding cases = %v", items)
	}
	createdCase := items[0].(map[string]any)
	var survivingDraft employee.OnboardingCase
	if err := db.Where("tenant_id = ?", event.TenantID).First(&survivingDraft).Error; err != nil || survivingDraft.ID != firstDraft.ID {
		t.Fatalf("offer retry replaced draft %d with %d; error = %v", firstDraft.ID, survivingDraft.ID, err)
	}
	if createdCase["status"] != "draft" {
		t.Fatalf("onboarding case status = %v", createdCase["status"])
	}
	if stringField(t, createdCase, "employeeName") != "王五" {
		t.Fatalf("onboarding candidate name = %v", createdCase["employeeName"])
	}
}

func waitForOfferDelivery(t *testing.T, ctx context.Context, message string, done func() bool) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !done() {
		select {
		case <-ctx.Done():
			t.Fatal(message)
		case <-ticker.C:
		}
	}
}

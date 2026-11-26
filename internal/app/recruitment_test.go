package app_test

import (
	"net/http"
	"testing"
)

// TestHTTPRecruitmentFlow covers requisitions, candidates, applications,
// interviews and offers over the real HTTP surface.
func TestHTTPRecruitmentFlow(t *testing.T) {
	baseURL, _ := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, base, _, _ := startLeaveTestTenant(t, client, baseURL, "招聘测试企业", "13800006666")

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
	status, offer := client.request(http.MethodPost, base+"/applications/"+applicationID+"/offers", map[string]any{
		"compensation": "25000", "currency": "CNY", "expiresAt": "2026-12-31",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create offer = %d %v", status, offer)
	}
	offerID := stringField(t, offer, "offerId")
	status, issued := client.request(http.MethodPost, base+"/offers/"+offerID+"/actions/issue", nil, accessToken)
	if status != http.StatusOK || issued["status"] != "issued" {
		t.Fatalf("issue offer = %d %v", status, issued)
	}
	status, accepted := client.request(http.MethodPost, base+"/offers/"+offerID+"/actions/respond", map[string]any{"accepted": true}, accessToken)
	if status != http.StatusOK || accepted["status"] != "accepted" {
		t.Fatalf("respond offer = %d %v", status, accepted)
	}
	status, detail := client.request(http.MethodGet, base+"/applications/"+applicationID, nil, accessToken)
	if status != http.StatusOK || detail["stage"] != "hired" {
		t.Fatalf("application detail = %d %v", status, detail)
	} // The accepted offer produces an onboarding case in the employee domain.
	status, cases := client.request(http.MethodGet, base+"/onboarding-cases", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("onboarding cases = %d %v", status, cases)
	}
	items := cases["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("onboarding cases = %v", items)
	}
	createdCase := items[0].(map[string]any)
	if stringField(t, createdCase, "employeeName") != "王五" {
		t.Fatalf("onboarding candidate name = %v", createdCase["employeeName"])
	}

}

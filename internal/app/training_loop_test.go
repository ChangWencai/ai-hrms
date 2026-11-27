package app_test

import (
	"net/http"
	"testing"
)

// TestHTTPTrainingEnrollmentClosedLoop covers the training lifecycle end to end:
// course creation and publishing, session scheduling with a seat limit, employee
// enrollment (including the capacity guard and duplicate protection), and
// completion. It is the app-level guard for the training domain, which had only
// service-level tests.
func TestHTTPTrainingEnrollmentClosedLoop(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	ownerToken, tenantID := registerTenant(t, client, "培训闭环企业", "13800009999")
	base := "/v1/tenants/" + tenantID

	// Two employments compete for a single seat.
	status, entities := client.request(http.MethodGet, base+"/legal-entities", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list entities status = %d", status)
	}
	entityID := stringField(t, entities["items"].([]any)[0].(map[string]any), "id")
	status, department := client.request(http.MethodPost, base+"/departments", map[string]any{"code": "TRN", "name": "培训部"}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create department status = %d body = %v", status, department)
	}
	departmentID := stringField(t, department, "id")
	status, position := client.request(http.MethodPost, base+"/positions", map[string]any{"code": "POS-TRN", "title": "讲师", "departmentId": departmentID}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create position status = %d body = %v", status, position)
	}
	positionID := stringField(t, position, "id")
	employmentIDs := make([]string, 0, 2)
	for index := 0; index < 2; index++ {
		status, employee := client.request(http.MethodPost, base+"/employees", map[string]any{
			"displayName": "学员" + string(rune('A'+index)),
		}, ownerToken)
		if status != http.StatusCreated {
			t.Fatalf("create employee status = %d body = %v", status, employee)
		}
		employeeID := stringField(t, employee, "employeeId")
		status, employment := client.request(http.MethodPost, base+"/employments", map[string]any{
			"employeeId": employeeID, "legalEntityId": entityID,
			"departmentId": departmentID, "positionId": positionID, "hiredOn": "2026-01-05",
		}, ownerToken)
		if status != http.StatusCreated {
			t.Fatalf("create employment status = %d body = %v", status, employment)
		}
		employmentIDs = append(employmentIDs, stringField(t, employment, "employmentId"))
	}

	status, course := client.request(http.MethodPost, base+"/training/courses", map[string]any{
		"code": "SEC101", "title": "安全意识培训", "deliveryType": "online",
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create course status = %d body = %v", status, course)
	}
	courseID := stringField(t, course, "courseId")
	status, published := client.request(http.MethodPost, base+"/training/courses/"+courseID+"/actions/publish", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("publish course status = %d body = %v", status, published)
	}

	// A single-seat session enforces capacity.
	status, session := client.request(http.MethodPost, base+"/training/courses/"+courseID+"/sessions", map[string]any{
		"code": "SEC101-1", "startsAt": "2027-02-01T09:00:00+08:00", "endsAt": "2027-02-01T11:00:00+08:00",
		"capacity": 1,
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create session status = %d body = %v", status, session)
	}
	sessionID := stringField(t, session, "sessionId")

	status, first := client.request(http.MethodPost, base+"/training/sessions/"+sessionID+"/enrollments", map[string]any{
		"employmentId": employmentIDs[0],
	}, ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("first enrollment status = %d body = %v", status, first)
	}
	enrollmentID := stringField(t, first, "enrollmentId")
	if first["status"] != "enrolled" {
		t.Fatalf("first enrollment status field = %v", first["status"])
	}

	// The same employee re-enrolling replays instead of failing.
	status, replayed := client.request(http.MethodPost, base+"/training/sessions/"+sessionID+"/enrollments", map[string]any{
		"employmentId": employmentIDs[0],
	}, ownerToken)
	if status != http.StatusCreated || stringField(t, replayed, "enrollmentId") != enrollmentID {
		t.Fatalf("re-enrollment = %d %v, want replay of %s", status, replayed, enrollmentID)
	}
	// The second employee cannot take the only seat.
	status, full := client.request(http.MethodPost, base+"/training/sessions/"+sessionID+"/enrollments", map[string]any{
		"employmentId": employmentIDs[1],
	}, ownerToken)
	if status != http.StatusConflict {
		t.Fatalf("full session status = %d body = %v, want 409", status, full)
	}

	status, completed := client.request(http.MethodPost, base+"/training/enrollments/"+enrollmentID+"/actions/complete", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("complete enrollment status = %d body = %v", status, completed)
	}
	if completed["status"] != "completed" {
		t.Fatalf("completed enrollment status field = %v", completed["status"])
	}
	status, enrollments := client.request(http.MethodGet, base+"/training/enrollments", nil, ownerToken)
	if status != http.StatusOK {
		t.Fatalf("list enrollments status = %d body = %v", status, enrollments)
	}
	if count := len(enrollments["items"].([]any)); count != 1 {
		t.Fatalf("enrollments = %d, want 1", count)
	}
	_ = application
}

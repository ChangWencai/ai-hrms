package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/recruitment"
)

func TestHTTPPrivateResumeExtractionAndReview(t *testing.T) {
	baseURL, _ := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	token, tenantID := registerTenant(t, client, "简历测试企业", "13800006786")
	base := "/v1/tenants/" + tenantID
	status, candidate := client.request(http.MethodPost, base+"/candidates", map[string]any{"fullName": "待核对姓名", "email": "before@example.invalid"}, token)
	if status != http.StatusCreated {
		t.Fatalf("create candidate = %d %v", status, candidate)
	}
	candidateID := stringField(t, candidate, "candidateId")
	content := []byte("姓名：张示例\n邮箱：resume-private@example.invalid\n工作年限：4年\n工作经历\n示例公司 服务端研发\n技术技能\n专业技能：Go、MySQL")
	status, attachment := doRawRequest(t, http.MethodPost, baseURL+base+"/candidates/"+candidateID+"/documents", content, token, map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if status != http.StatusCreated {
		t.Fatalf("upload = %d %v", status, attachment)
	}
	request := map[string]any{"candidateDocumentId": stringField(t, attachment, "documentId")}
	status, parsed := client.request(http.MethodPost, base+"/resume-parses", request, token)
	if status != http.StatusCreated || parsed["status"] != "completed" {
		t.Fatalf("parse = %d %v", status, parsed)
	}
	var fields recruitment.ResumeFields
	if err := json.Unmarshal([]byte(stringField(t, parsed, "parsedData")), &fields); err != nil || fields.Name != "张示例" || len(fields.Skills) != 2 || fields.Email != "resume-private@example.invalid" {
		t.Fatalf("parsed data = %+v, %v", fields, err)
	}
	if proof := stringField(t, parsed, "evidence"); !strings.Contains(proof, `"field":"email"`) || !strings.Contains(proof, `"line":2`) {
		t.Fatalf("missing source evidence: %s", proof)
	}
	status, replay := client.request(http.MethodPost, base+"/resume-parses", request, token)
	if status != http.StatusCreated || replay["parseId"] != parsed["parseId"] {
		t.Fatalf("replay = %d %v", status, replay)
	}
	status, reviewed := client.request(http.MethodPost, base+"/resume-parses/"+stringField(t, parsed, "parseId")+"/actions/review", nil, token)
	if status != http.StatusOK || reviewed["status"] != "reviewed" {
		t.Fatalf("review = %d %v", status, reviewed)
	}
	status, after := client.request(http.MethodGet, base+"/candidates/"+candidateID, nil, token)
	if status != http.StatusOK || after["fullName"] != "待核对姓名" {
		t.Fatalf("candidate changed automatically = %d %v", status, after)
	}
	otherToken, otherTenant := registerTenant(t, client, "其他简历企业", "13800006787")
	status, _ = client.request(http.MethodPost, "/v1/tenants/"+otherTenant+"/resume-parses", request, otherToken)
	if status != http.StatusNotFound {
		t.Fatalf("cross-tenant resume extract = %d", status)
	}
}

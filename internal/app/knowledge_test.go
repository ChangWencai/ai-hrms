package app_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// doRawRequest sends an optional raw body with custom headers.
func doRawRequest(t *testing.T, method, url string, body []byte, token string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	decoded := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return response.StatusCode, decoded
}

// TestHTTPKnowledgeUploadSearchAndACL covers the knowledge upload, finalize,
// ACL and citation flow over the real HTTP surface.
func TestHTTPKnowledgeUploadSearchAndACL(t *testing.T) {
	baseURL, _ := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, tenantID := registerTenant(t, client, "知识库测试企业", "13800007777")
	base := "/v1/tenants/" + tenantID

	status, created := client.request(http.MethodPost, base+"/knowledge/bases", map[string]any{
		"code": "policies", "name": "公司制度", "defaultVisibility": "restricted",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create base status = %d, body = %v", status, created)
	}
	knowledgeBaseID := stringField(t, created, "knowledgeBaseId")
	status, bases := client.request(http.MethodGet, base+"/knowledge/bases", nil, accessToken)
	if status != http.StatusOK || len(bases["items"].([]any)) != 1 {
		t.Fatalf("list bases = %d %v", status, bases)
	}

	content := "员工每年享有十天带薪年假。请假需直属上级审批后生效。"
	status, session := client.request(http.MethodPost, base+"/knowledge/documents:upload", map[string]any{
		"knowledgeBaseId": knowledgeBaseID,
		"title":           "年假制度",
		"mimeType":        "text/plain",
		"byteSize":        len(content),
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("upload status = %d, body = %v", status, session)
	}
	documentID := stringField(t, session, "documentId")
	fileObjectID := stringField(t, session, "fileObjectId")
	uploadURL := stringField(t, session, "uploadUrl")
	headers := session["requiredHeaders"].(map[string]any)
	uploadToken := headers["X-Upload-Token"].(string)
	digest := sha256HexForTest([]byte(content))
	finalizePath := base + "/knowledge/documents/" + documentID + "/actions/finalize"
	finalizeBody := map[string]any{"contentSha256": digest, "mimeType": "text/plain", "byteSize": len(content)}

	preflight := mustRequest(t, http.MethodOptions, baseURL+uploadURL)
	preflight.Header.Set("Access-Control-Request-Method", http.MethodPut)
	preflight.Header.Set("Access-Control-Request-Headers", "authorization, content-type, x-upload-token")
	preflightResponse, err := http.DefaultClient.Do(preflight)
	if err != nil {
		t.Fatalf("upload preflight: %v", err)
	}
	_ = preflightResponse.Body.Close()
	if preflightResponse.StatusCode != http.StatusNoContent ||
		!strings.Contains(strings.ToLower(preflightResponse.Header.Get("Access-Control-Allow-Headers")), "x-upload-token") {
		t.Fatalf("upload preflight = %d, allow headers = %q", preflightResponse.StatusCode, preflightResponse.Header.Get("Access-Control-Allow-Headers"))
	}

	status, unuploaded := client.request(http.MethodPost, finalizePath, finalizeBody, accessToken)
	if status != http.StatusConflict {
		t.Fatalf("finalize before upload = %d %v", status, unuploaded)
	}

	status, _ = doRawRequest(t, http.MethodPut, baseURL+uploadURL, []byte(content), accessToken, map[string]string{
		"Content-Type":   "text/plain",
		"X-Upload-Token": uploadToken,
	})
	if status != http.StatusNoContent {
		t.Fatalf("upload content status = %d", status)
	}

	status, mismatch := client.request(http.MethodPost, finalizePath, map[string]any{
		"contentSha256": strings.Repeat("0", 64), "mimeType": "text/plain", "byteSize": len(content),
	}, accessToken)
	if status != http.StatusConflict || mismatch["code"] != "CONTENT_HASH_MISMATCH" {
		t.Fatalf("finalize with the wrong hash = %d %v", status, mismatch)
	}
	status, finalized := client.request(http.MethodPost, finalizePath, finalizeBody, accessToken)
	if status != http.StatusAccepted {
		t.Fatalf("finalize status = %d, body = %v", status, finalized)
	}
	if finalized["processingStatus"] != "indexed" {
		t.Fatalf("finalized document = %v", finalized)
	}

	// Restricted document without a grant is not searchable, even for the owner.
	status, denied := client.request(http.MethodPost, base+"/knowledge/search", map[string]any{"query": "年假"}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("search status = %d, body = %v", status, denied)
	}
	if len(denied["results"].([]any)) != 0 {
		t.Fatalf("restricted document leaked before ACL: %v", denied)
	}

	// Grant the current membership then search again.
	status, sessionInfo := client.request(http.MethodGet, "/v1/session", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("session status = %d", status)
	}
	activeMembership := sessionInfo["activeMembership"].(map[string]any)
	membershipID := stringField(t, activeMembership, "membershipId")
	status, aclView := client.request(http.MethodPut, base+"/knowledge/documents/"+documentID+"/acl", map[string]any{
		"grants": []any{map[string]any{"principalType": "membership", "principalId": membershipID}},
	}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("replace acl status = %d, body = %v", status, aclView)
	}
	if aclView["aclVersion"].(float64) != 2 {
		t.Fatalf("acl version = %v", aclView["aclVersion"])
	}
	status, found := client.request(http.MethodPost, base+"/knowledge/search", map[string]any{"query": "年假", "topK": 5}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("authorized search status = %d, body = %v", status, found)
	}
	results := found["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("authorized search results = %v", found)
	}
	citationID := stringField(t, results[0].(map[string]any), "citationId")
	status, citation := client.request(http.MethodGet, base+"/knowledge/citations/"+citationID, nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("citation status = %d, body = %v", status, citation)
	}
	if !strings.Contains(citation["content"].(string), "年假") {
		t.Fatalf("citation content = %v", citation["content"])
	}

	// Revoking the ACL invalidates the previous citation immediately.
	status, _ = client.request(http.MethodPut, base+"/knowledge/documents/"+documentID+"/acl", map[string]any{"grants": []any{}}, accessToken)
	if status != http.StatusOK {
		t.Fatalf("revoke acl status = %d", status)
	}
	status, _ = client.request(http.MethodGet, base+"/knowledge/citations/"+citationID, nil, accessToken)
	if status != http.StatusNotFound {
		t.Fatalf("revoked citation status = %d, want 404", status)
	}
	status, document := client.request(http.MethodGet, base+"/knowledge/documents/"+documentID, nil, accessToken)
	if status != http.StatusOK || document["documentId"] != documentID {
		t.Fatalf("get document = %d %v", status, document)
	}
	if fileObjectID == "" {
		t.Fatal("file object id missing")
	}
}

func sha256Sum(content []byte) []byte {
	digest := sha256.Sum256(content)
	return digest[:]
}

// sha256HexForTest mirrors the server-side digest for finalize checks.
func sha256HexForTest(content []byte) string {
	digest := sha256Sum(content)
	const digits = "0123456789abcdef"
	builder := strings.Builder{}
	for _, b := range digest {
		builder.WriteByte(digits[b>>4])
		builder.WriteByte(digits[b&0x0f])
	}
	return builder.String()
}

package sigv4

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCanonicalRequestSortsAndEncodes(t *testing.T) {
	target, err := url.Parse("https://s3.example.com/bucket/object%20key?b=2&a=1&a=0")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	request := &http.Request{
		Method: http.MethodPut,
		URL:    target,
		Host:   "s3.example.com",
		Header: http.Header{"Content-Type": []string{"text/plain"}},
	}
	request.Header.Set("X-Amz-Date", "20150830T123600Z")
	canonical := CanonicalRequest(request, EmptyPayloadHash)
	expected := strings.Join([]string{
		"PUT",
		"/bucket/object%20key",
		"a=0&a=1&b=2",
		"content-type:text/plain",
		"host:s3.example.com",
		"x-amz-date:20150830T123600Z",
		"",
		"content-type;host;x-amz-date",
		EmptyPayloadHash,
	}, "\n")
	if canonical != expected {
		t.Fatalf("canonical request mismatch:\n got %q\nwant %q", canonical, expected)
	}
}

func TestSignIsDeterministicAndCoversHeaders(t *testing.T) {
	build := func() *http.Request {
		target, _ := url.Parse("https://s3.example.com/bucket/key")
		return &http.Request{
			Method: http.MethodPut,
			URL:    target,
			Host:   "s3.example.com",
			Header: http.Header{"X-Amz-Content-Sha256": []string{EmptyPayloadHash}},
		}
	}
	signedAt := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	credentials := Credentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "secret", SessionToken: "token"}
	first := build()
	Sign(first, credentials, "us-east-1", "s3", signedAt)
	second := build()
	Sign(second, credentials, "us-east-1", "s3", signedAt)

	if first.Header.Get("Authorization") != second.Header.Get("Authorization") {
		t.Fatal("signing must be deterministic for the same inputs")
	}
	authorization := first.Header.Get("Authorization")
	for _, fragment := range []string{
		"Credential=AKIDEXAMPLE/20260304/us-east-1/s3/aws4_request",
		"SignedHeaders=host;x-amz-content-sha256;x-amz-date;x-amz-security-token",
		"Signature=",
	} {
		if !strings.Contains(authorization, fragment) {
			t.Fatalf("authorization %q missing %q", authorization, fragment)
		}
	}
	if first.Header.Get("X-Amz-Date") != "20260304T050607Z" {
		t.Fatalf("amz date = %s", first.Header.Get("X-Amz-Date"))
	}
	if first.Header.Get("X-Amz-Security-Token") != "token" {
		t.Fatal("session token missing")
	}

	// Changing the body hash must change the signature.
	changed := build()
	changed.Header.Set("X-Amz-Content-Sha256", "abc123")
	Sign(changed, credentials, "us-east-1", "s3", signedAt)
	if changed.Header.Get("Authorization") == authorization {
		t.Fatal("signature must cover the payload hash")
	}
}

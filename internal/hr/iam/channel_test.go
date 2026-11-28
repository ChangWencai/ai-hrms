package iam

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestAliyunSMSSendsSignedRequest 验证阿里云短信的请求参数与签名。
func TestAliyunSMSSendsSignedRequest(t *testing.T) {
	var captured url.Values
	var sawAuthHeader bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		captured = r.PostForm
		sawAuthHeader = r.Header.Get("Authorization") != ""
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Code":"OK","Message":"OK","RequestId":"req-1"}`))
	}))
	defer server.Close()

	sender, err := NewAliyunSMS(AliyunSMSConfig{
		Endpoint: server.URL, AccessKeyID: "ak-id", AccessKeySecret: "ak-secret",
		SignName: "测试签名", TemplateCode: "SMS_123",
		Now: func() time.Time { return time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewAliyunSMS: %v", err)
	}
	if err := sender.SendVerificationCode(context.Background(), "13800000000", "123456", "login"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if sawAuthHeader {
		t.Error("aliyun rpc uses query signature, not Authorization header")
	}
	// 关键参数齐备。
	for _, key := range []string{"AccessKeyId", "Action", "Signature", "SignatureMethod", "SignatureNonce", "Timestamp", "PhoneNumbers", "SignName", "TemplateCode", "TemplateParam"} {
		if captured.Get(key) == "" {
			t.Fatalf("missing param %s", key)
		}
	}
	if captured.Get("Action") != "SendSms" {
		t.Fatalf("action = %q", captured.Get("Action"))
	}
	if captured.Get("PhoneNumbers") != "13800000000" {
		t.Fatalf("phone = %q", captured.Get("PhoneNumbers"))
	}
	if captured.Get("SignatureMethod") != "HMAC-SHA1" {
		t.Fatalf("signatureMethod = %q", captured.Get("SignatureMethod"))
	}
	// 模板参数必须携带验证码。
	var templateParam map[string]string
	if err := json.Unmarshal([]byte(captured.Get("TemplateParam")), &templateParam); err != nil {
		t.Fatalf("template param: %v", err)
	}
	if templateParam["code"] != "123456" {
		t.Fatalf("template code = %q", templateParam["code"])
	}
}

// TestAliyunSMSRejectsNonOK 验证网关业务失败被识别为错误。
func TestAliyunSMSRejectsNonOK(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Code":"isv.BUSINESS_LIMIT_CONTROL","Message":"limit"}`))
	}))
	defer server.Close()
	sender, _ := NewAliyunSMS(AliyunSMSConfig{
		Endpoint: server.URL, AccessKeyID: "a", AccessKeySecret: "b",
		SignName: "s", TemplateCode: "t",
	})
	if err := sender.SendVerificationCode(context.Background(), "13800000000", "1", "login"); err == nil {
		t.Fatal("expected error for non-OK code")
	}
}

// TestNewAliyunSMSRequiresCredentials 验证缺少凭据时构造失败。
func TestNewAliyunSMSRequiresCredentials(t *testing.T) {
	if _, err := NewAliyunSMS(AliyunSMSConfig{SignName: "s", TemplateCode: "t"}); err == nil {
		t.Fatal("expected error when access keys missing")
	}
	if _, err := NewAliyunSMS(AliyunSMSConfig{AccessKeyID: "a", AccessKeySecret: "b"}); err == nil {
		t.Fatal("expected error when sign/template missing")
	}
}

// TestSMTPMailerBuildsMessage 验证邮件信封字段与主题编码。
func TestSMTPMailerBuildsMessage(t *testing.T) {
	mailer, err := NewSMTPMailer(SMTPConfig{
		Addr: "smtp.qq.com:465", Username: "u@qq.com", Password: "authcode",
		From: "u@qq.com", FromName: "AI 助手",
	})
	if err != nil {
		t.Fatalf("NewSMTPMailer: %v", err)
	}
	message := mailer.buildMessage("to@example.com", "邮箱验证码", "验证码 123456")
	for _, want := range []string{"From: ", "To: to@example.com", "Subject: ", "MIME-Version: 1.0", "Content-Type: text/plain; charset=UTF-8", "验证码 123456"} {
		if !strings.Contains(message, want) {
			t.Fatalf("message missing %q", want)
		}
	}
}

// TestSMTPMailerRequiresAddress 验证缺少地址时构造失败。
func TestSMTPMailerRequiresAddress(t *testing.T) {
	if _, err := NewSMTPMailer(SMTPConfig{From: "a@b.c"}); err == nil {
		t.Fatal("expected error without address")
	}
	if _, err := NewSMTPMailer(SMTPConfig{Addr: "smtp.qq.com:465"}); err == nil {
		t.Fatal("expected error without from")
	}
	if _, err := NewSMTPMailer(SMTPConfig{Addr: "smtp.qq.com", From: "a@b.c"}); err == nil {
		t.Fatal("expected error when address has no port")
	}
}

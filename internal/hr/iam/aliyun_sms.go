package iam

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// AliyunSMS sends verification codes through Alibaba Cloud dysmsapi.
//
// 使用阿里云 RPC 风格签名(HMAC-SHA1),按官方规范对参数做 RFC3986 编码后
// 组成待签字符串。不引入官方 SDK,避免为单一能力增加大依赖。
type AliyunSMS struct {
	endpoint        string
	accessKeyID     string
	accessKeySecret string
	signName        string
	templateCode    string
	regionID        string
	client          *http.Client
	now             func() time.Time
}

// AliyunSMSConfig configures the Alibaba Cloud SMS sender.
type AliyunSMSConfig struct {
	Endpoint        string
	AccessKeyID     string
	AccessKeySecret string
	SignName        string
	TemplateCode    string
	RegionID        string
	HTTPClient      *http.Client
	Now             func() time.Time
}

// NewAliyunSMS builds the Alibaba Cloud SMS sender.
func NewAliyunSMS(config AliyunSMSConfig) (*AliyunSMS, error) {
	if strings.TrimSpace(config.AccessKeyID) == "" || strings.TrimSpace(config.AccessKeySecret) == "" {
		return nil, errors.New("aliyun sms requires access key id and secret")
	}
	if strings.TrimSpace(config.SignName) == "" || strings.TrimSpace(config.TemplateCode) == "" {
		return nil, errors.New("aliyun sms requires sign name and template code")
	}
	endpoint := strings.TrimSpace(config.Endpoint)
	if endpoint == "" {
		endpoint = "https://dysmsapi.aliyuncs.com"
	}
	region := strings.TrimSpace(config.RegionID)
	if region == "" {
		region = "cn-hangzhou"
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	now := config.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &AliyunSMS{
		endpoint: endpoint, accessKeyID: strings.TrimSpace(config.AccessKeyID),
		accessKeySecret: strings.TrimSpace(config.AccessKeySecret),
		signName:        strings.TrimSpace(config.SignName),
		templateCode:    strings.TrimSpace(config.TemplateCode),
		regionID:        region, client: client, now: now,
	}, nil
}

// SendVerificationCode sends one verification code SMS.
func (s *AliyunSMS) SendVerificationCode(ctx context.Context, phone, code, purpose string) error {
	params := map[string]string{
		"AccessKeyId":      s.accessKeyID,
		"Action":           "SendSms",
		"Format":           "JSON",
		"RegionId":         s.regionID,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureNonce":   fmt.Sprintf("%d", s.now().UnixNano()),
		"SignatureVersion": "1.0",
		"Timestamp":        s.now().Format("2006-01-02T15:04:05Z"),
		"Version":          "2017-05-25",
		"PhoneNumbers":     strings.TrimSpace(phone),
		"SignName":         s.signName,
		"TemplateCode":     s.templateCode,
		"TemplateParam":    buildTemplateParam(code, purpose),
	}
	params["Signature"] = s.sign(params)
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint+"/", strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("could not build sms request")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := s.client.Do(request)
	if err != nil {
		return errors.New("sms gateway is unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("sms gateway returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Code      string `json:"Code"`
		Message   string `json:"Message"`
		RequestID string `json:"RequestId"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return errors.New("sms gateway returned an invalid payload")
	}
	if result.Code != "OK" {
		// 不回传完整响应体,避免把密钥相关诊断信息写进调用链日志。
		return fmt.Errorf("sms delivery rejected: %s", result.Code)
	}
	return nil
}

// buildTemplateParam renders the template variables. 阿里云模板普遍使用 code 变量。
func buildTemplateParam(code, purpose string) string {
	payload, _ := json.Marshal(map[string]string{"code": code})
	_ = purpose
	return string(payload)
}

// sign computes the Aliyun RPC signature for the given parameters.
func (s *AliyunSMS) sign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		if key == "Signature" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, aliyunPercentEncode(key)+"="+aliyunPercentEncode(params[key]))
	}
	canonical := strings.Join(pairs, "&")
	stringToSign := http.MethodPost + "&" + aliyunPercentEncode("/") + "&" + aliyunPercentEncode(canonical)
	mac := hmac.New(sha1.New, []byte(s.accessKeySecret+"&"))
	mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// aliyunPercentEncode applies the RFC3986 encoding required by Aliyun RPC.
func aliyunPercentEncode(value string) string {
	encoded := url.QueryEscape(value)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

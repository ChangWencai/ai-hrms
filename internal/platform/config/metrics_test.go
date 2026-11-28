package config

import (
	"encoding/base64"
	"testing"
)

// baseTestEnvironment sets the minimum secrets the loader requires.
func baseTestEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("HR_JWT_SIGNING_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_LOOKUP_HMAC_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_DB_DRIVER", DriverSQLite)
	t.Setenv("HR_CACHE_DRIVER", DriverMemory)
	t.Setenv("HR_BROKER_DRIVER", DriverMemory)
}

// TestMetricsAndModeConfiguration verifies the observability settings read from
// the environment. Without these, the go-zero inner server never starts and
// /metrics is unreachable, leaving dashboards and alerts with no data.
func TestMetricsAndModeConfiguration(t *testing.T) {
	baseTestEnvironment(t)
	t.Setenv("HR_METRICS_ENABLED", "true")
	t.Setenv("HR_METRICS_ADDR", "127.0.0.1:16061")
	t.Setenv("HR_SERVICE_MODE", "pro")
	// pro 模式要求真实邮件与短信通道(否则验证码只写日志,用户收不到)。
	t.Setenv("HR_SMTP_ADDR", "smtp.example.com:587")
	t.Setenv("HR_SMTP_FROM", "noreply@example.com")
	t.Setenv("HR_SMS_PROVIDER", "aliyun")
	t.Setenv("HR_SMS_ACCESS_KEY_ID", "ak-test")
	t.Setenv("HR_SMS_ACCESS_KEY_SECRET", "sk-test")
	t.Setenv("HR_SMS_SIGN_NAME", "测试签名")
	t.Setenv("HR_SMS_TEMPLATE_CODE", "SMS_1")

	cfg, err := FromEnvironment(false)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !cfg.MetricsEnabled {
		t.Fatal("metrics must be enabled when HR_METRICS_ENABLED=true")
	}
	if cfg.MetricsAddress != "127.0.0.1:16061" {
		t.Fatalf("metrics address = %q", cfg.MetricsAddress)
	}
	if cfg.ServiceMode != "pro" {
		t.Fatalf("service mode = %q", cfg.ServiceMode)
	}

	// An explicit disable wins, and a blank mode falls back to development.
	t.Setenv("HR_METRICS_ENABLED", "false")
	t.Setenv("HR_SERVICE_MODE", "")
	cfg, err = FromEnvironment(false)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.MetricsEnabled {
		t.Fatal("metrics must be disabled when HR_METRICS_ENABLED=false")
	}
	if cfg.ServiceMode != "dev" {
		t.Fatalf("default service mode = %q, want dev", cfg.ServiceMode)
	}
}

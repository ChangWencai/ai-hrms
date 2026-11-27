package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func setRequiredSecrets(t *testing.T) {
	t.Helper()
	t.Setenv("HR_JWT_SIGNING_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_LOOKUP_HMAC_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
}

func TestWorkerConfigurationUsesWorkerCredentialsAndAddress(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_MYSQL_USER", "")
	t.Setenv("HR_API_PASSWORD", "")
	t.Setenv("HR_WORKER_PASSWORD", "worker-secret")
	t.Setenv("HR_HTTP_ADDR", "invalid")
	t.Setenv("HR_WORKER_HTTP_ADDR", "127.0.0.1:18081")
	t.Setenv("REDIS_PASSWORD", "redis-secret")
	t.Setenv("NATS_TOKEN", "nats-secret")

	cfg, err := FromEnvironment(true)
	if err != nil {
		t.Fatalf("FromEnvironment(true) error = %v", err)
	}
	if cfg.MySQLUser != "hr_worker" {
		t.Fatalf("MySQLUser = %q, want hr_worker", cfg.MySQLUser)
	}
	if cfg.MySQLPassword != "worker-secret" {
		t.Fatalf("MySQLPassword does not use the worker credential")
	}
	if cfg.HTTPAddress != "127.0.0.1:18081" {
		t.Fatalf("HTTPAddress = %q, want worker health address", cfg.HTTPAddress)
	}
	// 未显式设置 HR_CONSUMER_ROLE 时,worker 进程必须默认为消费事件。
	// 若沿用 API 默认值,进程会正常启动且探针就绪,却不消费任何事件。
	if cfg.Runtime.ConsumerRole != "worker" {
		t.Fatalf("ConsumerRole = %q, want worker", cfg.Runtime.ConsumerRole)
	}
}

// TestAPIDefaultsToAPIConsumerRole 确保 API 进程默认不消费事件,避免与
// worker 双重订阅造成重复消费。
// TestDevMailboxRejectedInProduction 确保生产模式不能启用开发信箱:
// 该信箱会把验证码与邀请令牌明文写入日志。
func TestDevMailboxRejectedInProduction(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_API_PASSWORD", "api-secret")
	t.Setenv("REDIS_PASSWORD", "redis-secret")
	t.Setenv("NATS_TOKEN", "nats-secret")
	t.Setenv("HR_DEV_MAILBOX", "1")
	t.Setenv("HR_SERVICE_MODE", "pro")
	if _, err := FromEnvironment(false); err == nil {
		t.Fatal("生产模式启用开发信箱必须被拒绝")
	}
	// 开发模式下允许,便于本地联调。
	t.Setenv("HR_SERVICE_MODE", "dev")
	if _, err := FromEnvironment(false); err != nil {
		t.Fatalf("开发模式不应被拒绝: %v", err)
	}
}

func TestAPIDefaultsToAPIConsumerRole(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_API_PASSWORD", "api-secret")
	t.Setenv("REDIS_PASSWORD", "redis-secret")
	t.Setenv("NATS_TOKEN", "nats-secret")
	cfg, err := FromEnvironment(false)
	if err != nil {
		t.Fatalf("FromEnvironment(false) error = %v", err)
	}
	if cfg.Runtime.ConsumerRole != "api" {
		t.Fatalf("ConsumerRole = %q, want api", cfg.Runtime.ConsumerRole)
	}
}

func TestEmbeddedProfileNeedsNoInfrastructureCredentials(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_DB_DRIVER", "sqlite")
	t.Setenv("HR_SQLITE_PATH", ".local/test.db")
	t.Setenv("HR_CACHE_DRIVER", "memory")
	t.Setenv("HR_BROKER_DRIVER", "memory")
	t.Setenv("HR_API_PASSWORD", "")
	t.Setenv("REDIS_PASSWORD", "")
	t.Setenv("NATS_TOKEN", "")

	cfg, err := FromEnvironment(false)
	if err != nil {
		t.Fatalf("FromEnvironment(false) error = %v", err)
	}
	if cfg.DBDriver != DriverSQLite || cfg.CacheDriver != DriverMemory || cfg.BrokerDriver != DriverMemory {
		t.Fatalf("embedded drivers not selected: %+v", cfg)
	}
}

func TestMissingSigningKeyFailsClosed(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_JWT_SIGNING_KEY", "")
	if _, err := FromEnvironment(false); err == nil || !strings.Contains(err.Error(), "HR_JWT_SIGNING_KEY") {
		t.Fatalf("FromEnvironment() error = %v, want signing key failure", err)
	}
}

func TestInvalidEncryptionKeyLengthFailsClosed(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 16)))
	if _, err := FromEnvironment(false); err == nil {
		t.Fatal("FromEnvironment() accepted a 16-byte encryption key")
	}
}

func TestDurationsAndDriversAreParsed(t *testing.T) {
	setRequiredSecrets(t)
	t.Setenv("HR_DB_DRIVER", "sqlite")
	t.Setenv("HR_CACHE_DRIVER", "memory")
	t.Setenv("HR_BROKER_DRIVER", "memory")
	t.Setenv("HR_ACCESS_TOKEN_TTL", "45m")
	t.Setenv("HR_NODE_ID", "12")
	t.Setenv("HR_MODEL_PROVIDER", "mock")

	cfg, err := FromEnvironment(false)
	if err != nil {
		t.Fatalf("FromEnvironment() error = %v", err)
	}
	if cfg.Security.AccessTokenTTL != 45*time.Minute {
		t.Fatalf("AccessTokenTTL = %v, want 45m", cfg.Security.AccessTokenTTL)
	}
	if cfg.NodeID != 12 {
		t.Fatalf("NodeID = %d, want 12", cfg.NodeID)
	}
}

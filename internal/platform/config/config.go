// Package config reads and validates process configuration from the
// environment. Secrets are required and never defaulted; driver switches allow
// an embedded local profile (SQLite, in-process cache and broker) for
// development and tests while production keeps MySQL, Redis and NATS.
package config

import (
	"encoding/base64"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Driver names supported by the process.
const (
	DriverMySQL  = "mysql"
	DriverSQLite = "sqlite"
	DriverRedis  = "redis"
	DriverMemory = "memory"
	DriverNATS   = "nats"
)

// Config is the validated process configuration.
type Config struct {
	HTTPAddress    string
	GRPCAddress    string
	WebhookOrigins []string
	DBDriver       string
	MySQLAddress   string
	MySQLUser      string
	MySQLPassword  string
	MySQLDatabase  string
	SQLitePath     string
	StorageDir     string
	CacheDriver    string
	RedisAddress   string
	RedisPassword  string
	BrokerDriver   string
	NATSAddress    string
	NATSToken      string
	OTLPEndpoint   string
	OTELSampleRate float64
	// MetricsEnabled exposes the go-zero observability endpoint (/metrics, healthz).
	MetricsEnabled bool
	MetricsAddress string
	// ServiceMode selects go-zero service mode: dev, test, rt, pre or pro.
	ServiceMode string
	// AIConversationRetentionDays is the conversation retention window in days;
	// zero disables expiry, so conversations are kept until manually removed.
	AIConversationRetentionDays int
	NodeID                      uint16
	PublicBaseURL               string
	WebPublicOrigin             string
	CORSOrigins                 []string
	Security                    Security
	ObjectStore                 ObjectStore
	Vector                      VectorStore
	Model                       ModelGateway
	Mail                        Mail
	SMS                         SMS
	Runtime                     Runtime
	DevMailbox                  bool
	PlatformBootstrapPhone      string
}

// Mail holds outbound SMTP settings for invitations and email verification codes.
type Mail struct {
	SMTPAddr string
	Username string
	Password string
	From     string
	FromName string
	UseTLS   bool
}

// SMS holds outbound SMS settings. Currently supports Alibaba Cloud (dysmsapi).
type SMS struct {
	Provider               string
	Endpoint               string
	AccessKeyID            string
	AccessKeySecret        string
	SignName               string
	TemplateCode           string
	OnboardingTemplateCode string
	RegionID               string
}

// Security holds key material and token lifetimes.
type Security struct {
	SigningKey          []byte
	EncryptionKey       []byte
	LookupKey           []byte
	AccessTokenTTL      time.Duration
	RefreshTokenTTL     time.Duration
	VerificationCodeTTL time.Duration
	DevVerificationCode string
}

// Development and bootstrap switches.
// (defined on Config below)

// ObjectStore configures the S3-compatible document store.
type ObjectStore struct {
	// Driver selects the document store: "fs", "s3", or "" (auto: s3 when an
	// endpoint and access key are both present). The no-Docker development
	// profile sets "fs" because the default endpoint and generated S3 key would
	// otherwise always select S3 with no server running.
	Driver       string
	Endpoint     string
	Region       string
	Bucket       string
	AccessKey    string
	SecretKey    string
	UsePathStyle bool
	UploadTTL    time.Duration
}

// VectorStore configures the Qdrant vector index.
type VectorStore struct {
	Address    string
	APIKey     string
	Collection string
}

// ModelGateway configures the LLM and embedding provider.
type ModelGateway struct {
	Provider        string
	BaseURL         string
	APIKey          string
	Name            string
	Timeout         time.Duration
	EmbeddingModel  string
	EmbeddingDim    int
	MaxOutputTokens int
	// ThinkingMode is "enabled", "disabled" or "" (omit). Empty by default so
	// plain OpenAI-compatible providers keep working; DeepSeek defaults to
	// thinking on, so it must be set to "disabled".
	ThinkingMode string
}

// Runtime holds execution limits for background processing.
type Runtime struct {
	OutboxInterval time.Duration
	RunBatchSize   int
	// ConsumerRole decides which process registers event consumers:
	// "api" (default), "worker" or "both". Local development runs a single API
	// process, production usually dedicates the worker to consumption.
	ConsumerRole string

	// RetentionInterval controls how often expired data is purged.
	RetentionInterval time.Duration
}

// FromEnvironment builds and validates configuration. Worker mode selects the
// worker database account and health address.
// defaultConsumerRole 决定未显式设置 HR_CONSUMER_ROLE 时的默认消费角色。
//
// worker 进程的语义就是消费事件:如果沿用 API 的默认值 api,
// 进程会正常启动、/readyz 也会就绪,却完全不消费事件——容器编排下
// 这种「看起来健康但什么都不做」的部署很难被发现。
func defaultConsumerRole(worker bool) string {
	if worker {
		return "worker"
	}
	return "api"
}

func FromEnvironment(worker bool) (Config, error) {
	user := value("HR_MYSQL_USER", "hr_api")
	address := value("HR_HTTP_ADDR", "127.0.0.1:18080")
	if worker {
		address = value("HR_WORKER_HTTP_ADDR", "127.0.0.1:18081")
		if os.Getenv("HR_MYSQL_USER") == "" {
			user = "hr_worker"
		}
	}
	cfg := Config{
		HTTPAddress:   address,
		DBDriver:      strings.ToLower(value("HR_DB_DRIVER", DriverMySQL)),
		MySQLAddress:  value("HR_MYSQL_ADDR", "127.0.0.1:13306"),
		MySQLUser:     user,
		MySQLDatabase: value("HR_MYSQL_DATABASE", "hrms"),
		SQLitePath:    value("HR_SQLITE_PATH", ".local/hrms.db"),
		StorageDir:    value("HR_STORAGE_DIR", ".local/storage"),
		CacheDriver:   strings.ToLower(value("HR_CACHE_DRIVER", DriverRedis)),
		RedisAddress:  value("HR_REDIS_ADDR", "127.0.0.1:16379"),
		BrokerDriver:  strings.ToLower(value("HR_BROKER_DRIVER", DriverNATS)),
		NATSAddress:   value("HR_NATS_ADDR", "nats://127.0.0.1:14222"),
		OTLPEndpoint:  value("HR_OTEL_ENDPOINT", "127.0.0.1:14317"),
		PublicBaseURL: value("HR_PUBLIC_BASE_URL", "http://127.0.0.1:18080"),
		CORSOrigins:   splitList(value("HR_CORS_ORIGINS", "http://127.0.0.1:5173,http://localhost:5173")),
	}
	cfg.WebPublicOrigin = value("HR_WEB_PUBLIC_ORIGIN", "")
	cfg.WebhookOrigins = splitList(os.Getenv("HR_WEBHOOK_ALLOWED_ORIGINS"))
	cfg.GRPCAddress = value("HR_GRPC_ADDR", "")
	passwordKey := "HR_API_PASSWORD"
	if worker {
		passwordKey = "HR_WORKER_PASSWORD"
	}
	cfg.MySQLPassword = value("HR_MYSQL_PASSWORD", os.Getenv(passwordKey))
	cfg.RedisPassword = os.Getenv("REDIS_PASSWORD")
	cfg.NATSToken = os.Getenv("NATS_TOKEN")

	// Each process must use a distinct Snowflake node id: the API and the worker
	// otherwise share the same 10-bit node field and can mint identical primary
	// keys in the same millisecond.
	nodeID, err := nodeIDFromEnvironment(worker)
	if err != nil {
		return Config{}, err
	}
	cfg.NodeID = nodeID

	cfg.OTELSampleRate = sampleRate("HR_OTEL_SAMPLE_RATE", 1)
	cfg.MetricsEnabled = jsonBool("HR_METRICS_ENABLED", true)
	cfg.MetricsAddress = value("HR_METRICS_ADDR", "127.0.0.1:16060")
	cfg.ServiceMode = value("HR_SERVICE_MODE", "dev")
	cfg.AIConversationRetentionDays = positiveInt("HR_AI_CONVERSATION_RETENTION_DAYS", 180)
	if err := cfg.populateSecurity(); err != nil {
		return Config{}, err
	}
	cfg.populateObjectStore()
	cfg.populateVectorStore()
	cfg.populateModel()
	cfg.Runtime = Runtime{
		OutboxInterval:    seconds("HR_OUTBOX_INTERVAL", 5),
		RetentionInterval: seconds("HR_RETENTION_INTERVAL", 600),
		ConsumerRole:      strings.ToLower(value("HR_CONSUMER_ROLE", defaultConsumerRole(worker))),
		RunBatchSize:      integer("HR_RUN_BATCH_SIZE", 20),
	}
	cfg.DevMailbox = boolean("HR_DEV_MAILBOX", false)
	cfg.Mail = Mail{
		SMTPAddr: value("HR_SMTP_ADDR", ""),
		Username: os.Getenv("HR_SMTP_USERNAME"),
		Password: os.Getenv("HR_SMTP_PASSWORD"),
		From:     value("HR_SMTP_FROM", ""),
		FromName: value("HR_SMTP_FROM_NAME", "AI Native HR"),
		UseTLS:   boolean("HR_SMTP_USE_TLS", true),
	}
	cfg.SMS = SMS{
		Provider:               strings.ToLower(value("HR_SMS_PROVIDER", "")),
		Endpoint:               value("HR_SMS_ENDPOINT", "https://dysmsapi.aliyuncs.com"),
		AccessKeyID:            os.Getenv("HR_SMS_ACCESS_KEY_ID"),
		AccessKeySecret:        os.Getenv("HR_SMS_ACCESS_KEY_SECRET"),
		SignName:               value("HR_SMS_SIGN_NAME", ""),
		TemplateCode:           value("HR_SMS_TEMPLATE_CODE", ""),
		OnboardingTemplateCode: value("HR_SMS_ONBOARDING_TEMPLATE_CODE", ""),
		RegionID:               value("HR_SMS_REGION_ID", "cn-hangzhou"),
	}
	cfg.PlatformBootstrapPhone = os.Getenv("HR_PLATFORM_BOOTSTRAP_PHONE")

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) populateSecurity() error {
	signingKey, err := decodeKey("HR_JWT_SIGNING_KEY")
	if err != nil {
		return err
	}
	if len(signingKey) < 32 {
		return errors.New("HR_JWT_SIGNING_KEY must decode to at least 32 bytes. Run make init")
	}
	encryptionKey, err := decodeKey("HR_ENCRYPTION_KEY")
	if err != nil {
		return err
	}
	if len(encryptionKey) != 32 {
		return errors.New("HR_ENCRYPTION_KEY must decode to exactly 32 bytes. Run make init")
	}
	lookupKey, err := decodeKey("HR_LOOKUP_HMAC_KEY")
	if err != nil {
		return err
	}
	if len(lookupKey) < 16 {
		return errors.New("HR_LOOKUP_HMAC_KEY must decode to at least 16 bytes. Run make init")
	}
	c.Security = Security{
		SigningKey:          signingKey,
		EncryptionKey:       encryptionKey,
		LookupKey:           lookupKey,
		AccessTokenTTL:      duration("HR_ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:     duration("HR_REFRESH_TOKEN_TTL", 720*time.Hour),
		VerificationCodeTTL: duration("HR_VERIFICATION_CODE_TTL", 10*time.Minute),
		DevVerificationCode: os.Getenv("HR_DEV_VERIFICATION_CODE"),
	}
	return nil
}

func (c *Config) populateObjectStore() {
	c.ObjectStore = ObjectStore{
		Driver:       normaliseStorageDriver(value("HR_STORAGE_DRIVER", "")),
		Endpoint:     value("HR_S3_ENDPOINT", "http://127.0.0.1:18333"),
		Region:       value("HR_S3_REGION", "us-east-1"),
		Bucket:       value("HR_S3_BUCKET", "hrms-knowledge"),
		AccessKey:    value("HR_S3_ACCESS_KEY", os.Getenv("S3_ACCESS_KEY")),
		SecretKey:    value("HR_S3_SECRET_KEY", os.Getenv("S3_SECRET_KEY")),
		UsePathStyle: boolean("HR_S3_USE_PATH_STYLE", true),
		UploadTTL:    duration("HR_S3_UPLOAD_TTL", 15*time.Minute),
	}
}

func (c *Config) populateVectorStore() {
	c.Vector = VectorStore{
		Address:    value("HR_QDRANT_ADDR", "127.0.0.1:16333"),
		APIKey:     value("HR_QDRANT_API_KEY", os.Getenv("QDRANT_API_KEY")),
		Collection: value("HR_QDRANT_COLLECTION", "hr_knowledge"),
	}
}

func (c *Config) populateModel() {
	c.Model = ModelGateway{
		Provider:        strings.ToLower(value("HR_MODEL_PROVIDER", "mock")),
		BaseURL:         os.Getenv("HR_MODEL_BASE_URL"),
		APIKey:          os.Getenv("HR_MODEL_API_KEY"),
		Name:            value("HR_MODEL_NAME", "hr-chat"),
		Timeout:         duration("HR_MODEL_TIMEOUT", 45*time.Second),
		EmbeddingModel:  value("HR_EMBEDDING_MODEL", "local-hash"),
		EmbeddingDim:    integer("HR_EMBEDDING_DIM", 256),
		MaxOutputTokens: nonNegativeInteger("HR_MODEL_MAX_OUTPUT_TOKENS", 1024),
		ThinkingMode:    normaliseThinking(value("HR_MODEL_THINKING", "")),
	}
}

func (c *Config) validate() error {
	switch c.DBDriver {
	case DriverSQLite:
		if c.SQLitePath == "" {
			return errors.New("HR_SQLITE_PATH is required for the sqlite driver")
		}
	case DriverMySQL:
		if _, _, err := net.SplitHostPort(c.MySQLAddress); err != nil {
			return errors.New("HR_MYSQL_ADDR must be host:port")
		}
		if c.MySQLPassword == "" {
			return errors.New("required local service credentials are missing. Run make init")
		}
		if c.MySQLUser == "" || c.MySQLDatabase == "" || strings.ContainsAny(c.MySQLDatabase, " ;'\"") {
			return errors.New("HR_MYSQL_DATABASE is invalid")
		}
	default:
		return errors.New("HR_DB_DRIVER must be mysql or sqlite")
	}
	switch c.CacheDriver {
	case DriverMemory:
	case DriverRedis:
		if _, _, err := net.SplitHostPort(c.RedisAddress); err != nil {
			return errors.New("HR_REDIS_ADDR must be host:port")
		}
		if c.RedisPassword == "" {
			return errors.New("required local service credentials are missing. Run make init")
		}
	default:
		return errors.New("HR_CACHE_DRIVER must be redis or memory")
	}
	switch c.BrokerDriver {
	case DriverMemory:
	case DriverNATS:
		if !strings.HasPrefix(c.NATSAddress, "nats://") {
			return errors.New("HR_NATS_ADDR must start with nats://")
		}
		if c.NATSToken == "" {
			return errors.New("required local service credentials are missing. Run make init")
		}
	default:
		return errors.New("HR_BROKER_DRIVER must be nats or memory")
	}
	if _, _, err := net.SplitHostPort(c.HTTPAddress); err != nil {
		return errors.New("service HTTP address must be host:port")
	}
	if _, err := ParsePort(c.HTTPAddress); err != nil {
		return err
	}
	if c.Model.EmbeddingDim < 8 || c.Model.EmbeddingDim > 4096 {
		return errors.New("HR_EMBEDDING_DIM must be between 8 and 4096")
	}
	if c.Model.Provider == "openai" && (c.Model.BaseURL == "" || c.Model.APIKey == "") {
		return errors.New("openai model provider requires HR_MODEL_BASE_URL and HR_MODEL_API_KEY")
	}
	// 开发信箱会把验证码与邀请令牌明文写入日志。生产模式下一旦误开,
	// 任何能读日志的人都能直接接管账号,因此在启动阶段直接拒绝。
	if c.DevMailbox && strings.EqualFold(strings.TrimSpace(c.ServiceMode), "pro") {
		return errors.New("HR_DEV_MAILBOX must be disabled when HR_SERVICE_MODE is pro")
	}
	if strings.EqualFold(strings.TrimSpace(c.ServiceMode), "pro") {
		// 生产模式下没有真实邮件/短信通道时,注册验证码与邀请邮件只写日志,
		// 用户收不到,但服务照常运行——这类静默失败必须在启动阶段拦住。
		if c.Mail.SMTPAddr == "" {
			return errors.New("HR_SMTP_ADDR is required when HR_SERVICE_MODE is pro")
		}
		if c.Mail.From == "" {
			return errors.New("HR_SMTP_FROM is required when HR_SERVICE_MODE is pro")
		}
		if c.SMS.Provider == "" {
			return errors.New("HR_SMS_PROVIDER is required when HR_SERVICE_MODE is pro")
		}
		if c.SMS.AccessKeyID == "" || c.SMS.AccessKeySecret == "" {
			return errors.New("HR_SMS_ACCESS_KEY_ID and HR_SMS_ACCESS_KEY_SECRET are required when HR_SERVICE_MODE is pro")
		}
		if c.SMS.SignName == "" || c.SMS.TemplateCode == "" {
			return errors.New("HR_SMS_SIGN_NAME and HR_SMS_TEMPLATE_CODE are required when HR_SERVICE_MODE is pro")
		}
	}
	return nil
}

func value(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func decodeKey(key string) ([]byte, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return nil, errors.New(key + " is required. Run make init")
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) == 0 {
		return nil, errors.New(key + " must be standard base64")
	}
	return decoded, nil
}

// normaliseStorageDriver keeps only fs/s3; anything else means "auto".
func normaliseStorageDriver(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fs":
		return "fs"
	case "s3":
		return "s3"
	default:
		return ""
	}
}

// normaliseThinking keeps only enabled/disabled; anything else means "omit".
func normaliseThinking(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "enabled":
		return "enabled"
	case "disabled":
		return "disabled"
	default:
		return ""
	}
}

func duration(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func seconds(key string, fallback int) time.Duration {
	return time.Duration(integer(key, fallback)) * time.Second
}

// nonNegativeInteger parses an integer that accepts 0. It exists for settings
// where 0 is a meaningful value (e.g. "omit max_tokens"), unlike integer where
// 0 falls back to the default.
func nonNegativeInteger(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func integer(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func sampleRate(key string, fallback float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || parsed < 0 || parsed > 1 {
		return fallback
	}
	return parsed
}

func boolean(key string, fallback bool) bool {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return parsed
}

func splitList(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func parseNodeID(raw string) (uint16, error) {
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 || parsed > 1023 {
		return 0, errors.New("HR_NODE_ID must be between 0 and 1023")
	}
	return uint16(parsed), nil
}

func nodeIDFromEnvironment(worker bool) (uint16, error) {
	if raw := os.Getenv("HR_POD_ORDINAL"); raw != "" {
		// StatefulSet ordinals are unique within one role. Reserve disjoint
		// ranges for API and worker replicas that write to the same database.
		ordinal, err := strconv.ParseUint(raw, 10, 9)
		if err != nil {
			return 0, errors.New("HR_POD_ORDINAL must be between 0 and 511")
		}
		if worker {
			ordinal += 512
		}
		return uint16(ordinal), nil
	}
	if worker {
		return parseNodeID(value("HR_WORKER_NODE_ID", "2"))
	}
	return parseNodeID(value("HR_NODE_ID", "1"))
}

// ParsePort validates an address port.
func ParsePort(address string) (int, error) {
	_, raw, err := net.SplitHostPort(address)
	if err != nil {
		return 0, errors.New("invalid HTTP address")
	}
	port, err := net.LookupPort("tcp", raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("HTTP port must be between 1 and 65535")
	}
	return port, nil
}

// ConnectTimeout bounds dependency connection attempts.
const ConnectTimeout = 3 * time.Second

// jsonBool parses a boolean environment value with a fallback.
func jsonBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

// positiveInt reads a non-negative integer, falling back when unset or invalid.
func positiveInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

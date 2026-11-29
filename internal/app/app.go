// Package app wires configuration, infrastructure clients and domain services
// into one process. API and worker entry points share this composition root.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/ai"
	"example.com/aihr/hrms/internal/analytics"
	"example.com/aihr/hrms/internal/billing"
	"example.com/aihr/hrms/internal/grpcserver"
	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/hr/org"
	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/hr/recruitment"
	"example.com/aihr/hrms/internal/hr/training"
	"example.com/aihr/hrms/internal/integration"
	"example.com/aihr/hrms/internal/knowledge"
	"example.com/aihr/hrms/internal/notification"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/blob"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/embedding"
	"example.com/aihr/hrms/internal/platform/guard"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/idgen"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/probes"
	"example.com/aihr/hrms/internal/platform/ratelimit"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/vectorstore"
	"example.com/aihr/hrms/internal/risk"
	"example.com/aihr/hrms/internal/workflow"
	"github.com/nats-io/nats.go"
	"github.com/zeromicro/go-zero/rest"
	"google.golang.org/grpc"
	"gorm.io/gorm"
)

// App is the process composition root.
type App struct {
	Config               config.Config
	Connections          *store.Connections
	DB                   *gorm.DB
	IDs                  *idgen.Generator
	Cipher               *secrets.Cipher
	Issuer               *auth.Issuer
	Sessions             auth.SessionStore
	Verifications        auth.VerificationStore
	LoginAttempts        auth.LoginAttemptStore
	Audit                *audit.Store
	Inbox                *inbox.Store
	Idempotency          *idempotency.Store
	Broker               messaging.Broker
	Publisher            messaging.Publisher
	Outbox               *outbox.Writer
	Relay                *outbox.Relay
	NATS                 *nats.Conn
	IAM                  *iam.Service
	IAMHandlers          *iam.Handlers
	Org                  *org.Service
	OrgHandlers          *org.Handlers
	Workflow             *workflow.Service
	WorkflowHandlers     *workflow.Handlers
	Employee             *employee.Service
	EmployeeHandlers     *employee.Handlers
	Attendance           *attendance.Service
	AttendanceHandlers   *attendance.Handlers
	Knowledge            *knowledge.Service
	KnowledgeHandlers    *knowledge.Handlers
	AI                   *ai.Service
	AIHandlers           *ai.Handlers
	Notification         *notification.Service
	NotificationHandlers *notification.Handlers
	Analytics            *analytics.Service
	AnalyticsHandlers    *analytics.Handlers
	RiskHandlers         *risk.Handlers
	BillingHandlers      *billing.Handlers
	IntegrationHandlers  *integration.Handlers
	Billing              *billing.Service
	Integration          *integration.Service
	Recruitment          *recruitment.Service
	RecruitmentHandlers  *recruitment.Handlers
	Payroll              *payroll.Service
	PayrollHandlers      *payroll.Handlers
	Performance          *performance.Service
	PerformanceHandlers  *performance.Handlers
	Training             *training.Service
	TrainingHandlers     *training.Handlers
	DevMailer            *iam.DevMailer
	consumersReady       bool
	consumersEnabled     bool
	log                  *slog.Logger
}

// New builds the application and opens its dependencies.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	if log == nil {
		log = slog.Default()
	}
	connections, err := store.Open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	application := &App{Config: cfg, Connections: connections, DB: connections.DB, log: log}
	success := false
	defer func() {
		if !success {
			_ = application.Close()
		}
	}()

	if cfg.DBDriver == config.DriverSQLite {
		if err := store.AutoMigrate(connections.DB, models()...); err != nil {
			return nil, err
		}
	}

	identifier, err := idgen.New(cfg.NodeID)
	if err != nil {
		return nil, errors.New("could not initialize the ID generator")
	}
	application.IDs = identifier
	cipher, err := secrets.New(cfg.Security.EncryptionKey, cfg.Security.LookupKey)
	if err != nil {
		return nil, errors.New("could not initialize field encryption")
	}
	application.Cipher = cipher
	issuer, err := auth.NewIssuer(cfg.Security.SigningKey, cfg.Security.AccessTokenTTL, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the token issuer")
	}
	application.Issuer = issuer

	switch cfg.CacheDriver {
	case config.DriverMemory:
		application.Sessions = auth.NewMemorySessionStore(time.Now)
		application.Verifications = auth.NewMemoryVerificationStore(time.Now)
		application.LoginAttempts = auth.NewMemoryLoginAttemptStore(time.Now)
	default:
		if connections.Redis == nil {
			return nil, errors.New("redis cache driver requires a redis connection")
		}
		sessionStore, err := auth.NewRedisSessionStore(connections.Redis)
		if err != nil {
			return nil, errors.New("could not initialize the session store")
		}
		verificationStore, err := auth.NewRedisVerificationStore(connections.Redis)
		if err != nil {
			return nil, errors.New("could not initialize the verification store")
		}
		application.Sessions = sessionStore
		application.Verifications = verificationStore
		loginAttempts, attemptsErr := auth.NewRedisLoginAttemptStore(connections.Redis)
		if attemptsErr != nil {
			return nil, errors.New("could not initialize the login attempt store")
		}
		application.LoginAttempts = loginAttempts
	}

	switch cfg.BrokerDriver {
	case config.DriverMemory:
		application.Broker = messaging.NewMemoryBroker()
	default:
		natsConnection, err := probes.ConnectNATS(cfg, "app")
		if err != nil {
			return nil, err
		}
		application.NATS = natsConnection
		broker, err := messaging.NewNATSBroker(natsConnection)
		if err != nil {
			return nil, err
		}
		application.Broker = broker
	}
	application.Publisher = application.Broker

	auditStore, err := audit.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the audit store")
	}
	application.Audit = auditStore
	inboxStore, err := inbox.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the inbox store")
	}
	application.Inbox = inboxStore
	idempotencyStore, err := idempotency.NewStore(identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the idempotency store")
	}
	application.Idempotency = idempotencyStore
	outboxWriter, err := outbox.NewWriter(identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the outbox writer")
	}
	application.Outbox = outboxWriter
	relay, err := outbox.NewRelay(connections.DB, application.Publisher, log)
	if err != nil {
		return nil, errors.New("could not initialize the outbox relay")
	}
	application.Relay = relay

	orgStore, err := org.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the organization store")
	}
	orgService, err := org.NewService(org.Options{Store: orgStore, Audit: auditStore})
	if err != nil {
		return nil, err
	}
	application.Org = orgService

	workflowStore, err := workflow.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the workflow store")
	}
	workflowService, err := workflow.NewService(workflow.Options{
		Store:  workflowStore,
		Cipher: cipher,
		Outbox: outboxWriter,
		Audit:  auditStore,
		Log:    log,
	})
	if err != nil {
		return nil, err
	}
	application.Workflow = workflowService

	iamStore, err := iam.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the IAM store")
	}
	if err := iamStore.Bootstrap(ctx, ""); err != nil {
		return nil, err
	}
	// Backfill newly introduced permissions onto roles of existing tenants; role
	// templates only run at tenant creation.
	if backfilled, reconcileErr := iamStore.ReconcileRolePermissions(ctx); reconcileErr != nil {
		return nil, reconcileErr
	} else if backfilled > 0 {
		log.Info("backfilled permission grants", "count", backfilled)
	}

	var mailer iam.Mailer = iam.NewLogMailer(log)
	if cfg.DevMailbox {
		application.DevMailer = iam.NewDevMailer(log)
		mailer = application.DevMailer
	} else if cfg.Mail.SMTPAddr != "" {
		// 配置了 SMTP 就使用真实发信,否则退回只写日志(本地开发)。
		smtpMailer, mailErr := iam.NewSMTPMailer(iam.SMTPConfig{
			Addr: cfg.Mail.SMTPAddr, Username: cfg.Mail.Username,
			Password: cfg.Mail.Password, From: cfg.Mail.From,
			FromName: cfg.Mail.FromName, UseTLS: cfg.Mail.UseTLS,
			WebPublicOrigin: cfg.WebPublicOrigin, RequireHTTPSWebOrigin: strings.EqualFold(strings.TrimSpace(cfg.ServiceMode), "pro"),
		})
		if mailErr != nil {
			return nil, mailErr
		}
		mailer = smtpMailer
		log.Info("smtp mailer configured", "addr", cfg.Mail.SMTPAddr)
	}
	var smsSender iam.SMSender = iam.NewLogSMS(log)
	if cfg.SMS.Provider == "aliyun" || cfg.SMS.AccessKeyID != "" {
		aliyunSender, smsErr := iam.NewAliyunSMS(iam.AliyunSMSConfig{
			Endpoint: cfg.SMS.Endpoint, AccessKeyID: cfg.SMS.AccessKeyID,
			AccessKeySecret: cfg.SMS.AccessKeySecret, SignName: cfg.SMS.SignName,
			TemplateCode: cfg.SMS.TemplateCode, RegionID: cfg.SMS.RegionID,
		})
		if smsErr != nil {
			return nil, smsErr
		}
		smsSender = aliyunSender
		log.Info("sms sender configured", "provider", "aliyun")
	}
	iamService, err := iam.NewService(iam.Options{
		Store:         iamStore,
		Cipher:        cipher,
		Issuer:        issuer,
		Sessions:      application.Sessions,
		Verifications: application.Verifications,
		LoginAttempts: application.LoginAttempts,
		Mailer:        mailer,
		SMSender:      smsSender,
		Audit:         auditStore,
		Security:      cfg.Security,
		Provisioners:  []iam.Provisioner{orgService, workflowService},
		Log:           log,
	})
	if err != nil {
		return nil, err
	}
	application.IAM = iamService
	handlers, err := iam.NewHandlers(iamService)
	if err != nil {
		return nil, err
	}
	application.IAMHandlers = handlers

	employeeStore, err := employee.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the employee store")
	}
	employeeService, err := employee.NewService(employee.Options{
		Store:           employeeStore,
		Cipher:          cipher,
		Outbox:          outboxWriter,
		Audit:           auditStore,
		Org:             orgService,
		Identity:        iamService,
		Workflow:        workflowService,
		HireIdempotency: idempotencyStore,
		HireMemberships: iamService,
		Log:             log,
	})
	if err != nil {
		return nil, err
	}
	application.Employee = employeeService
	// 入职欢迎短信依赖 iam 的短信通道(后于员工域构造),因此后置注入。
	employeeService.SetOnboardingNotifier(smsSender)

	attendanceStore, err := attendance.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the attendance store")
	}
	attendanceService, err := attendance.NewService(attendance.Options{
		Store:       attendanceStore,
		Cipher:      cipher,
		Outbox:      outboxWriter,
		Audit:       auditStore,
		Idempotency: idempotencyStore,
		Employment:  employeeService,
		Identity:    iamService,
		Workflow:    workflowService,
		Log:         log,
	})
	if err != nil {
		return nil, err
	}
	application.Attendance = attendanceService
	// Attendance approvals resolve approvers through the employee lifecycle resolver.
	employeeService.SetAttendanceSubjects(attendanceService)
	iamService.AddProvisioner(attendanceService)

	var blobStore blob.Store
	// 显式驱动优先;留空时保持旧行为(端点与密钥齐全即走 S3)。
	useS3 := cfg.ObjectStore.Driver == "s3" ||
		(cfg.ObjectStore.Driver == "" && cfg.ObjectStore.Endpoint != "" && cfg.ObjectStore.AccessKey != "")
	if useS3 {
		s3Store, s3Err := blob.NewS3Store(blob.S3Config{
			Endpoint: cfg.ObjectStore.Endpoint, Region: cfg.ObjectStore.Region, Bucket: cfg.ObjectStore.Bucket,
			AccessKey: cfg.ObjectStore.AccessKey, SecretKey: cfg.ObjectStore.SecretKey, UsePathStyle: cfg.ObjectStore.UsePathStyle,
		})
		if s3Err != nil {
			return nil, errors.New("could not initialise the object store")
		}
		blobStore = s3Store
	} else {
		fsStore, fsErr := blob.NewFSStore(cfg.StorageDir)
		if fsErr != nil {
			return nil, fsErr
		}
		blobStore = fsStore
	}
	if err != nil {
		return nil, err
	}
	var embeddingProvider embedding.Provider
	if strings.EqualFold(cfg.Model.Provider, "openai") && cfg.Model.APIKey != "" {
		openaiProvider, openaiErr := embedding.NewOpenAIProvider(embedding.OpenAIConfig{
			BaseURL: cfg.Model.BaseURL, APIKey: cfg.Model.APIKey,
			Model: cfg.Model.EmbeddingModel, Dimension: cfg.Model.EmbeddingDim,
		})
		if openaiErr != nil {
			return nil, errors.New("could not initialise the embedding provider")
		}
		embeddingProvider = openaiProvider
	} else {
		hashProvider, hashErr := embedding.NewHashProvider(cfg.Model.EmbeddingDim, cfg.Model.EmbeddingModel)
		if hashErr != nil {
			return nil, errors.New("could not initialise the embedding provider")
		}
		embeddingProvider = hashProvider
	}
	var vectorIndex vectorstore.Index
	if cfg.Vector.Address != "" {
		qdrant, qdrantErr := vectorstore.NewQdrant(vectorstore.QdrantConfig{BaseURL: cfg.Vector.Address, APIKey: cfg.Vector.APIKey})
		if qdrantErr != nil {
			return nil, errors.New("could not initialise the vector index")
		}
		vectorIndex = qdrant
	}
	knowledgeStore, err := knowledge.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the knowledge store")
	}
	knowledgeService, err := knowledge.NewService(knowledge.Options{
		Store:            knowledgeStore,
		Cipher:           cipher,
		Blob:             blobStore,
		Outbox:           outboxWriter,
		Audit:            auditStore,
		Identity:         iamService,
		Embedding:        embeddingProvider,
		Vectors:          vectorIndex,
		VectorCollection: cfg.Vector.Collection,
		Employment:       employeeService,
		Org:              orgService,
		UploadTTL:        cfg.ObjectStore.UploadTTL,
		MaxUploadBytes:   10 << 20,
		Log:              log,
	})
	if err != nil {
		return nil, err
	}
	application.Knowledge = knowledgeService
	iamService.SetMonthlyUsageSources(employeeService, knowledgeService)
	knowledgeHandlers, err := knowledge.NewHandlers(knowledgeService, iamService)
	if err != nil {
		return nil, err
	}
	application.KnowledgeHandlers = knowledgeHandlers

	aiStore, err := ai.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the ai store")
	}
	modelGateway, err := buildModelGateway(cfg.Model, log)
	if err != nil {
		return nil, err
	}
	aiService, err := ai.NewService(ai.Options{
		Store:      aiStore,
		Cipher:     cipher,
		Outbox:     outboxWriter,
		Audit:      auditStore,
		Identity:   iamService,
		Knowledge:  knowledgeService,
		Attendance: attendanceService,
		Log:        log,
		// Conversation retention drives the retention job; zero keeps data forever.
		ConversationRetention: time.Duration(cfg.AIConversationRetentionDays) * 24 * time.Hour,
		Gateway:               modelGateway,
		// 用量计量:单条记录写 ai_usage_records,月度汇总交给 IAM(表归属域)。
		UsageRollup:   iamService,
		ModelProvider: cfg.Model.Provider,
		ModelCode:     cfg.Model.Name,
		AISettings:    iamService,
	})
	if err != nil {
		return nil, err
	}
	application.AI = aiService
	aiService.SetWorkflowApprovalReader(workflowService)
	iamService.AddProvisioner(aiService)
	aiHandlers, err := ai.NewHandlers(aiService, iamService)
	if err != nil {
		return nil, err
	}
	application.AIHandlers = aiHandlers

	notificationStore, err := notification.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the notification store")
	}
	notificationService, err := notification.NewService(notification.Options{
		Store:    notificationStore,
		Cipher:   cipher,
		Workflow: workflowService,
		Audit:    auditStore,
		Log:      log,
	})
	if err != nil {
		return nil, err
	}
	application.Notification = notificationService
	notificationHandlers, err := notification.NewHandlers(notificationService, iamService)
	if err != nil {
		return nil, err
	}
	application.NotificationHandlers = notificationHandlers

	analyticsService, err := analytics.NewService(analytics.Options{
		Workforce: employeeService,
		Leave:     attendanceService,
		// AI usage feeds the SAAS-004 token metric.
		AIUsage: aiService,
		Org:     orgService,
		Log:     log,
	})
	if err != nil {
		return nil, err
	}
	application.Analytics = analyticsService
	analyticsHandlers, err := analytics.NewHandlers(analyticsService, iamService)
	if err != nil {
		return nil, err
	}
	application.AnalyticsHandlers = analyticsHandlers

	riskService, err := risk.NewService(risk.Options{
		Workforce:  employeeService,
		Attendance: attendanceService,
		Directory:  orgService,
		Now:        func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}
	riskHandlers, err := risk.NewHandlers(riskService, iamService)
	if err != nil {
		return nil, err
	}
	application.RiskHandlers = riskHandlers

	billingStore, err := billing.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, err
	}
	billingService, err := billing.NewService(billing.Options{
		Store: billingStore, Audit: auditStore,
	})
	if err != nil {
		return nil, err
	}
	billingHandlers, err := billing.NewHandlers(billingService, iamService)
	if err != nil {
		return nil, err
	}
	application.Billing = billingService
	// 套餐额度门禁:AI Run 创建时校验本月调用次数(PRD 模型成本控制)。
	aiService.SetPlanLimit(billingService)
	// 订阅到期提醒:平台侧扫描临期订阅并给租户 owner 发站内信(SAAS-003)。
	billingService.SetReminderSources(iamService, notificationService)
	application.BillingHandlers = billingHandlers
	integrationStore, err := integration.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, err
	}
	integrationService, err := integration.NewService(integration.Options{
		Store: integrationStore, Cipher: cipher, Audit: auditStore, Log: log,
		AllowedOrigins: cfg.WebhookOrigins,
	})
	if err != nil {
		return nil, err
	}
	integrationHandlers, err := integration.NewHandlers(integrationService, iamService)
	if err != nil {
		return nil, err
	}
	application.Integration = integrationService
	application.IntegrationHandlers = integrationHandlers

	recruitmentStore, err := recruitment.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the recruitment store")
	}
	recruitmentService, err := recruitment.NewService(recruitment.Options{
		Store:       recruitmentStore,
		Cipher:      cipher,
		Audit:       auditStore,
		Identity:    iamService,
		Org:         orgService,
		Hire:        employeeService,
		Workflow:    workflowService,
		Idempotency: idempotencyStore,
		Log:         log,
		Files:       knowledgeService,
	})
	if err != nil {
		return nil, err
	}
	application.Recruitment = recruitmentService
	recruitmentHandlers, err := recruitment.NewHandlers(recruitmentService, iamService)
	if err != nil {
		return nil, err
	}
	application.RecruitmentHandlers = recruitmentHandlers

	payrollStore, err := payroll.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the payroll store")
	}
	payrollService, err := payroll.NewService(payroll.Options{
		Store:      payrollStore,
		Cipher:     cipher,
		Audit:      auditStore,
		Employment: employeeService,
		Attendance: attendanceService,
		Log:        log,
	})
	if err != nil {
		return nil, err
	}
	application.Payroll = payrollService
	iamService.AddProvisioner(payrollService)
	humanCapitalCost, err := payroll.NewHumanCapitalCostReader(payrollService, employeeService, iamService)
	if err != nil {
		return nil, err
	}
	aiService.SetHumanCapitalCostReader(humanCapitalCost)
	analyticsService.SetDepartmentPayrollCostSource(humanCapitalCost)
	// PRD 5.1 数据分析细分:人力成本、招聘漏斗、考勤异常。
	analyticsService.SetMetricSources(payrollService, recruitmentService, attendanceService)
	payrollHandlers, err := payroll.NewHandlers(payrollService, iamService)
	if err != nil {
		return nil, err
	}
	application.PayrollHandlers = payrollHandlers

	performanceStore, err := performance.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the performance store")
	}
	performanceService, err := performance.NewService(performance.Options{
		Store:      performanceStore,
		Cipher:     cipher,
		Audit:      auditStore,
		Employment: employeeService,
		Log:        log,
	})
	if err != nil {
		return nil, err
	}
	application.Performance = performanceService
	payrollService.SetPerformanceInputReader(performanceService)
	performanceHandlers, err := performance.NewHandlers(performanceService, iamService)
	if err != nil {
		return nil, err
	}
	application.PerformanceHandlers = performanceHandlers

	trainingStore, err := training.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the training store")
	}
	trainingService, err := training.NewService(training.Options{
		Store:      trainingStore,
		Cipher:     cipher,
		Audit:      auditStore,
		Employment: employeeService,
		Log:        log,
	})
	if err != nil {
		return nil, err
	}
	application.Training = trainingService
	// Late wiring: the P1 domains are constructed after the AI runtime.
	aiService.SetDomainGateways(payrollService, performanceService, trainingService)
	aiService.SetRecruitmentGateway(recruitmentService)
	trainingHandlers, err := training.NewHandlers(trainingService, iamService)
	if err != nil {
		return nil, err
	}
	application.TrainingHandlers = trainingHandlers

	employeeHandlers, err := employee.NewHandlers(employeeService, iamService)
	if err != nil {
		return nil, err
	}
	application.EmployeeHandlers = employeeHandlers
	orgHandlers, err := org.NewHandlers(orgService, iamService)
	if err != nil {
		return nil, err
	}
	application.OrgHandlers = orgHandlers
	workflowHandlers, err := workflow.NewHandlers(workflowService, iamService)
	if err != nil {
		return nil, err
	}
	application.WorkflowHandlers = workflowHandlers
	attendanceHandlers, err := attendance.NewHandlers(attendanceService, iamService)
	if err != nil {
		return nil, err
	}
	application.AttendanceHandlers = attendanceHandlers
	// Late wiring avoids construction cycles between the domains.
	workflowService.SetResolver(employeeService)
	workflowService.SetDirectory(iamService)
	workflowService.SetOfferApproverDirectory(iamService)
	iamService.SetEmployeeDirectory(employeeService)

	if cfg.PlatformBootstrapPhone != "" {
		phoneHash := cipher.LookupHash(secrets.NormalizePhone(cfg.PlatformBootstrapPhone))
		if _, err := iamStore.BootstrapPlatformAdmin(ctx, phoneHash); err != nil {
			return nil, err
		}
	}

	success = true
	return application, nil
}

func models() []any {
	result := []any{}
	result = append(result, iam.Models()...)
	result = append(result, org.Models()...)
	result = append(result, workflow.Models()...)
	result = append(result, employee.Models()...)
	result = append(result, attendance.Models()...)
	result = append(result, knowledge.Models()...)
	result = append(result, ai.Models()...)
	result = append(result, notification.Models()...)
	result = append(result, recruitment.Models()...)
	result = append(result, payroll.Models()...)
	result = append(result, performance.Models()...)
	result = append(result, training.Models()...)
	result = append(result, audit.Models()...)
	result = append(result, outbox.Models()...)
	result = append(result, inbox.Models()...)
	result = append(result, idempotency.Models()...)
	return result
}

// Close releases opened resources.
func (a *App) Close() error {
	var closeErr error
	if a.Broker != nil {
		if err := a.Broker.Close(); err != nil {
			closeErr = err
		}
	}
	if a.NATS != nil {
		a.NATS.Close()
	}
	if a.Connections != nil {
		if err := a.Connections.Close(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
	}
	return closeErr
}

// RunBackground starts the outbox relay and in-process event consumers until
// the context ends. In production the worker process owns these consumers; the
// inbox makes duplicate delivery harmless when the API runs them as well.
// ConsumerRoleAPI and ConsumerRoleWorker select which process consumes events.
const (
	ConsumerRoleAPI    = "api"
	ConsumerRoleWorker = "worker"
	ConsumerRoleBoth   = "both"
)

func (a *App) RunBackground(ctx context.Context, worker bool) error {
	if a.consumersEnabled {
		if err := a.startEventConsumers(ctx); err != nil {
			return err
		}
		go func() {
			_ = a.Relay.Run(ctx, a.Config.Runtime.OutboxInterval)
		}()
	}
	if a.consumersEnabled && a.Knowledge != nil && a.Knowledge.VectorIndexEnabled() {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if _, err := a.Knowledge.ReconcileVectors(ctx, 100); err != nil {
						a.log.Warn("vector reconciliation failed", "error", err.Error())
					}
				}
			}
		}()
	}
	if a.Config.GRPCAddress != "" && a.Knowledge != nil {
		knowledgeServer, err := grpcserver.NewKnowledgeServer(a.Knowledge)
		if err != nil {
			a.log.Error("could not initialise the grpc knowledge server", "error", err.Error())
		} else {
			listener, listenErr := net.Listen("tcp", a.Config.GRPCAddress)
			if listenErr != nil {
				a.log.Error("could not listen on the grpc address", "address", a.Config.GRPCAddress, "error", listenErr.Error())
			} else {
				server := grpc.NewServer(grpc.UnaryInterceptor(grpcserver.TenantInterceptor()))
				knowledgeServer.Register(server)
				if workflowServer, workflowErr := grpcserver.NewWorkflowServer(a.Workflow); workflowErr == nil {
					workflowServer.Register(server)
				} else {
					a.log.Error("could not initialise the grpc workflow server", "error", workflowErr.Error())
				}
				if employeeServer, employeeErr := grpcserver.NewEmployeeServer(a.Employee); employeeErr == nil {
					employeeServer.Register(server)
				} else {
					a.log.Error("could not initialise the grpc employee server", "error", employeeErr.Error())
				}
				if attendanceServer, attendanceErr := grpcserver.NewAttendanceServer(a.Attendance); attendanceErr == nil {
					attendanceServer.Register(server)
				} else {
					a.log.Error("could not initialise the grpc attendance server", "error", attendanceErr.Error())
				}
				go func() {
					if serveErr := server.Serve(listener); serveErr != nil {
						a.log.Error("grpc server stopped", "error", serveErr.Error())
					}
				}()
				go func() {
					<-ctx.Done()
					server.GracefulStop()
				}()
				a.log.Info("grpc server listening", "address", a.Config.GRPCAddress)
			}
		}
	}
	if !a.consumersEnabled {
		return nil
	}
	if a.Integration != nil && (worker || a.Config.Runtime.ConsumerRole == ConsumerRoleAPI) {
		go a.Integration.RunDispatcher(ctx, 5*time.Second)
	}
	// Retention cleanup: the database design requires expiry cleanup per data
	// category. Without this loop expired idempotency records, run events, memory
	// items and past-retention conversations accumulate indefinitely.
	go func() {
		interval := a.Config.Runtime.RetentionInterval
		if interval <= 0 {
			interval = 10 * time.Minute
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.purgeExpiredData(ctx)
			}
		}
	}()
	// 订阅到期提醒:每 6 小时扫描一次临期订阅并向租户 owner 推送站内信
	// (PRD SAAS-003 到期提醒)。按租户按天去重,重复运行不会重复打扰。
	if a.Billing != nil {
		go func() {
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					sent, err := a.Billing.RemindExpiringSubscriptions(ctx, 15)
					if err != nil {
						a.log.Warn("could not send subscription expiry reminders", "error", err.Error())
						continue
					}
					if sent > 0 {
						a.log.Info("subscription expiry reminders sent", "count", sent)
					}
				}
			}
		}()
	}
	if a.AI != nil {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if _, err := a.AI.ProcessRunsOnce(ctx); err != nil {
						a.log.Warn("could not process queued ai runs", "error", err.Error())
					}
				}
			}
		}()
	}
	return nil
}

func (a *App) startEventConsumers(ctx context.Context) error {
	if a.Broker == nil || a.Inbox == nil || a.Workflow == nil || a.Employee == nil || a.Attendance == nil || a.Notification == nil || a.Recruitment == nil || a.AI == nil {
		return errors.New("event consumer dependencies are missing")
	}
	if err := a.Workflow.Subscribe(ctx, a.Broker, a.Inbox); err != nil {
		return fmt.Errorf("could not subscribe the workflow consumer: %w", err)
	}
	if err := a.Employee.SubscribeWorkflowEvents(ctx, a.Broker, a.Inbox); err != nil {
		return fmt.Errorf("could not subscribe the employee consumer: %w", err)
	}
	if err := a.Attendance.SubscribeWorkflowEvents(ctx, a.Broker, a.Inbox); err != nil {
		return fmt.Errorf("could not subscribe the attendance consumer: %w", err)
	}
	if err := a.Notification.SubscribeWorkflowEvents(ctx, a.Broker, a.Inbox); err != nil {
		return fmt.Errorf("could not subscribe the notification consumer: %w", err)
	}
	if err := a.Recruitment.SubscribeOfferEvents(ctx, a.Broker, a.Inbox); err != nil {
		return fmt.Errorf("could not subscribe the offer onboarding consumer: %w", err)
	}
	if err := a.AI.SubscribeWorkflowEvents(ctx, a.Broker, a.Inbox); err != nil {
		return fmt.Errorf("could not subscribe the AI workflow approval consumer: %w", err)
	}
	a.consumersReady = true
	return nil
}

// ConsumersReady reports whether background consumers are registered.
// SetConsumersEnabled decides whether this process registers event consumers.
func (a *App) SetConsumersEnabled(enabled bool) { a.consumersEnabled = enabled }

func (a *App) ConsumersReady() bool { return a.consumersReady }

// ProcessOutboxOnce publishes one outbox batch synchronously. It is used by
// local development and tests to make event-driven work deterministic.
func (a *App) ProcessOutboxOnce(ctx context.Context) (int, error) {
	return a.Relay.RunOnce(ctx)
}

// Middlewares returns the process-wide HTTP middleware chain.
func (a *App) Middlewares() []httpx.Middleware {
	return []httpx.Middleware{
		httpx.RequestContext(),
		httpx.Recover(a.log),
		httpx.CORS(a.Config.CORSOrigins),
	}
}

// Routes builds the HTTP route table. Custom action endpoints use an explicit
// /actions/{action} segment because the go-zero router only supports a
// parameter at the start of a path segment.
func (a *App) Routes() []rest.Route {
	authenticated := guard.Authenticate(a.Issuer)
	tenantScoped := guard.Authorize(a.IAM)
	platformScoped := guard.AuthorizePlatform(a.IAM)
	tenantPath := guard.TenantPath()
	// 认证类接口按来源 IP 限流:这些接口没有主体身份,是暴力尝试的主要目标。
	// 全局限流应配置在边缘(Ingress/Nginx),此处只做针对性防护。
	authLimiter := a.buildLoginLimiter()
	loginLimited := ratelimit.Middleware(authLimiter, 10, time.Minute)
	codeLimited := ratelimit.Middleware(authLimiter, 5, time.Minute)

	route := func(method, path string, handler http.HandlerFunc, middlewares ...httpx.Middleware) rest.Route {
		return rest.Route{Method: method, Path: path, Handler: httpx.Chain(handler, middlewares...)}
	}
	// Endpoints that reserve the idempotency key inside their own business
	// transaction must not be wrapped again, or the key would be claimed twice.
	selfIdempotent := map[string]struct{}{
		"/v1/tenants/:tenantId/leave-applications":                    {},
		"/v1/tenants/:tenantId/overtime-applications":                 {},
		"/v1/tenants/:tenantId/business-trip-applications":            {},
		"/v1/tenants/:tenantId/attendance-adjustments":                {},
		"/v1/tenants/:tenantId/attendance/punches":                    {},
		"/v1/tenants/:tenantId/ai/conversations/:conversationId/runs": {},
		"/v1/tenants/:tenantId/requisitions":                          {},
	}
	idempotencyMiddleware := httpx.Idempotent(a.Idempotency, a.Connections.DB, nil)
	// 所有有副作用的租户请求都要经过审计边界:契约中 211 条路由声明 x-audited,
	// 但此前仅少量服务方法真正写审计行。中间件按请求补记一条 http:<METHOD>:<path>
	// 事件,与幂等操作码同构,便于交叉排查。
	// 服务层已写语义更明确的审计时跳过中间件,避免同一操作产生两条记录。
	auditWrites := httpx.AuditWrites(a.Audit, a.log, []string{
		"PATCH settings/notifications",
		"POST workflows/instances/actions/retry-start",
	})
	tenant := func(method, path string, handler http.HandlerFunc) rest.Route {
		if _, selfManaged := selfIdempotent[path]; selfManaged {
			return route(method, path, handler, authenticated, tenantScoped, tenantPath, auditWrites)
		}
		return route(method, path, handler, authenticated, tenantScoped, tenantPath, idempotencyMiddleware, auditWrites)
	}
	user := func(method, path string, handler http.HandlerFunc) rest.Route {
		return route(method, path, handler, authenticated)
	}
	platform := func(method, path string, handler http.HandlerFunc) rest.Route {
		return route(method, path, handler, authenticated, platformScoped)
	}

	handlers := a.IAMHandlers
	routes := []rest.Route{
		// Public identity endpoints.
		route(http.MethodPost, "/v1/tenant-registrations", handlers.Register, codeLimited),
		route(http.MethodPost, "/v1/user-registrations", handlers.RegisterUser),
		route(http.MethodPost, "/v1/session/phone-verifications", handlers.RequestPhoneVerification, codeLimited),
		route(http.MethodPost, "/v1/session/login", handlers.Login, loginLimited),
		route(http.MethodPost, "/v1/session/refresh", handlers.Refresh),
		route(http.MethodPost, "/v1/session/logout", handlers.Logout),

		// Global user endpoints.
		user(http.MethodGet, "/v1/session", handlers.Session),
		user(http.MethodPost, "/v1/session/tenant", handlers.SwitchTenant),
		user(http.MethodPost, "/v1/session/email-verifications", handlers.RequestEmailVerification),
		user(http.MethodPost, "/v1/session/email-verifications:confirm", handlers.ConfirmEmailVerification),
		user(http.MethodPost, "/v1/invitations/:invitationId/actions/accept", handlers.AcceptInvitation),

		// Tenant identity, members and roles.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/memberships", handlers.ListMemberships),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/invitations", handlers.CreateInvitation),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/permissions", handlers.ListPermissions),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/roles", handlers.ListRoles),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/roles", handlers.CreateRole),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/roles/:roleId", handlers.GetRole),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/roles/:roleId", handlers.UpdateRole),
		tenant(http.MethodPut, "/v1/tenants/:tenantId/roles/:roleId/permissions", handlers.SetRolePermissions),
		tenant(http.MethodPut, "/v1/tenants/:tenantId/roles/:roleId/data-scopes", handlers.SetRoleDataScopes),
		tenant(http.MethodPut, "/v1/tenants/:tenantId/memberships/:membershipId/roles", handlers.SetMembershipRoles),

		// Tenant settings and audit.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/settings", handlers.GetSettings),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/settings", handlers.UpdateSettings),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/settings/ai", handlers.GetAISettings),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/settings/ai", handlers.UpdateAISettings),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/settings/notifications", a.NotificationHandlers.GetNotificationSettings),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/settings/notifications", a.NotificationHandlers.UpdateNotificationSettings),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/audit/events", handlers.ListAuditEvents),

		// Organization structure.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/legal-entities", a.OrgHandlers.ListLegalEntities),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/legal-entities", a.OrgHandlers.CreateLegalEntity),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/legal-entities/:entityId", a.OrgHandlers.UpdateLegalEntity),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/departments", a.OrgHandlers.ListDepartments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/departments", a.OrgHandlers.CreateDepartment),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/departments/:departmentId", a.OrgHandlers.DepartmentDetail),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/departments/:departmentId", a.OrgHandlers.UpdateDepartment),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/job-levels", a.OrgHandlers.ListJobLevels),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/job-levels", a.OrgHandlers.CreateJobLevel),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/job-levels/:jobLevelId", a.OrgHandlers.UpdateJobLevel),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/positions", a.OrgHandlers.ListPositions),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/positions", a.OrgHandlers.CreatePosition),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/positions/:positionId", a.OrgHandlers.PositionDetail),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/positions/:positionId", a.OrgHandlers.UpdatePosition),

		// Employee directory and employments.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employees", a.EmployeeHandlers.ListEmployees),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/employees", a.EmployeeHandlers.CreateEmployee),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employees/export", a.EmployeeHandlers.ExportEmployees),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employees/self", a.EmployeeHandlers.SelfProfile),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employees/:employeeId", a.EmployeeHandlers.GetEmployee),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/employees/:employeeId", a.EmployeeHandlers.UpdateEmployee),
		// Employment certificate requests (ESS-004).
		tenant(http.MethodGet, "/v1/tenants/:tenantId/certificate-requests", a.EmployeeHandlers.ListCertificates),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/certificate-requests", a.EmployeeHandlers.RequestCertificate),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/certificate-requests/:requestId/actions/issue", a.EmployeeHandlers.IssueCertificate),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/certificate-requests/:requestId/actions/reject", a.EmployeeHandlers.RejectCertificate),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employments", a.EmployeeHandlers.ListEmployments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/employments", a.EmployeeHandlers.CreateEmployment),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employments/:employmentId", a.EmployeeHandlers.GetEmployment),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/employments/:employmentId/assignments", a.EmployeeHandlers.ChangeAssignment),

		// Employee lifecycle cases.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/onboarding-cases", a.EmployeeHandlers.ListOnboardingCases),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/onboarding-cases", a.EmployeeHandlers.CreateOnboardingCase),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/onboarding-cases/:caseId", a.EmployeeHandlers.GetOnboardingCase),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/onboarding-cases/:caseId", a.EmployeeHandlers.UpdateOnboardingCase),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/onboarding-cases/:caseId/actions/submit", a.EmployeeHandlers.SubmitOnboardingCase),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/onboarding-cases/:caseId/actions/complete", a.EmployeeHandlers.CompleteOnboardingCase),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/onboarding-cases/:caseId/actions/retry-workflow-start", a.EmployeeHandlers.RetryOnboardingWorkflow),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/probation-reviews", a.EmployeeHandlers.ListProbationReviews),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/probation-reviews", a.EmployeeHandlers.CreateProbationReview),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/probation-reviews/:reviewId", a.EmployeeHandlers.GetProbationReview),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/probation-reviews/:reviewId", a.EmployeeHandlers.UpdateProbationReview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/probation-reviews/:reviewId/actions/submit", a.EmployeeHandlers.SubmitProbationReview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/probation-reviews/:reviewId/actions/complete", a.EmployeeHandlers.CompleteProbationReview),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/offboarding-cases", a.EmployeeHandlers.ListOffboardingCases),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/offboarding-cases", a.EmployeeHandlers.CreateOffboardingCase),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/offboarding-cases/:caseId", a.EmployeeHandlers.GetOffboardingCase),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/offboarding-cases/:caseId", a.EmployeeHandlers.UpdateOffboardingCase),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/offboarding-cases/:caseId/checklist", a.EmployeeHandlers.UpdateOffboardingChecklist),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/offboarding-cases/:caseId/actions/submit", a.EmployeeHandlers.SubmitOffboardingCase),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/offboarding-cases/:caseId/actions/complete", a.EmployeeHandlers.CompleteOffboardingCase),

		// Attendance policies, leave types, balances and leave applications.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/attendance/policies", a.AttendanceHandlers.ListPolicies),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/attendance/policies/:policyId/versions", a.AttendanceHandlers.PublishPolicyVersion),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/leave-types", a.AttendanceHandlers.ListLeaveTypes),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/leave-types", a.AttendanceHandlers.CreateLeaveType),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/leave-types/:leaveTypeId", a.AttendanceHandlers.UpdateLeaveType),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/attendance/daily-results", a.AttendanceHandlers.ListDailyResults),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/attendance/daily-results:calculate", a.AttendanceHandlers.CalculateDaily),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/attendance/monthly-summaries", a.AttendanceHandlers.ListMonthlySummaries),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/attendance/monthly-summaries:calculate", a.AttendanceHandlers.CalculateMonthly),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/shifts", a.AttendanceHandlers.ListShifts),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/shifts", a.AttendanceHandlers.CreateShift),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/shift-schedules", a.AttendanceHandlers.ListSchedules),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/shift-schedules", a.AttendanceHandlers.AssignSchedules),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/attendance-adjustments", a.AttendanceHandlers.ListAdjustments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/attendance-adjustments", a.AttendanceHandlers.SubmitAdjustment),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/attendance-adjustments/:adjustmentId", a.AttendanceHandlers.GetAdjustment),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/business-trip-applications", a.AttendanceHandlers.ListBusinessTrips),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/business-trip-applications", a.AttendanceHandlers.SubmitBusinessTrip),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/business-trip-applications/:applicationId", a.AttendanceHandlers.GetBusinessTrip),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/overtime-applications", a.AttendanceHandlers.ListOvertime),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/overtime-applications", a.AttendanceHandlers.SubmitOvertime),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/overtime-applications/:applicationId", a.AttendanceHandlers.GetOvertime),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/attendance/records", a.AttendanceHandlers.ListRecords),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/attendance/punches", a.AttendanceHandlers.CreatePunch),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/leave-accounts", a.AttendanceHandlers.ListAccounts),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/leave-accounts", a.AttendanceHandlers.GrantLeave),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/leave-accounts/:accountId/ledger", a.AttendanceHandlers.Ledger),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/leave-applications", a.AttendanceHandlers.ListApplications),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/leave-applications:preview", a.AttendanceHandlers.Preview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/leave-applications", a.AttendanceHandlers.Submit),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/leave-applications/:applicationId", a.AttendanceHandlers.GetApplication),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/leave-applications/:applicationId/actions/withdraw", a.AttendanceHandlers.Withdraw),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/leave-applications/:applicationId/actions/retry-workflow-start", a.AttendanceHandlers.RetryWorkflow),

		// Training: courses, sessions and enrollments.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/training/courses", a.TrainingHandlers.ListCourses),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/training/courses", a.TrainingHandlers.CreateCourse),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/training/courses/:courseId/actions/publish", a.TrainingHandlers.PublishCourse),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/training/courses/:courseId/sessions", a.TrainingHandlers.ListSessions),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/training/courses/:courseId/sessions", a.TrainingHandlers.CreateSession),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/training/enrollments", a.TrainingHandlers.ListEnrollments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/training/sessions/:sessionId/enrollments", a.TrainingHandlers.Enroll),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/training/enrollments/:enrollmentId/actions/complete", a.TrainingHandlers.CompleteEnrollment),

		// Performance: cycles, templates, reviews, goals and distribution.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/performance/cycles", a.PerformanceHandlers.ListCycles),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/cycles", a.PerformanceHandlers.CreateCycle),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/cycles/:cycleId/actions/open", a.PerformanceHandlers.OpenCycle),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/cycles/:cycleId/actions/close", a.PerformanceHandlers.CloseCycle),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/performance/cycles/:cycleId/distribution", a.PerformanceHandlers.Distribution),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/performance/templates", a.PerformanceHandlers.ListTemplates),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/templates", a.PerformanceHandlers.CreateTemplate),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/performance/reviews", a.PerformanceHandlers.ListReviews),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/reviews", a.PerformanceHandlers.CreateReview),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/performance/reviews/:reviewId", a.PerformanceHandlers.GetReview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/reviews/:reviewId/actions/submit", a.PerformanceHandlers.SubmitReview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/reviews/:reviewId/actions/acknowledge", a.PerformanceHandlers.AcknowledgeReview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/reviews/:reviewId/goals", a.PerformanceHandlers.AddGoal),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/performance/reviews/:reviewId/interview-notes", a.PerformanceHandlers.ListInterviewNotes),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/reviews/:reviewId/interview-notes", a.PerformanceHandlers.AddInterviewNote),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/performance/goals/:goalId", a.PerformanceHandlers.UpdateGoal),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/performance/goals/:goalId/actions/confirm", a.PerformanceHandlers.ConfirmGoal),

		// Payroll: structures, compensation, periods, runs and payslips.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/pay-structures", a.PayrollHandlers.ListStructures),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/pay-structures", a.PayrollHandlers.CreateStructure),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/pay-structures/:structureId/actions/activate", a.PayrollHandlers.ActivateStructure),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/compensation-records", a.PayrollHandlers.ListCompensation),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/compensation-records", a.PayrollHandlers.CreateCompensation),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/periods", a.PayrollHandlers.ListPeriods),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/periods", a.PayrollHandlers.CreatePeriod),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/periods/:periodId/actions/run", a.PayrollHandlers.RunCalculation),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/runs/:runId", a.PayrollHandlers.GetRun),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/runs/:runId/actions/approve", a.PayrollHandlers.ApproveRun),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/contribution-rules", a.PayrollHandlers.ListRegionalRules),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/contribution-rules", a.PayrollHandlers.CreateRegionalRule),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/statutory-profiles", a.PayrollHandlers.SetStatutoryProfile),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/statutory-profiles:effective", a.PayrollHandlers.GetStatutoryProfile),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/payroll/contributions:calculate", a.PayrollHandlers.CalculateContributions),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/payslips", a.PayrollHandlers.ListPayslips),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/payroll/payslips/:payslipId", a.PayrollHandlers.GetPayslip),

		// Recruitment: requisitions, candidates, applications, interviews and offers.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/requisitions", a.RecruitmentHandlers.ListRequisitions),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/requisitions", a.RecruitmentHandlers.CreateRequisition),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/requisitions/:requisitionId", a.RecruitmentHandlers.GetRequisition),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/requisitions/:requisitionId/actions/submit", a.RecruitmentHandlers.SubmitRequisition),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/candidates", a.RecruitmentHandlers.ListCandidates),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/candidates", a.RecruitmentHandlers.CreateCandidate),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/candidates/:candidateId", a.RecruitmentHandlers.GetCandidate),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/applications", a.RecruitmentHandlers.ListApplications),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/applications", a.RecruitmentHandlers.CreateApplication),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/applications/:applicationId", a.RecruitmentHandlers.GetApplication),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/applications/:applicationId/actions/advance", a.RecruitmentHandlers.AdvanceApplication),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/applications/:applicationId/interviews", a.RecruitmentHandlers.ListInterviews),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/applications/:applicationId/interviews", a.RecruitmentHandlers.ScheduleInterview),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/interviews/:interviewId/feedback", a.RecruitmentHandlers.SubmitInterviewFeedback),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/candidates/:candidateId/documents", a.RecruitmentHandlers.ListCandidateDocuments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/candidates/:candidateId/documents", a.RecruitmentHandlers.AttachCandidateDocument),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employment-documents", a.RecruitmentHandlers.ListEmploymentDocuments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/employment-documents", a.RecruitmentHandlers.AttachEmploymentDocument),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/employment-documents:expiring", a.RecruitmentHandlers.ListExpiringEmploymentDocuments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/employment-documents/:documentId/actions/renew", a.RecruitmentHandlers.RenewEmploymentDocument),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/resume-parses", a.RecruitmentHandlers.ListResumeParses),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/resume-parses", a.RecruitmentHandlers.RecordResumeParse),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/resume-parses/:parseId/actions/review", a.RecruitmentHandlers.ReviewResumeParse),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/applications/:applicationId/offers", a.RecruitmentHandlers.ListOffers),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/applications/:applicationId/offers", a.RecruitmentHandlers.CreateOffer),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/offers/:offerId/actions/submit", a.RecruitmentHandlers.SubmitOffer),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/offers/:offerId/actions/issue", a.RecruitmentHandlers.IssueOffer),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/offers/:offerId/actions/respond", a.RecruitmentHandlers.RespondOffer),

		// Analytics catalog and metric queries.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/risk/insights", a.RiskHandlers.List),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/subscription", a.BillingHandlers.TenantSubscription),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/subscription/history", a.BillingHandlers.TenantSubscriptionHistory),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/invoices", a.BillingHandlers.ListTenantInvoices),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/webhook-subscriptions", a.IntegrationHandlers.List),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/webhook-subscriptions", a.IntegrationHandlers.Create),
		tenant(http.MethodDelete, "/v1/tenants/:tenantId/webhook-subscriptions/:subscriptionId", a.IntegrationHandlers.Delete),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/subscription/actions/renew", a.BillingHandlers.RenewSubscription),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/analytics/catalog", a.AnalyticsHandlers.Catalog),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/analytics/queries", a.AnalyticsHandlers.Query),

		// Notification inbox.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/notifications", a.NotificationHandlers.List),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/notifications/:notificationId/actions/mark-read", a.NotificationHandlers.MarkRead),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/notifications/actions/mark-all-read", a.NotificationHandlers.MarkAllRead),

		// AI conversations, runs, confirmations and memory.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/conversations", a.AIHandlers.ListConversations),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/conversations", a.AIHandlers.CreateConversation),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/conversations/:conversationId/messages", a.AIHandlers.ListMessages),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/conversations/:conversationId/runs", a.AIHandlers.CreateRun),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/runs", a.AIHandlers.ListRuns),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/runs/:runId", a.AIHandlers.GetRun),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/runs/:runId/events", a.AIHandlers.RunEvents),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/runs/:runId/actions/cancel", a.AIHandlers.CancelRun),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/conversations/:conversationId/feedback", a.AIHandlers.SubmitFeedback),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/guardrails", a.AIHandlers.ListGuardrails),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/tool-invocations", a.AIHandlers.ListToolInvocations),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/evaluations", a.AIHandlers.ListEvaluations),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/evaluations:run", a.AIHandlers.RunEvaluation),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/evaluations", a.AIHandlers.RecordEvaluation),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/runs/:runId/confirmations/:requestId/actions/decide", a.AIHandlers.DecideConfirmation),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/ai/memory", a.AIHandlers.ListMemory),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/ai/memory", a.AIHandlers.CreateMemory),
		tenant(http.MethodPatch, "/v1/tenants/:tenantId/ai/memory/:memoryId", a.AIHandlers.UpdateMemory),
		tenant(http.MethodDelete, "/v1/tenants/:tenantId/ai/memory/:memoryId", a.AIHandlers.DeleteMemory),

		// Knowledge bases, documents, ACL and search.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/knowledge/bases", a.KnowledgeHandlers.ListBases),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/knowledge/bases", a.KnowledgeHandlers.CreateBase),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/knowledge/documents", a.KnowledgeHandlers.ListDocuments),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/knowledge/documents:upload", a.KnowledgeHandlers.UploadDocument),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/knowledge/documents/:documentId", a.KnowledgeHandlers.GetDocument),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/knowledge/documents/:documentId/actions/finalize", a.KnowledgeHandlers.FinalizeDocument),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/knowledge/documents/:documentId/actions/retry", a.KnowledgeHandlers.RetryDocumentIndexing),
		tenant(http.MethodPut, "/v1/tenants/:tenantId/knowledge/documents/:documentId/acl", a.KnowledgeHandlers.ReplaceACL),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/knowledge/search", a.KnowledgeHandlers.Search),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/knowledge/citations/:citationId", a.KnowledgeHandlers.GetCitation),
		tenant(http.MethodPut, "/v1/tenants/:tenantId/files/:fileObjectId/content", a.KnowledgeHandlers.StoreFileContent),

		// Workflow tasks, instances and templates.
		tenant(http.MethodGet, "/v1/tenants/:tenantId/workflows/tasks", a.WorkflowHandlers.ListTasks),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/workflows/instances/:instanceId", a.WorkflowHandlers.GetInstance),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/workflows/instances/:instanceId/actions", a.WorkflowHandlers.ListInstanceActions),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/workflows/tasks/:taskId/actions/act", a.WorkflowHandlers.ActOnTask),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/workflows/templates", a.WorkflowHandlers.ListTemplates),
		tenant(http.MethodGet, "/v1/tenants/:tenantId/workflows/templates/:templateCode", a.WorkflowHandlers.GetTemplate),
		tenant(http.MethodPut, "/v1/tenants/:tenantId/workflows/templates/:templateCode", a.WorkflowHandlers.ConfigureTemplate),
		tenant(http.MethodPost, "/v1/tenants/:tenantId/workflows/instances/actions/retry-start", a.WorkflowHandlers.RetryStart),

		// Platform operations.
		platform(http.MethodGet, "/v1/platform/plans", a.BillingHandlers.ListPlans),
		platform(http.MethodPost, "/v1/platform/plans", a.BillingHandlers.CreatePlan),
		platform(http.MethodPatch, "/v1/platform/plans/:planId", a.BillingHandlers.UpdatePlan),
		platform(http.MethodPut, "/v1/platform/tenants/:tenantId/subscription", a.BillingHandlers.AssignSubscription),
		platform(http.MethodGet, "/v1/platform/subscriptions:expiring", a.BillingHandlers.ExpiringSubscriptions),
		platform(http.MethodGet, "/v1/platform/tenants/:tenantId/invoices", a.BillingHandlers.ListPlatformInvoices),
		platform(http.MethodPost, "/v1/platform/tenants/:tenantId/invoices", a.BillingHandlers.GeneratePlatformInvoice),
		platform(http.MethodGet, "/v1/platform/tenants", handlers.ListPlatformTenants),
		platform(http.MethodGet, "/v1/platform/tenants/:tenantId", handlers.GetPlatformTenant),
		platform(http.MethodGet, "/v1/platform/tenants/:tenantId/usage", handlers.GetPlatformTenantUsage),
	}

	// Register an OPTIONS route for every path so browsers can preflight.
	seen := map[string]struct{}{}
	options := make([]rest.Route, 0, len(routes))
	for _, registered := range routes {
		if _, ok := seen[registered.Path]; ok {
			continue
		}
		seen[registered.Path] = struct{}{}
		options = append(options, rest.Route{
			Method: http.MethodOptions,
			Path:   registered.Path,
			Handler: httpx.Chain(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}),
		})
	}
	return append(routes, options...)
}

// Ready reports whether the process has registered all required consumers.
func (a *App) Ready(worker bool) bool {
	return (!worker && !a.consumersEnabled) || a.consumersReady
}

var _ = apperr.Internal

// purgeExpiredData applies the retention rules of every owning domain. Each
// domain deletes its own tables so cross-domain table access stays out of the app
// layer; failures are logged and never stop the loop.
func (a *App) purgeExpiredData(ctx context.Context) {
	if a.Idempotency != nil && a.Connections != nil && a.Connections.DB != nil {
		if removed, err := a.Idempotency.PurgeExpired(ctx, a.Connections.DB, 500); err != nil {
			a.log.Warn("could not purge expired idempotency records", "error", err.Error())
		} else if removed > 0 {
			a.log.Info("purged expired idempotency records", "count", removed)
		}
	}
	if a.AI == nil {
		return
	}
	stats, err := a.AI.PurgeExpired(ctx, 500)
	if err != nil {
		a.log.Warn("could not purge expired ai data", "error", err.Error())
		return
	}
	if stats.RunEvents+stats.MemoryItems+stats.Messages+stats.Conversations > 0 {
		a.log.Info("purged expired ai data",
			"runEvents", stats.RunEvents, "memoryItems", stats.MemoryItems,
			"messages", stats.Messages, "conversations", stats.Conversations)
	}
}

// buildModelGateway selects the chat planning gateway from configuration.
//
// 未配置具体提供方时使用确定性本地规划器;一旦配置了提供方,就必须给出
// base URL 与模型名,否则直接启动失败——避免"填了配置却静默走 mock"。
func buildModelGateway(cfg config.ModelGateway, log *slog.Logger) (ai.ModelGateway, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" || provider == "mock" {
		log.Info("model gateway configured", "mode", "local", "provider", provider)
		return ai.NewMockGateway(), nil
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	name := strings.TrimSpace(cfg.Name)
	if baseURL == "" || name == "" {
		return nil, fmt.Errorf("HR_MODEL_BASE_URL 与 HR_MODEL_NAME 在 HR_MODEL_PROVIDER=%s 时必须配置", provider)
	}
	primary, err := ai.NewOpenAIGateway(ai.OpenAIGatewayConfig{
		BaseURL:         baseURL,
		APIKey:          strings.TrimSpace(cfg.APIKey),
		Model:           name,
		Timeout:         cfg.Timeout,
		MaxOutputTokens: cfg.MaxOutputTokens,
		ThinkingMode:    cfg.ThinkingMode,
	})
	if err != nil {
		return nil, err
	}
	// 提供方故障时降级到本地规划器,保证 Run 不因模型不可用而整体失败。
	fallback, err := ai.NewFallbackGateway(primary, ai.NewMockGateway(), log)
	if err != nil {
		return nil, err
	}
	log.Info("model gateway configured", "mode", "remote", "provider", provider, "model", name)
	return fallback, nil
}

// buildLoginLimiter selects the rate limiter backend.
//
// Redis 可用时用共享计数(多实例一致),否则退回进程内计数并在日志中说明,
// 避免因缺少 Redis 而让认证接口完全失去防护。
func (a *App) buildLoginLimiter() ratelimit.Limiter {
	if a.Connections != nil && a.Connections.Redis != nil {
		limiter, err := ratelimit.NewRedisLimiter(a.Connections.Redis)
		if err == nil {
			return limiter
		}
	}
	a.log.Warn("rate limiting falls back to in-process counters; multi-instance deployments need Redis")
	return ratelimit.NewMemoryLimiter()
}

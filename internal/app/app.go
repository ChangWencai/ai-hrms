// Package app wires configuration, infrastructure clients and domain services
// into one process. API and worker entry points share this composition root.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/guard"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/idgen"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/probes"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"github.com/nats-io/nats.go"
	"github.com/zeromicro/go-zero/rest"
	"gorm.io/gorm"
)

// App is the process composition root.
type App struct {
	Config        config.Config
	Connections   *store.Connections
	DB            *gorm.DB
	IDs           *idgen.Generator
	Cipher        *secrets.Cipher
	Issuer        *auth.Issuer
	Sessions      auth.SessionStore
	Verifications auth.VerificationStore
	Audit         *audit.Store
	Inbox         *inbox.Store
	Idempotency   *idempotency.Store
	Broker        messaging.Broker
	Publisher     messaging.Publisher
	Outbox        *outbox.Writer
	Relay         *outbox.Relay
	NATS          *nats.Conn
	IAM           *iam.Service
	IAMHandlers   *iam.Handlers
	DevMailer     *iam.DevMailer
	log           *slog.Logger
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
	inboxStore, err := inbox.NewStore(identifier.Next)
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

	iamStore, err := iam.NewStore(connections.DB, identifier.Next)
	if err != nil {
		return nil, errors.New("could not initialize the IAM store")
	}
	if err := iamStore.Bootstrap(ctx, ""); err != nil {
		return nil, err
	}

	var mailer iam.Mailer = iam.NewLogMailer(log)
	if cfg.DevMailbox {
		application.DevMailer = iam.NewDevMailer(log)
		mailer = application.DevMailer
	}
	iamService, err := iam.NewService(iam.Options{
		Store:         iamStore,
		Cipher:        cipher,
		Issuer:        issuer,
		Sessions:      application.Sessions,
		Verifications: application.Verifications,
		Mailer:        mailer,
		SMSender:      iam.NewLogSMS(log),
		Audit:         auditStore,
		Security:      cfg.Security,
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

// RunBackground starts periodic background work until the context ends.
func (a *App) RunBackground(ctx context.Context) {
	go func() {
		_ = a.Relay.Run(ctx, a.Config.Runtime.OutboxInterval)
	}()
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

	route := func(method, path string, handler http.HandlerFunc, middlewares ...httpx.Middleware) rest.Route {
		return rest.Route{Method: method, Path: path, Handler: httpx.Chain(handler, middlewares...)}
	}
	tenant := func(method, path string, handler http.HandlerFunc) rest.Route {
		return route(method, path, handler, authenticated, tenantScoped, tenantPath)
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
		route(http.MethodPost, "/v1/tenant-registrations", handlers.Register),
		route(http.MethodPost, "/v1/session/phone-verifications", handlers.RequestPhoneVerification),
		route(http.MethodPost, "/v1/session/login", handlers.Login),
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
		tenant(http.MethodGet, "/v1/tenants/:tenantId/audit/events", handlers.ListAuditEvents),

		// Platform operations.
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
	return !worker
}

var _ = apperr.Internal

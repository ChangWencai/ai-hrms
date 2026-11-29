package service

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/app"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/probes"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/core/trace"
	"github.com/zeromicro/go-zero/rest"
)

// Run starts the shared process. The API installs the full route table; the
// worker registers event consumers and only becomes ready once they exist.
func Run(name string, worker bool) error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.FromEnvironment(worker)
	if err != nil {
		return err
	}
	address := cfg.HTTPAddress
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("invalid health endpoint address")
	}
	port, err := config.ParsePort(address)
	if err != nil {
		return err
	}

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelStartup()
	application, err := app.New(startupCtx, cfg, log)
	if err != nil {
		log.Error("application initialization failed", "service", name, "error", err.Error())
		return errors.New("application initialization failed")
	}
	defer func() {
		if closeErr := application.Close(); closeErr != nil {
			log.Error("close application resources", "error", closeErr.Error())
		}
	}()

	metricsHost, metricsPort := splitHostPort(cfg.MetricsAddress)
	server, err := rest.NewServer(rest.RestConf{
		ServiceConf: service.ServiceConf{
			Name:      name,
			Mode:      serviceMode(cfg.ServiceMode),
			Telemetry: trace.Config{Name: name, Endpoint: cfg.OTLPEndpoint, Batcher: "otlpgrpc", Sampler: cfg.OTELSampleRate},
			// The go-zero observability endpoint is opt-in: without an explicit
			// DevServer config the inner server never starts, so /metrics and the
			// health probes are unreachable and dashboards have nothing to scrape.
			DevServer: service.DevServerConfig{
				Enabled:       cfg.MetricsEnabled,
				Host:          metricsHost,
				Port:          metricsPort,
				MetricsPath:   "/metrics",
				HealthPath:    "/healthz",
				EnableMetrics: true,
				EnablePprof:   false,
			},
		},
		Host:    host,
		Port:    port,
		Timeout: 30000,
		// Prometheus records per-route request counters and latency histograms; the
		// metrics endpoint above has nothing useful to scrape without it.
		Middlewares: rest.MiddlewaresConf{Trace: true, Log: false, Prometheus: cfg.MetricsEnabled, MaxConns: true, Breaker: false, Shedding: false, Timeout: true, Recover: true, Metrics: false, MaxBytes: true, Gunzip: true},
	})
	if err != nil {
		return errors.New("could not initialize HTTP server")
	}
	for _, middleware := range application.Middlewares() {
		server.Use(rest.ToMiddleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(middleware(next.ServeHTTP))
		}))
	}

	backgroundCtx, cancelBackground := context.WithCancel(context.Background())
	defer cancelBackground()
	// Consumers are registered synchronously here, so readiness must be read after
	// this call: otherwise the worker process can never report itself ready.
	role := cfg.Runtime.ConsumerRole
	application.SetConsumersEnabled(consumesEvents(role, worker))
	if err := application.RunBackground(backgroundCtx, worker); err != nil {
		return err
	}
	ready := application.Ready(worker)
	deps := probes.Dependencies{
		DB:         application.Connections.SQL,
		Redis:      application.Connections.Redis,
		NATS:       application.NATS,
		NeedsDB:    true,
		NeedsCache: cfg.CacheDriver == config.DriverRedis,
		NeedsNATS:  cfg.BrokerDriver == config.DriverNATS,
	}
	routes := probes.Routes(deps, ready)
	if !worker {
		routes = append(routes, application.Routes()...)
	}
	server.AddRoutes(routes)

	defer server.Stop()
	if worker && !application.ConsumersReady() {
		log.Warn("event worker started without event consumers", "broker", cfg.BrokerDriver)
	}
	log.Info("service starting", "service", name, "address", address, "ready", ready, "db", cfg.DBDriver, "broker", cfg.BrokerDriver)
	server.Start()
	return nil
}

// consumesEvents decides whether the current process registers consumers.
// Local development runs a single API process, so "api" is the safe default;
// production can dedicate the worker via HR_CONSUMER_ROLE=worker.
func consumesEvents(role string, worker bool) bool {
	switch role {
	case "worker":
		return worker
	case "both":
		return true
	default:
		return !worker
	}
}

// splitHostPort splits an address such as 127.0.0.1:16060, falling back to the
// go-zero default when the value is empty or malformed.
func splitHostPort(address string) (string, int) {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return "127.0.0.1", 6060
	}
	port, convErr := strconv.Atoi(portText)
	if convErr != nil || port <= 0 || port > 65535 {
		return host, 6060
	}
	return host, port
}

// serviceMode maps the configured mode onto the go-zero constants, defaulting to
// development so an unset value keeps the previous behaviour.
func serviceMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case service.TestMode:
		return service.TestMode
	case service.RtMode:
		return service.RtMode
	case service.PreMode:
		return service.PreMode
	case service.ProMode:
		return service.ProMode
	default:
		return service.DevMode
	}
}

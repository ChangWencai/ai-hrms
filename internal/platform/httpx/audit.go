package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// auditWriteTimeout bounds the detached audit write after a response completes.
const auditWriteTimeout = 5 * time.Second

// AuditWrites records one audit event per successful mutating request. The
// engineering design requires every side-effecting operation to pass through the
// audit boundary; before this middleware only a handful of service methods wrote
// audit rows, so most writes left no trace while the API contract claimed they
// were audited.
//
// Action codes use "http:<METHOD>:<path>" so one request can be correlated with
// its idempotency record, which uses the same shape.
func AuditWrites(store *audit.Store, log *slog.Logger, skipPaths []string) Middleware {
	skipPatterns := append([]string(nil), skipPaths...)
	logger := log
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if store == nil || !MutatingMethod(r.Method) {
				next(w, r)
				return
			}
			recorder := &auditRecorder{ResponseWriter: w, status: http.StatusOK}
			next(recorder, r)
			if recorder.status < 200 || recorder.status >= 300 {
				return
			}
			actor, err := tenant.FromContext(r.Context())
			if err != nil || actor.TenantID == 0 || actor.MembershipID == 0 {
				return
			}
			path := r.URL.Path
			if matchesSkip(skipPatterns, r.Method, path) {
				return
			}
			// The business change already committed, so the audit write must not
			// depend on the request context being alive.
			auditCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), auditWriteTimeout)
			defer cancel()
			event := audit.Event{
				ActionCode:   "http:" + strings.ToUpper(r.Method) + ":" + path,
				ResourceType: auditResourceType(path),
			}
			if auditErr := store.Execute(auditCtx, event, func(*gorm.DB) error { return nil }); auditErr != nil {
				logger.Warn("could not record write audit",
					"method", r.Method, "path", path, "status", recorder.status, "error", auditErr.Error())
			}
		}
	}
}

// auditRecorder captures the response status without buffering the body.
type auditRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (r *auditRecorder) WriteHeader(status int) {
	if r.written {
		return
	}
	r.status = status
	r.written = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *auditRecorder) Write(body []byte) (int, error) {
	if !r.written {
		r.written = true
	}
	return r.ResponseWriter.Write(body)
}

// MutatingMethod reports whether an HTTP method changes state.
func MutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

// auditResourceType derives a coarse resource type from the path.
func auditResourceType(path string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for index := len(segments) - 1; index >= 0; index-- {
		segment := segments[index]
		if segment == "" || segment == "actions" || LooksLikeIdentifier(segment) {
			continue
		}
		return segment
	}
	return "resource"
}

// LooksLikeIdentifier reports whether a path segment is an opaque id.
func LooksLikeIdentifier(segment string) bool {
	if len(segment) < 3 {
		return false
	}
	for _, prefix := range []string{"t_", "mem_", "emp_", "emp-", "wfi_", "wtk_", "lv_", "req_", "idem_"} {
		if strings.HasPrefix(segment, prefix) {
			return true
		}
	}
	return false
}

// matchesSkip reports whether the request is already audited by its service layer.
// Entries use "METHOD /path-suffix" and match by suffix, which keeps parameterised paths
// simple to express while still avoiding duplicate audit rows for one action.
func matchesSkip(patterns []string, method, path string) bool {
	for _, pattern := range patterns {
		parts := strings.SplitN(pattern, " ", 2)
		if len(parts) != 2 {
			continue
		}
		if parts[0] != method {
			continue
		}
		// 后缀匹配:路径含租户与资源 ID,后缀更适合表达「哪个业务动作」。
		if strings.HasSuffix(path, parts[1]) {
			return true
		}
	}
	return false
}

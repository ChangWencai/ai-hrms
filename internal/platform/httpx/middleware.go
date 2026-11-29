package httpx

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
)

var requestIDPattern = regexp.MustCompile("^[A-Za-z0-9._:-]{1,96}$")

// Middleware matches go-zero rest.Middleware.
type Middleware func(next http.HandlerFunc) http.HandlerFunc

// RequestContext resolves correlation identifiers and the caller address.
func RequestContext() Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
			if !requestIDPattern.MatchString(requestID) {
				requestID = UUID()
			}
			traceID := traceIDFromTraceparent(r.Header.Get("traceparent"))
			spanID := randomHex(8)
			if traceID == "" {
				traceID = randomHex(16)
			}
			w.Header().Set("X-Request-ID", requestID)
			w.Header().Set("traceparent", "00-"+traceID+"-"+spanID+"-01")
			metadata := Metadata{RequestID: requestID, TraceID: traceID, SourceIP: clientIP(r)}
			next(w, r.WithContext(WithMetadata(r.Context(), metadata)))
		}
	}
}

func traceIDFromTraceparent(raw string) string {
	parts := strings.Split(raw, "-")
	if len(parts) != 4 || len(parts[1]) != 32 || len(parts[2]) != 16 {
		return ""
	}
	if _, err := hex.DecodeString(parts[1]); err != nil {
		return ""
	}
	return strings.ToLower(parts[1])
}

func randomHex(bytes int) string {
	buffer := make([]byte, bytes)
	if _, err := rand.Read(buffer); err != nil {
		return strings.Repeat("0", bytes*2)
	}
	return hex.EncodeToString(buffer)
}

func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

// Recover converts panics into safe internal errors.
func Recover(log *slog.Logger) Middleware {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					log.Error("recovered panic",
						"requestId", RequestID(r),
						"traceId", TraceID(r),
						"path", r.URL.Path,
						"stack", string(debug.Stack()),
					)
					WriteError(w, r, apperr.Internal)
				}
			}()
			next(w, r)
		}
	}
}

// CORS answers credentialed cross-origin requests from configured origins and
// handles browser preflight requests.
func CORS(origins []string) Middleware {
	allowed := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		allowed[strings.TrimSpace(origin)] = struct{}{}
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if _, ok := allowed[origin]; ok && origin != "" {
				header := w.Header()
				header.Set("Access-Control-Allow-Origin", origin)
				header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				header.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, If-Match, X-Request-ID, traceparent, Last-Event-ID, X-Upload-Token")
				header.Set("Access-Control-Expose-Headers", "X-Request-ID, ETag, Location, Retry-After")
				header.Set("Access-Control-Max-Age", "600")
				header.Add("Vary", "Origin")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next(w, r)
		}
	}
}

// Chain applies middlewares from outermost to innermost.
func Chain(handler http.HandlerFunc, middlewares ...Middleware) http.HandlerFunc {
	for index := len(middlewares) - 1; index >= 0; index-- {
		handler = middlewares[index](handler)
	}
	return handler
}

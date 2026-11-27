package httpx

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// maxReplayBodySize bounds how large a response may be before it is excluded from
// idempotent replay. Request bodies are capped at 1 MiB as well.
const maxReplayBodySize = 1 << 20

// responseRecorder captures the handler response so it can be stored and
// replayed for a retried request with the same idempotency key.
type responseRecorder struct {
	header      http.Header
	status      int
	body        bytes.Buffer
	wroteHeader bool
}

func newResponseRecorder() *responseRecorder {
	return &responseRecorder{header: make(http.Header), status: http.StatusOK}
}

func (r *responseRecorder) Header() http.Header { return r.header }

func (r *responseRecorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.status = status
	r.wroteHeader = true
}

func (r *responseRecorder) Write(data []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.body.Write(data)
}

// Idempotent replays the first response for a repeated mutating request that
// carries the same Idempotency-Key. Handlers that implement idempotency inside
// their own transaction (attendance requests, AI runs) are skipped so the two
// mechanisms never both claim the key.
func Idempotent(store *idempotency.Store, db *gorm.DB, skipPaths []string) Middleware {
	skipped := make(map[string]struct{}, len(skipPaths))
	for _, path := range skipPaths {
		skipped[path] = struct{}{}
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			default:
				next(w, r)
				return
			}
			key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
			if key == "" || store == nil || db == nil {
				next(w, r)
				return
			}
			if _, skip := skipped[r.URL.Path]; skip {
				next(w, r)
				return
			}
			actor, err := tenant.FromContext(r.Context())
			if err != nil {
				next(w, r)
				return
			}
			body, readErr := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if readErr != nil {
				WriteError(w, r, apperr.BadRequest.WithDetail("无法读取请求体。"))
				return
			}
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(body))
			requestHash := idempotency.HashRequest([]byte(r.Method + " " + r.URL.Path + " " + string(body)))
			operationCode := operationCodeFor(r.Method, r.URL.Path)

			// A completed record replays verbatim; an in-flight one is rejected.
			completed, lookupErr := store.LookupCompleted(r.Context(), db, actor.TenantID, operationCode, key)
			if lookupErr != nil {
				WriteError(w, r, apperr.Internal)
				return
			}
			if completed.Found {
				if !idempotency.HashesEqual(completed.RequestHash, requestHash) {
					// The key was reused with a different request. Replaying the old
					// response would let the client believe the new request succeeded.
					WriteError(w, r, apperr.New(409, "IDEMPOTENCY_KEY_REUSED", "Key reused", "相同幂等键已用于不同的请求内容，请使用新的幂等键。"))
					return
				}
				writeReplay(w, completed)
				return
			}

			recorder := newResponseRecorder()
			reservation, reserveErr := reserveKey(r, store, db, actor, operationCode, key, requestHash)
			if reserveErr != nil {
				WriteError(w, r, reserveErr)
				return
			}
			if reservation.Replay {
				completed, lookupErr = store.LookupCompleted(r.Context(), db, actor.TenantID, operationCode, key)
				if lookupErr != nil {
					WriteError(w, r, apperr.Internal)
					return
				}
				if completed.Found {
					writeReplay(w, completed)
					return
				}
				WriteError(w, r, idempotency.ErrInProgress)
				return
			}

			next(recorder, r)
			// Only successful and client-error outcomes are stored: a 5xx must be
			// retryable, so its reservation is released instead.
			if recorder.status >= 500 {
				_ = releaseKey(r, store, db, actor.TenantID, reservation.RecordID)
				copyResponse(w, recorder)
				return
			}
			contentType := recorder.header.Get("Content-Type")
			// Large payloads (exports, generated files) are not cached: storing them
			// would bloat the idempotency table, and replaying them is not useful.
			// The key is released so a retry is still allowed.
			if recorder.body.Len() > maxReplayBodySize {
				_ = releaseKey(r, store, db, actor.TenantID, reservation.RecordID)
				copyResponse(w, recorder)
				return
			}
			if storeErr := storeResponse(r, store, db, actor.TenantID, reservation.RecordID, recorder.status, contentType, recorder.body.Bytes()); storeErr != nil {
				_ = releaseKey(r, store, db, actor.TenantID, reservation.RecordID)
			}
			copyResponse(w, recorder)
		}
	}
}

// operationCodeFor scopes a key to one endpoint so the same key can be reused on
// a different route without replaying the wrong response.
func operationCodeFor(method, path string) string {
	return "http:" + method + ":" + path
}

func reserveKey(r *http.Request, store *idempotency.Store, db *gorm.DB, actor tenant.Context, operationCode, key string, requestHash []byte) (idempotency.Reservation, error) {
	var reservation idempotency.Reservation
	err := db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		reserved, reserveErr := store.Reserve(r.Context(), tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     operationCode,
			Key:               key,
			RequestHash:       requestHash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		reservation = reserved
		return nil
	})
	return reservation, err
}

func storeResponse(r *http.Request, store *idempotency.Store, db *gorm.DB, tenantID, recordID uint64, status int, contentType string, body []byte) error {
	return db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		return store.StoreResponse(r.Context(), tx, tenantID, recordID, status, contentType, body)
	})
}

func releaseKey(r *http.Request, store *idempotency.Store, db *gorm.DB, tenantID, recordID uint64) error {
	return db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		return store.Release(r.Context(), tx, tenantID, recordID)
	})
}

func writeReplay(w http.ResponseWriter, completed idempotency.CompletedResponse) {
	if completed.ContentType != "" {
		w.Header().Set("Content-Type", completed.ContentType)
	}
	w.Header().Set("Idempotent-Replayed", "true")
	w.WriteHeader(completed.Status)
	_, _ = w.Write(completed.Body)
}

func copyResponse(w http.ResponseWriter, recorder *responseRecorder) {
	for name, values := range recorder.header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(recorder.status)
	_, _ = w.Write(recorder.body.Bytes())
}

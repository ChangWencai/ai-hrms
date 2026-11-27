// Package httpx holds transport helpers shared by REST handlers: JSON problem
// details, strict request decoding, request metadata, cursor pagination and
// optimistic-concurrency helpers. It contains no business rules.
package httpx

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

const (
	maxBodyBytes    = 1 << 20
	defaultPageSize = 50
	maxPageSize     = 200
)

// Problem is the RFC 9457 representation used for every error response.
type Problem struct {
	Type     string              `json:"type"`
	Title    string              `json:"title"`
	Status   int                 `json:"status"`
	Detail   string              `json:"detail,omitempty"`
	Instance string              `json:"instance,omitempty"`
	Code     string              `json:"code"`
	TraceID  string              `json:"traceId,omitempty"`
	Errors   []apperr.FieldError `json:"errors,omitempty"`
}

// WriteJSON writes a JSON response with the given status code.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(body)
}

// WriteError renders any error as an RFC 9457 problem response.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	appError := apperr.From(err)
	if appError == nil {
		appError = apperr.Internal
	}
	problem := Problem{
		Type:     "https://api.aihr.example/problems/" + problemSlug(appError.Code),
		Title:    appError.Title,
		Status:   appError.Status,
		Detail:   appError.Detail,
		Instance: r.URL.Path,
		Code:     appError.Code,
		TraceID:  TraceID(r),
		Errors:   appError.Fields,
	}
	if appError.Status >= 500 && err != nil {
		slog.Error("request failed with a server error",
			"code", appError.Code,
			"path", r.URL.Path,
			"requestId", TraceID(r),
			"cause", err.Error(),
		)
	}
	WriteJSON(w, appError.Status, problem)
}

func problemSlug(code string) string {
	slug := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
	if slug == "" {
		return "internal-error"
	}
	return slug
}

// DecodeJSON strictly decodes a single JSON object from the request body and
// rejects unknown fields so a client cannot smuggle ignored security input.
func DecodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return apperr.BadRequest.WithDetail("请求体不能为空。")
	}
	// 先按上限+1 读取,超过上限时明确返回 413,而不是被截断后报成 JSON/字段校验错误。
	limited := io.LimitReader(r.Body, maxBodyBytes+1)
	raw, readErr := io.ReadAll(limited)
	if readErr != nil {
		return apperr.BadRequest.WithDetail("读取请求体失败。")
	}
	if int64(len(raw)) > maxBodyBytes {
		return apperr.PayloadTooLarge
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return decodeError(err)
	}
	if decoder.More() {
		return apperr.BadRequest.WithDetail("请求体只能包含一个 JSON 对象。")
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return apperr.BadRequest.WithDetail("请求体只能包含一个 JSON 对象。")
	}
	return nil
}

func decodeError(err error) error {
	var syntaxError *json.SyntaxError
	var typeError *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntaxError):
		return apperr.BadRequest.WithDetail("请求体不是合法的 JSON。")
	case errors.As(err, &typeError):
		field := typeError.Field
		if field == "" {
			field = "body"
		}
		return apperr.Validation(apperr.FieldError{Field: field, Code: "INVALID_TYPE", Message: "字段类型不正确。"})
	case errors.Is(err, io.EOF):
		return apperr.BadRequest.WithDetail("请求体不能为空。")
	default:
		return apperr.Validation(apperr.FieldError{Field: "body", Code: "UNKNOWN_FIELD", Message: "请求体包含不支持或未知的字段。"})
	}
}

type metadataKey struct{}

// Metadata carries per-request correlation identifiers.
type Metadata struct {
	RequestID string
	TraceID   string
	SourceIP  net.IP
}

// WithMetadata stores request metadata on the context.
func WithMetadata(ctx context.Context, metadata Metadata) context.Context {
	return context.WithValue(ctx, metadataKey{}, metadata)
}

// MetadataFrom reads request metadata from a context.
func MetadataFrom(ctx context.Context) Metadata {
	if ctx == nil {
		return Metadata{}
	}
	metadata, _ := ctx.Value(metadataKey{}).(Metadata)
	return metadata
}

// RequestID returns the correlation request identifier for the request.
func RequestID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if value := MetadataFrom(r.Context()).RequestID; value != "" {
		return value
	}
	return r.Header.Get("X-Request-ID")
}

// TraceID returns the W3C trace identifier or a safe generated value.
func TraceID(r *http.Request) string {
	if r == nil {
		return ""
	}
	return MetadataFrom(r.Context()).TraceID
}

// SourceIP returns the caller address recorded in audit events.
func SourceIP(r *http.Request) net.IP {
	if r == nil {
		return nil
	}
	if ip := MetadataFrom(r.Context()).SourceIP; ip != nil {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

// PathParam returns a go-zero route parameter by name.
func PathParam(r *http.Request, name string) string {
	vars := pathvar.Vars(r)
	if vars == nil {
		return ""
	}
	return vars[name]
}

// SetPathParams is used by tests and plain http.ServeMux adapters to provide
// go-zero compatible path parameters.
func SetPathParams(r *http.Request, params map[string]string) *http.Request {
	return pathvar.WithVars(r, params)
}

// ETag formats a resource version for the ETag response header.
func ETag(version uint64) string {
	return "\"" + strconv.FormatUint(version, 10) + "\""
}

// SetETag writes the resource version as a response ETag.
func SetETag(w http.ResponseWriter, version uint64) {
	w.Header().Set("ETag", ETag(version))
}

// IfMatch returns the expected resource version from the If-Match header.
func IfMatch(r *http.Request) (version uint64, present bool, err error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, false, nil
	}
	raw = strings.Trim(raw, "\"")
	if raw == "*" {
		return 0, true, nil
	}
	parsed, parseErr := strconv.ParseUint(raw, 10, 64)
	if parseErr != nil || parsed == 0 {
		return 0, true, apperr.BadRequest.WithDetail("If-Match 必须是资源的数字版本。")
	}
	return parsed, true, nil
}

// Cursor is an opaque, signed-by-server-value pagination token. The filter hash
// prevents a client from reusing a cursor with different filters.
type Cursor struct {
	Version    int    `json:"v"`
	TenantID   uint64 `json:"t"`
	FilterHash string `json:"f"`
	Key        string `json:"k"`
}

// EncodeCursor renders a cursor token.
func EncodeCursor(cursor Cursor) string {
	cursor.Version = 1
	payload, err := json.Marshal(cursor)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(payload)
}

// DecodeCursor parses and validates a cursor token for the expected tenant and
// filter hash.
func DecodeCursor(raw string, tenantID uint64, filterHash string) (Cursor, error) {
	if raw == "" {
		return Cursor{}, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return Cursor{}, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	var cursor Cursor
	if err := json.Unmarshal(payload, &cursor); err != nil || cursor.Version != 1 {
		return Cursor{}, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	if cursor.TenantID != tenantID || cursor.FilterHash != filterHash {
		return Cursor{}, apperr.BadRequest.WithDetail("分页游标与当前筛选条件不匹配。")
	}
	return cursor, nil
}

// CursorFilterHash derives a short stable hash from filter parts.
func CursorFilterHash(parts ...string) string {
	hash := sha256.Sum256([]byte(strings.Join(parts, "\u001f")))
	return hex.EncodeToString(hash[:8])
}

// Page describes the pagination block of a list response.
type Page struct {
	PageSize   int     `json:"pageSize"`
	NextCursor *string `json:"nextCursor"`
}

// List is the standard cursor list envelope.
type List[T any] struct {
	Items []T  `json:"items"`
	Page  Page `json:"page"`
}

// NewList builds a list envelope with a non-nil items slice.
func NewList[T any](items []T, pageSize int, nextCursor *string) List[T] {
	if items == nil {
		items = []T{}
	}
	return List[T]{Items: items, Page: Page{PageSize: pageSize, NextCursor: nextCursor}}
}

// PageParams reads and validates pageSize and cursor query parameters.
func PageParams(r *http.Request) (pageSize int, cursor string, err error) {
	pageSize = defaultPageSize
	if raw := strings.TrimSpace(r.URL.Query().Get("pageSize")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 || parsed > maxPageSize {
			return 0, "", apperr.BadRequest.WithDetail("pageSize 必须在 1 到 200 之间。")
		}
		pageSize = parsed
	}
	return pageSize, strings.TrimSpace(r.URL.Query().Get("cursor")), nil
}

// maxListLimit 是列表接口 limit 参数允许的最大值。
const maxListLimit = 200

// QueryLimit 解析并校验列表接口的 limit 查询参数。
//
// 未提供时返回 fallback；提供时必须落在 1..200 之间，否则返回错误。
// 之所以必须校验上界与下界：limit 会直接进入 SQL LIMIT 子句，
// 而 GORM 对负数 limit 会移除 LIMIT 条件，等于导出整张表。
func QueryLimit(r *http.Request, fallback int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		if fallback < 1 || fallback > maxListLimit {
			fallback = defaultPageSize
		}
		return fallback, nil
	}
	parsed, parseErr := strconv.Atoi(raw)
	if parseErr != nil || parsed < 1 || parsed > maxListLimit {
		return 0, apperr.BadRequest.WithDetail("limit 必须在 1 到 200 之间。")
	}
	return parsed, nil
}

// RandomID returns a random URL-safe identifier with the given prefix.
func RandomID(prefix string) string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return prefix
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buffer)
}

// UUID returns a random RFC 4122 version 4 identifier.
func UUID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return ""
	}
	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(buffer)
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}

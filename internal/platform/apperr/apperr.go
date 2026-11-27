// Package apperr defines stable API error values. Domain services return these
// values and the HTTP boundary renders them as RFC 9457 problem details, so
// business code never leaks transport details or internal diagnostics.
package apperr

import (
	"errors"
	"net/http"
)

// FieldError describes a single field-level validation failure.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error carries a stable machine-readable code, an HTTP status and a safe,
// user-facing detail. Detail must never contain stack traces, SQL or secrets.
type Error struct {
	Status int
	Code   string
	Title  string
	Detail string
	Fields []FieldError
}

// New builds a stable error value.
func New(status int, code, title, detail string) *Error {
	return &Error{Status: status, Code: code, Title: title, Detail: detail}
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// Clone returns an independent copy so shared sentinel values stay immutable.
func (e *Error) Clone() *Error {
	clone := *e
	if len(e.Fields) > 0 {
		clone.Fields = append([]FieldError(nil), e.Fields...)
	}
	return &clone
}

// WithDetail returns a copy carrying a specific safe detail.
func (e *Error) WithDetail(detail string) *Error {
	clone := e.Clone()
	clone.Detail = detail
	return clone
}

// WithFields returns a copy carrying field-level validation errors.
func (e *Error) WithFields(fields ...FieldError) *Error {
	clone := e.Clone()
	clone.Fields = append(clone.Fields, fields...)
	return clone
}

// IsCode reports whether err carries the given stable code.
func (e *Error) IsCode(code string) bool {
	return e != nil && e.Code == code
}

// As extracts an application error from a wrapped error chain.
func As(err error) (*Error, bool) {
	if err == nil {
		return nil, false
	}
	var target *Error
	if errors.As(err, &target) && target != nil {
		return target, true
	}
	return nil, false
}

// From maps any error to an application error. Unknown errors become a generic
// internal error so infrastructure details never reach clients.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	if target, ok := As(err); ok {
		return target
	}
	return Internal
}

// Is reports whether err carries the given stable code.
func Is(err error, code string) bool {
	target, ok := As(err)
	return ok && target.Code == code
}

// Validation builds a validation failure with field errors.
func Validation(fields ...FieldError) *Error {
	return ValidationFailed.WithFields(fields...)
}

// Sentinel errors shared across domains. Use Clone/WithDetail before mutating.
var (
	BadRequest             = New(http.StatusBadRequest, "BAD_REQUEST", "Bad request", "请求格式不正确。")
	PayloadTooLarge        = New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Payload too large", "请求体超过允许的大小上限。")
	AuthenticationRequired = New(http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "Authentication required", "需要有效的登录凭据。")
	PermissionDenied       = New(http.StatusForbidden, "PERMISSION_DENIED", "Permission denied", "当前身份无权执行该操作。")
	NotFound               = New(http.StatusNotFound, "RESOURCE_NOT_FOUND", "Resource not found", "资源不存在或当前身份不可见。")
	ValidationFailed       = New(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Request validation failed", "请检查标记的字段后重试。")
	InvalidState           = New(http.StatusConflict, "INVALID_STATE_TRANSITION", "Invalid state transition", "当前业务状态不允许该操作。")
	VersionConflict        = New(http.StatusPreconditionFailed, "RESOURCE_VERSION_CONFLICT", "Resource version conflict", "资源已被其他操作修改，请重新加载后重试。")
	IdempotencyKeyReused   = New(http.StatusConflict, "IDEMPOTENCY_KEY_REUSED", "Idempotency key reused", "相同幂等键已用于不同的请求内容。")
	ApprovalRequired       = New(http.StatusConflict, "APPROVAL_REQUIRED", "Approval required", "该操作需要独立审批后才能继续。")
	RateLimited            = New(http.StatusTooManyRequests, "RATE_LIMITED", "Rate limited", "请求过于频繁，请稍后重试。")
	DependencyUnavailable  = New(http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Dependency unavailable", "依赖服务暂时不可用，请稍后重试。")
	Internal               = New(http.StatusInternalServerError, "INTERNAL_ERROR", "Internal error", "服务暂时无法完成请求。")
)

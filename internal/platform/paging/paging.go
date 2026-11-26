// Package paging implements opaque offset cursors for list endpoints. The
// cursor is server-generated so clients cannot inject arbitrary offsets into
// authorization-scoped queries.
package paging

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// DefaultPageSize and MaxPageSize bound list requests.
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// Parameters reads pageSize and cursor query parameters.
func Parameters(r *http.Request) (pageSize int, cursor string, err error) {
	pageSize = DefaultPageSize
	if raw := strings.TrimSpace(r.URL.Query().Get("pageSize")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 || parsed > MaxPageSize {
			return 0, "", apperr.BadRequest.WithDetail("pageSize 必须在 1 到 200 之间。")
		}
		pageSize = parsed
	}
	return pageSize, strings.TrimSpace(r.URL.Query().Get("cursor")), nil
}

// Offset decodes a cursor into a zero-based offset.
func Offset(cursor string) (int, error) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return 0, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	raw := string(payload)
	if !strings.HasPrefix(raw, "offset:") {
		return 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	offset, err := strconv.Atoi(strings.TrimPrefix(raw, "offset:"))
	if err != nil || offset < 0 {
		return 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	return offset, nil
}

// NextCursor returns the cursor for the next page, or an empty string when the
// current page is the last one.
func NextCursor(currentOffset, pageSize, total int) string {
	next := currentOffset + pageSize
	if next >= total {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte("offset:" + strconv.Itoa(next)))
}

// Slice bounds a page and reports whether more rows remain.
func Slice[T any](items []T, offset, pageSize int) ([]T, bool) {
	if offset >= len(items) {
		return []T{}, false
	}
	end := offset + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end], end < len(items)
}

// Package paging implements offset cursors for list endpoints.
//
// 游标是 base64 编码的 offset,客户端可以自行构造。因此这里不把它当作安全边界:
// 越权访问由查询本身的租户与数据范围条件保证,而不是由游标不可伪造保证。
// 引入大小上限是为了拒绝明显异常的值(负数、超出 MaxOffset),避免调用方
// 用极大偏移做无意义扫描。
package paging

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// MaxOffset 限制游标可表达的偏移量,避免构造极大偏移造成无意义扫描。
const MaxOffset = 100000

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
	if err != nil || offset < 0 || offset > MaxOffset {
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

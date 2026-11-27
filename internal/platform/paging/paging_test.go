package paging

import (
	"encoding/base64"
	"testing"
)

// TestOffsetAcceptsGeneratedCursor 验证服务端生成的游标可被正确解析。
func TestOffsetAcceptsGeneratedCursor(t *testing.T) {
	cursor := NextCursor(0, 20, 100)
	offset, err := Offset(cursor)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if offset != 20 {
		t.Fatalf("offset = %d, want 20", offset)
	}
}

// TestOffsetRejectsInvalidCursors 验证非法与越界游标被拒绝。
func TestOffsetRejectsInvalidCursors(t *testing.T) {
	cases := []string{
		"not-base64!!",
		base64.RawURLEncoding.EncodeToString([]byte("page:1")),
		base64.RawURLEncoding.EncodeToString([]byte("offset:-1")),
		base64.RawURLEncoding.EncodeToString([]byte("offset:abc")),
		// 超过 MaxOffset 的极大偏移应被拒绝,避免无意义扫描。
		base64.RawURLEncoding.EncodeToString([]byte("offset:999999999")),
	}
	for _, cursor := range cases {
		if _, err := Offset(cursor); err == nil {
			t.Fatalf("游标 %q 应被拒绝", cursor)
		}
	}
}

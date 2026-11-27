package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestQueryLimitRejectsUnboundedValues 确保 limit 的下界与上界被强制：
// GORM 会把负数 limit 当作「移除 LIMIT 条件」，未校验等于允许导出整表。
func TestQueryLimitRejectsUnboundedValues(t *testing.T) {
	cases := []string{"-1", "0", "201", "99999999", "abc", "1.5"}
	for _, raw := range cases {
		request := httptest.NewRequest(http.MethodGet, "/v1/test?limit="+raw, nil)
		if _, err := QueryLimit(request, 50); err == nil {
			t.Fatalf("limit=%s 应被拒绝", raw)
		}
	}
}

// TestQueryLimitAcceptsValidValues 确保合法值被原样采用，缺省回退到默认值。
func TestQueryLimitAcceptsValidValues(t *testing.T) {
	for _, raw := range []string{"1", "50", "200"} {
		request := httptest.NewRequest(http.MethodGet, "/v1/test?limit="+raw, nil)
		got, err := QueryLimit(request, 50)
		if err != nil {
			t.Fatalf("limit=%s 不应报错: %v", raw, err)
		}
		if got != map[string]int{"1": 1, "50": 50, "200": 200}[raw] {
			t.Fatalf("limit=%s 解析错误: %d", raw, got)
		}
	}
	empty := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	if got, err := QueryLimit(empty, 50); err != nil || got != 50 {
		t.Fatalf("缺省应回退 50, got %d err %v", got, err)
	}
}

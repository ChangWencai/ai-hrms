package paging

import (
	"net/http/httptest"
	"testing"
)

func TestParametersDefaultsAndBounds(t *testing.T) {
	request := httptest.NewRequest("GET", "/items", nil)
	pageSize, cursor, err := Parameters(request)
	if err != nil || pageSize != DefaultPageSize || cursor != "" {
		t.Fatalf("defaults = %d %q %v", pageSize, cursor, err)
	}
	request = httptest.NewRequest("GET", "/items?pageSize=20&cursor=abc", nil)
	pageSize, cursor, err = Parameters(request)
	if err != nil || pageSize != 20 || cursor != "abc" {
		t.Fatalf("explicit = %d %q %v", pageSize, cursor, err)
	}
	for _, invalid := range []string{"0", "-1", "201", "abc"} {
		request = httptest.NewRequest("GET", "/items?pageSize="+invalid, nil)
		if _, _, err := Parameters(request); err == nil {
			t.Fatalf("pageSize=%s must be rejected", invalid)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	if offset, err := Offset(""); err != nil || offset != 0 {
		t.Fatalf("empty cursor = %d %v", offset, err)
	}
	cursor := NextCursor(0, 10, 25)
	if cursor == "" {
		t.Fatal("expected a next cursor when more rows remain")
	}
	offset, err := Offset(cursor)
	if err != nil || offset != 10 {
		t.Fatalf("decoded offset = %d %v", offset, err)
	}
	if NextCursor(20, 10, 25) != "" {
		t.Fatal("last page must not return a cursor")
	}
	if NextCursor(10, 10, 20) != "" {
		t.Fatal("exactly complete page must not return a cursor")
	}
}

func TestCursorRejectsTampering(t *testing.T) {
	for _, invalid := range []string{"not-base64!!", "Zm9v", "b2Zmc2V0Oi0x", "b2Zmc2V0OmFiYw"} {
		if _, err := Offset(invalid); err == nil {
			t.Fatalf("cursor %q must be rejected", invalid)
		}
	}
}

func TestSliceBoundsAndHasMore(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	page, more := Slice(items, 0, 2)
	if len(page) != 2 || page[0] != 1 || !more {
		t.Fatalf("first page = %v more=%v", page, more)
	}
	page, more = Slice(items, 4, 2)
	if len(page) != 1 || page[0] != 5 || more {
		t.Fatalf("last page = %v more=%v", page, more)
	}
	page, more = Slice(items, 10, 2)
	if len(page) != 0 || more {
		t.Fatalf("out of range = %v more=%v", page, more)
	}
	page, more = Slice([]int{}, 0, 10)
	if len(page) != 0 || more {
		t.Fatalf("empty = %v more=%v", page, more)
	}
}

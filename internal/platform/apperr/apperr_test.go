package apperr

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestFromMapsUnknownErrorsToInternal(t *testing.T) {
	mapped := From(errors.New("database exploded at 10.0.0.1"))
	if mapped.Code != "INTERNAL_ERROR" || mapped.Status != http.StatusInternalServerError {
		t.Fatalf("From() = %+v, want internal error", mapped)
	}
	if mapped.Detail == "" || mapped.Detail == "database exploded at 10.0.0.1" {
		t.Fatalf("internal error detail leaked diagnostics: %q", mapped.Detail)
	}
}

func TestWithDetailDoesNotMutateSentinel(t *testing.T) {
	custom := ValidationFailed.WithDetail("自定义说明")
	if ValidationFailed.Detail == "自定义说明" {
		t.Fatal("sentinel was mutated by WithDetail")
	}
	if custom.Detail != "自定义说明" {
		t.Fatalf("custom.Detail = %q", custom.Detail)
	}
}

func TestWrappedErrorsKeepCode(t *testing.T) {
	wrapped := fmt.Errorf("layer: %w", NotFound)
	mapped, ok := As(wrapped)
	if !ok || mapped.Status != http.StatusNotFound {
		t.Fatalf("As(wrapped) = %+v, %v", mapped, ok)
	}
	if !Is(wrapped, "RESOURCE_NOT_FOUND") {
		t.Fatal("Is() did not detect the wrapped code")
	}
}

func TestValidationCarriesFields(t *testing.T) {
	err := Validation(FieldError{Field: "startAt", Code: "MUST_BE_BEFORE_END", Message: "开始时间必须早于结束时间。"})
	if err.Status != http.StatusUnprocessableEntity || len(err.Fields) != 1 {
		t.Fatalf("Validation() = %+v", err)
	}
}

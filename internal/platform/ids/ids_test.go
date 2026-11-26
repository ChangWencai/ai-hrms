package ids

import (
	"strings"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	for _, id := range []uint64{1, 42, 1 << 40, 1<<63 + 7} {
		encoded := Encode(Tenant, id)
		if !strings.HasPrefix(encoded, Tenant) {
			t.Fatalf("Encode(%d) = %q, want tenant prefix", id, encoded)
		}
		decoded, err := Decode(Tenant, encoded)
		if err != nil || decoded != id {
			t.Fatalf("Decode(%q) = %d, %v; want %d", encoded, decoded, err, id)
		}
	}
}

func TestDecodeRejectsWrongPrefixOrGarbage(t *testing.T) {
	cases := []string{"x_1", "t_", "t_ABC", "t_0", "t_zz-1"}
	for _, value := range cases {
		if _, err := Decode(Tenant, value); err == nil {
			t.Fatalf("Decode(%q) accepted an invalid identifier", value)
		}
	}
}

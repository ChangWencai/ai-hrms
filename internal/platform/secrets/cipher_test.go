package secrets

import (
	"bytes"
	"testing"
)

func testCipher(t *testing.T) *Cipher {
	t.Helper()
	key := bytes.Repeat([]byte{0x2a}, 32)
	lookupKey := bytes.Repeat([]byte{0x11}, 32)
	cipher, err := New(key, lookupKey)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return cipher
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	cipher := testCipher(t)
	sealed, err := cipher.EncryptString("13800001111")
	if err != nil {
		t.Fatalf("EncryptString() error = %v", err)
	}
	if bytes.Contains(sealed, []byte("13800001111")) {
		t.Fatal("ciphertext contains the plaintext")
	}
	plain, err := cipher.DecryptString(sealed)
	if err != nil || plain != "13800001111" {
		t.Fatalf("DecryptString() = %q, %v", plain, err)
	}
}

func TestEncryptUsesRandomNonce(t *testing.T) {
	cipher := testCipher(t)
	first, _ := cipher.EncryptString("same")
	second, _ := cipher.EncryptString("same")
	if bytes.Equal(first, second) {
		t.Fatal("two encryptions of the same value are identical")
	}
}

func TestDecryptRejectsTamperedCiphertext(t *testing.T) {
	cipher := testCipher(t)
	sealed, _ := cipher.EncryptString("secret")
	sealed[len(sealed)-1] ^= 0xff
	if _, err := cipher.Decrypt(sealed); err == nil {
		t.Fatal("Decrypt() accepted tampered ciphertext")
	}
}

func TestLookupHashIsDeterministicAndKeyed(t *testing.T) {
	cipher := testCipher(t)
	first := cipher.LookupHash(NormalizeEmail("  HR@Example.COM "))
	second := cipher.LookupHash(NormalizeEmail("hr@example.com"))
	if !bytes.Equal(first, second) {
		t.Fatal("normalized email hash is not deterministic")
	}
	other, err := New(bytes.Repeat([]byte{0x2a}, 32), bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if bytes.Equal(first, other.LookupHash(NormalizeEmail("hr@example.com"))) {
		t.Fatal("lookup hash is not keyed")
	}
}

func TestNewRejectsShortKeys(t *testing.T) {
	if _, err := New(make([]byte, 16), bytes.Repeat([]byte{1}, 32)); err == nil {
		t.Fatal("New() accepted a short encryption key")
	}
	if _, err := New(bytes.Repeat([]byte{1}, 32), make([]byte, 4)); err == nil {
		t.Fatal("New() accepted a short lookup key")
	}
}

func TestNormalizePhone(t *testing.T) {
	if got := NormalizePhone("+86 138-0000-1111"); got != "13800001111" {
		t.Fatalf("NormalizePhone() = %q", got)
	}
}

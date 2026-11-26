// Package secrets provides application-layer envelope encryption and
// deterministic lookup hashes for sensitive columns and equality searches.
// Keys are supplied by the environment; production deployments should source
// them from a managed KMS instead of a local file.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"
)

const keySize = 32

// Cipher encrypts sensitive field values and derives non-reversible lookup
// hashes. It is safe for concurrent use.
type Cipher struct {
	aead      cipher.AEAD
	lookupKey []byte
}

// New builds a cipher from a 32-byte encryption key and a lookup key.
func New(key, lookupKey []byte) (*Cipher, error) {
	if len(key) != keySize {
		return nil, errors.New("encryption key must be 32 bytes")
	}
	if len(lookupKey) < 16 {
		return nil, errors.New("lookup key must be at least 16 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("could not initialize cipher")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("could not initialize AEAD")
	}
	return &Cipher{aead: aead, lookupKey: append([]byte(nil), lookupKey...)}, nil
}

// Encrypt seals plaintext as versioned nonce + ciphertext.
func (c *Cipher) Encrypt(plain []byte) ([]byte, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, errors.New("could not generate nonce")
	}
	sealed := make([]byte, 0, 1+len(nonce)+len(plain)+c.aead.Overhead())
	sealed = append(sealed, 1)
	sealed = append(sealed, nonce...)
	return c.aead.Seal(sealed, nonce, plain, nil), nil
}

// Decrypt opens a value produced by Encrypt.
func (c *Cipher) Decrypt(sealed []byte) ([]byte, error) {
	if len(sealed) < 1+c.aead.NonceSize()+c.aead.Overhead() {
		return nil, errors.New("ciphertext is malformed")
	}
	version := sealed[0]
	if version != 1 {
		return nil, errors.New("unsupported ciphertext version")
	}
	nonce := sealed[1 : 1+c.aead.NonceSize()]
	plain, err := c.aead.Open(nil, nonce, sealed[1+c.aead.NonceSize():], nil)
	if err != nil {
		return nil, errors.New("could not decrypt value")
	}
	return plain, nil
}

// EncryptString seals a string value.
func (c *Cipher) EncryptString(value string) ([]byte, error) {
	return c.Encrypt([]byte(value))
}

// DecryptString opens a sealed string value.
func (c *Cipher) DecryptString(sealed []byte) (string, error) {
	plain, err := c.Decrypt(sealed)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// LookupHash returns a deterministic HMAC-SHA256 digest for equality lookups.
func (c *Cipher) LookupHash(values ...string) []byte {
	mac := hmac.New(sha256.New, c.lookupKey)
	for _, value := range values {
		mac.Write([]byte(value))
		mac.Write([]byte{0})
	}
	return mac.Sum(nil)
}

// NormalizeEmail lower-cases and trims an email for lookup hashing.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizePhone strips common separators from a Chinese mobile number.
func NormalizePhone(phone string) string {
	normalized := strings.TrimSpace(phone)
	normalized = strings.TrimPrefix(normalized, "+86")
	replacer := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "")
	return replacer.Replace(normalized)
}

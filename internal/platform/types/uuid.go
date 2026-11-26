// Package types provides shared database value types: opaque 16-byte UUID
// values stored as BINARY(16) and JSON documents stored as JSON/TEXT.
package types

import (
	"crypto/rand"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// UUID is a 16-byte globally unique identifier.
type UUID [16]byte

var (
	// ErrMalformedUUID is returned when a UUID string cannot be parsed.
	ErrMalformedUUID = errors.New("malformed UUID")
)

// NewUUID generates a random RFC 4122 version 4 UUID.
func NewUUID() (UUID, error) {
	var value UUID
	if _, err := rand.Read(value[:]); err != nil {
		return UUID{}, errors.New("could not generate UUID")
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return value, nil
}

// ParseUUID parses a canonical UUID string with or without dashes.
func ParseUUID(raw string) (UUID, error) {
	cleaned := make([]byte, 0, 32)
	for i := 0; i < len(raw); i++ {
		if raw[i] == '-' {
			continue
		}
		cleaned = append(cleaned, raw[i])
	}
	if len(cleaned) != 32 {
		return UUID{}, ErrMalformedUUID
	}
	var value UUID
	if _, err := hex.Decode(value[:], cleaned); err != nil {
		return UUID{}, ErrMalformedUUID
	}
	return value, nil
}

// String renders the canonical dashed representation.
func (u UUID) String() string {
	encoded := hex.EncodeToString(u[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}

// IsZero reports whether the UUID is the zero value.
func (u UUID) IsZero() bool {
	return u == UUID{}
}

// Value implements driver.Valuer for BINARY(16) storage.
func (u UUID) Value() (driver.Value, error) {
	return u[:], nil
}

// Scan implements sql.Scanner for BINARY(16) and TEXT columns.
func (u *UUID) Scan(src any) error {
	switch value := src.(type) {
	case nil:
		*u = UUID{}
		return nil
	case []byte:
		if len(value) != 16 {
			return ErrMalformedUUID
		}
		copy(u[:], value)
		return nil
	case string:
		parsed, err := ParseUUID(value)
		if err != nil {
			return ErrMalformedUUID
		}
		*u = parsed
		return nil
	default:
		return fmt.Errorf("cannot scan %T into UUID", src)
	}
}

// MarshalJSON renders the UUID as a canonical string.
func (u UUID) MarshalJSON() ([]byte, error) {
	return json.Marshal(u.String())
}

// UnmarshalJSON parses a canonical UUID string.
func (u *UUID) UnmarshalJSON(data []byte) error {
	if len(data) < 2 || data[0] != '"' || data[len(data)-1] != '"' {
		return ErrMalformedUUID
	}
	parsed, err := ParseUUID(string(data[1 : len(data)-1]))
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// JSON is a JSON document stored as TEXT/JSON.
type JSON []byte

// Value implements driver.Valuer.
func (j JSON) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

// Scan implements sql.Scanner.
func (j *JSON) Scan(src any) error {
	switch value := src.(type) {
	case nil:
		*j = nil
		return nil
	case []byte:
		*j = append((*j)[:0], value...)
		return nil
	case string:
		*j = append((*j)[:0], value...)
		return nil
	default:
		return fmt.Errorf("cannot scan %T into JSON", src)
	}
}

// MarshalJSON forwards the raw JSON document.
func (j JSON) MarshalJSON() ([]byte, error) {
	if len(j) == 0 {
		return []byte("null"), nil
	}
	return j, nil
}

// UnmarshalJSON stores a copy of the raw JSON document.
func (j *JSON) UnmarshalJSON(data []byte) error {
	*j = append((*j)[:0], data...)
	return nil
}

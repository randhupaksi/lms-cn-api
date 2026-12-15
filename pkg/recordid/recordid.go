// Package recordid defines the compact, reversible representation used for
// persistent LMS record identifiers. Authentication session IDs and opaque
// credentials deliberately do not use this package.
package recordid

import (
	"encoding/base32"
	"errors"
	"strings"

	"github.com/google/uuid"
)

const EncodedLength = 26

var (
	ErrInvalid = errors.New("invalid record id")
	encoding   = base32.HexEncoding.WithPadding(base32.NoPadding)
)

// New returns a lowercase Base32hex encoding of a random UUIDv4. The encoding
// preserves all 128 bits and stays lowercase so case-insensitive MySQL
// collations cannot merge identifiers that differ only by letter case.
func New() string {
	id := uuid.New()
	return encode(id[:])
}

// FromUUID converts a legacy UUID to its stable compact record ID.
func FromUUID(value string) (string, error) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return "", ErrInvalid
	}
	return encode(id[:]), nil
}

// Normalize accepts either a legacy UUID or a compact record ID and returns
// the compact representation. It does not accept arbitrary opaque values.
func Normalize(value string) (string, error) {
	value = strings.TrimSpace(value)
	if id, err := uuid.Parse(value); err == nil {
		return encode(id[:]), nil
	}
	if _, err := Decode(value); err != nil {
		return "", ErrInvalid
	}
	return value, nil
}

// Decode expands a compact record ID to its UUID representation. It is
// lossless and is useful for migration rollback and compatibility checks.
func Decode(value string) (uuid.UUID, error) {
	var id uuid.UUID
	if len(value) != EncodedLength || value != strings.ToLower(value) {
		return id, ErrInvalid
	}
	decoded, err := encoding.DecodeString(strings.ToUpper(value))
	if err != nil || len(decoded) != len(id) {
		return id, ErrInvalid
	}
	if encode(decoded) != value {
		return id, ErrInvalid
	}
	copy(id[:], decoded)
	return id, nil
}

// Expand returns a canonical UUID for a compact ID, while leaving an existing
// legacy UUID in canonical form. Other strings are rejected.
func Expand(value string) (string, error) {
	value = strings.TrimSpace(value)
	if id, err := uuid.Parse(value); err == nil {
		return id.String(), nil
	}
	id, err := Decode(value)
	if err != nil {
		return "", ErrInvalid
	}
	return id.String(), nil
}

// LookupValues returns the legacy UUID and compact forms of a record ID for
// database lookups across records created before and after compact IDs were
// introduced. It preserves the supplied representation first, then adds the
// canonical equivalent forms without duplicates.
func LookupValues(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	compact, err := Normalize(value)
	if err != nil {
		return nil, err
	}
	expanded, err := Expand(compact)
	if err != nil {
		return nil, err
	}

	values := make([]string, 0, 3)
	for _, candidate := range []string{value, compact, expanded} {
		duplicate := false
		for _, existing := range values {
			if strings.EqualFold(existing, candidate) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			values = append(values, candidate)
		}
	}
	return values, nil
}

// Equivalent reports whether two valid record IDs refer to the same UUID,
// regardless of whether either uses the legacy or compact representation.
func Equivalent(left, right string) bool {
	leftID, leftErr := Normalize(left)
	rightID, rightErr := Normalize(right)
	return leftErr == nil && rightErr == nil && leftID == rightID
}

func encode(value []byte) string {
	return strings.ToLower(encoding.EncodeToString(value))
}

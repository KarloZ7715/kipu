// Package auth implements password hashing, session management, and tenant-aware
// principal loading for the Kipu API.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// OWASP recommended Argon2id baseline parameters for web authentication.
const (
	argonMemory  uint32 = 19 * 1024 // 19 MiB
	argonTime    uint32 = 2
	argonThreads uint8  = 1
	argonSaltLen        = 16
	argonKeyLen  uint32 = 32

	// Upper bounds for stored PHC hashes to guard against corrupt/malicious
	// parameters causing excessive memory or CPU work during verification.
	maxArgonMemory  = 256 * 1024 // 256 MiB
	maxArgonTime    = 16
	maxArgonThreads = 16
	maxArgonSaltLen = 64
	maxArgonKeyLen  = 1024
)

// dummyHash is a valid PHC Argon2id hash with the production parameters used
// to equalize login response time when an email does not exist.
const dummyHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" //nolint:gosec // G101: dummy timing-equalization fixture, not a credential.

// ErrInvalidHash is returned when a stored password hash is not a valid PHC Argon2id string.
var ErrInvalidHash = errors.New("auth: invalid argon2id hash format")

// HashPassword hashes password with Argon2id using OWASP parameters and
// returns a standard PHC-encoded string.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("auth: password must not be empty")
	}

	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: generate salt: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword checks password against a PHC-encoded Argon2id hash using
// constant-time comparison. Parameters are parsed strictly from encoded so
// cost can be upgraded without breaking existing hashes.
func VerifyPassword(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, ErrInvalidHash
	}

	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return false, ErrInvalidHash
	}

	memory, iterations, threads, err := parseArgonParams(parts[3])
	if err != nil {
		return false, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 || len(salt) > maxArgonSaltLen {
		return false, ErrInvalidHash
	}

	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 || len(expected) > maxArgonKeyLen {
		return false, ErrInvalidHash
	}

	// #nosec G115 -- len(expected) is bounded to [1, maxArgonKeyLen] above.
	derived := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(expected)))
	return subtle.ConstantTimeCompare(expected, derived) == 1, nil
}

func parseArgonParams(raw string) (memory, iterations uint32, threads uint8, err error) {
	fields := strings.Split(raw, ",")
	if len(fields) != 3 {
		return 0, 0, 0, ErrInvalidHash
	}

	m, ok := parseUintField(fields[0], "m=", 1, maxArgonMemory)
	if !ok {
		return 0, 0, 0, ErrInvalidHash
	}
	t, ok := parseUintField(fields[1], "t=", 1, maxArgonTime)
	if !ok {
		return 0, 0, 0, ErrInvalidHash
	}
	p, ok := parseUintField(fields[2], "p=", 1, maxArgonThreads)
	if !ok {
		return 0, 0, 0, ErrInvalidHash
	}

	// #nosec G115 -- m, t, p are bounded above by maxArgon* constants.
	return uint32(m), uint32(t), uint8(p), nil
}

func parseUintField(field, prefix string, minVal, maxVal uint64) (uint64, bool) {
	valStr, ok := strings.CutPrefix(field, prefix)
	if !ok || valStr == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(valStr, 10, 64)
	if err != nil || v < minVal || v > maxVal {
		return 0, false
	}
	return v, true
}

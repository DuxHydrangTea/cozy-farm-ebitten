// Package auth provides bounded authentication primitives for the MMO
// server. It does not persist credentials or make authorization decisions.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinPasswordBytes = 12
	MaxPasswordBytes = 128

	passwordMemoryKB     uint32 = 64 * 1024
	passwordTime         uint32 = 3
	passwordThreads      uint8  = 1
	passwordSaltSize            = 16
	passwordKeySize             = 32
	maxPasswordHashBytes        = 256
)

var ErrInvalidPassword = errors.New("password must be valid UTF-8 and within byte-length policy")

type passwordParams struct {
	memory, time uint32
	threads      uint8
}

var phcBase64 = base64.RawStdEncoding.Strict()

func validPassword(password string) bool {
	return len(password) >= MinPasswordBytes && len(password) <= MaxPasswordBytes && utf8.ValidString(password)
}

// HashPassword accepts a password verbatim and returns a canonical Argon2id
// PHC string with a fresh independent cryptographic salt. The returned hash,
// never the password, belongs in the user's credential record.
func HashPassword(password string) (string, error) {
	if !validPassword(password) {
		return "", ErrInvalidPassword
	}
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	p := passwordParams{memory: passwordMemoryKB, time: passwordTime, threads: passwordThreads}
	key := argon2.IDKey([]byte(password), salt, p.time, p.memory, p.threads, passwordKeySize)
	defer clear(key)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.memory, p.time, p.threads, phcBase64.EncodeToString(salt), phcBase64.EncodeToString(key)), nil
}

// parseNumber rejects signs, leading zeros and overlong values before
// performing arithmetic. The PHC field order is fixed by this package.
func parseNumber(field, prefix string, maximum uint64) (uint64, bool) {
	if !strings.HasPrefix(field, prefix) {
		return 0, false
	}
	n := field[len(prefix):]
	if len(n) == 0 || len(n) > 10 || len(n) > 1 && n[0] == '0' {
		return 0, false
	}
	for i := range len(n) {
		if n[i] < '0' || n[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(n, 10, 32)
	return v, err == nil && v <= maximum
}

func parsePasswordHash(encoded string) (passwordParams, []byte, []byte, bool) {
	if len(encoded) == 0 || len(encoded) > maxPasswordHashBytes {
		return passwordParams{}, nil, nil, false
	}
	fields := strings.Split(encoded, "$")
	if len(fields) != 6 || fields[0] != "" || fields[1] != "argon2id" || fields[2] != "v=19" {
		return passwordParams{}, nil, nil, false
	}
	params := strings.Split(fields[3], ",")
	if len(params) != 3 {
		return passwordParams{}, nil, nil, false
	}
	m, okM := parseNumber(params[0], "m=", uint64(passwordMemoryKB))
	t, okT := parseNumber(params[1], "t=", uint64(passwordTime))
	p, okP := parseNumber(params[2], "p=", 2)
	// The bounds prevent attacker-controlled allocation/CPU escalation
	// from a corrupt credential record, while refusing weak hashes.
	if !okM || !okT || !okP || m < 19*1024 || t < 2 || p < 1 {
		return passwordParams{}, nil, nil, false
	}
	if len(fields[4]) != phcBase64.EncodedLen(passwordSaltSize) || len(fields[5]) != phcBase64.EncodedLen(passwordKeySize) {
		return passwordParams{}, nil, nil, false
	}
	salt, err := phcBase64.DecodeString(fields[4])
	if err != nil || len(salt) != passwordSaltSize || phcBase64.EncodeToString(salt) != fields[4] {
		return passwordParams{}, nil, nil, false
	}
	digest, err := phcBase64.DecodeString(fields[5])
	if err != nil || len(digest) != passwordKeySize || phcBase64.EncodeToString(digest) != fields[5] {
		return passwordParams{}, nil, nil, false
	}
	return passwordParams{memory: uint32(m), time: uint32(t), threads: uint8(p)}, salt, digest, true
}

// VerifyPassword verifies a bounded PHC hash with constant-time digest
// comparison. Callers must rate-limit attempts and perform equivalent dummy
// work for nonexistent accounts to avoid exposing username enumeration.
func VerifyPassword(password, encoded string) bool {
	if !validPassword(password) {
		return false
	}
	p, salt, expected, ok := parsePasswordHash(encoded)
	if !ok {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, p.time, p.memory, p.threads, passwordKeySize)
	defer clear(actual)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

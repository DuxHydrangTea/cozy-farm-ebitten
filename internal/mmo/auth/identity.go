package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

const (
	MinUsernameBytes = 3
	MaxUsernameBytes = 32
	tokenBytes       = 32
)

var (
	ErrInvalidUsername = errors.New("invalid username")
	ErrInvalidToken    = errors.New("invalid token")
)

func usernameAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// NormalizeUsername produces the canonical ASCII username key. Display
// names are separate; whitespace and Unicode lookalikes are rejected rather
// than silently mapped. Use a UNIQUE constraint on this canonical key.
func NormalizeUsername(username string) (string, error) {
	if len(username) < MinUsernameBytes || len(username) > MaxUsernameBytes || !usernameAlnum(username[0]) || !usernameAlnum(username[len(username)-1]) {
		return "", ErrInvalidUsername
	}
	normalized := []byte(username)
	for i, b := range normalized {
		if !usernameAlnum(b) && b != '_' && b != '-' {
			return "", ErrInvalidUsername
		}
		if b >= 'A' && b <= 'Z' {
			normalized[i] += 'a' - 'A'
		}
	}
	return string(normalized), nil
}

var tokenEncoding = base64.RawURLEncoding.Strict()

// GenerateToken returns an opaque 256-bit credential for access or refresh
// sessions. Only return this plaintext to its authenticated recipient.
func GenerateToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	defer clear(raw)
	return tokenEncoding.EncodeToString(raw), nil
}

// DigestToken validates the canonical token encoding, then hashes the
// exact bearer credential. Persist only this digest (e.g. PostgreSQL BYTEA).
func DigestToken(token string) ([sha256.Size]byte, error) {
	if len(token) != tokenEncoding.EncodedLen(tokenBytes) {
		return [sha256.Size]byte{}, ErrInvalidToken
	}
	raw, err := tokenEncoding.DecodeString(token)
	if err != nil || len(raw) != tokenBytes || tokenEncoding.EncodeToString(raw) != token {
		return [sha256.Size]byte{}, ErrInvalidToken
	}
	defer clear(raw)
	return sha256.Sum256([]byte(token)), nil
}

// GenerateUUID generates a random RFC 4122 version 4 resource identifier.
// This identifier is not an authorization secret.
func GenerateUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	s := hex.EncodeToString(raw[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
}

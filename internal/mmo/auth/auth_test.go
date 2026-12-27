package auth

import (
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	const password = "Mật khẩu QA-2026!"
	first, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || strings.Contains(first, password) || !strings.HasPrefix(first, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Fatal("hash is not independent canonical PHC")
	}
	if !VerifyPassword(password, first) || !VerifyPassword(password, second) || VerifyPassword(password+"x", first) || VerifyPassword(" "+password, first) {
		t.Fatal("verification failure")
	}
	p, salt, key, ok := parsePasswordHash(first)
	if !ok || p.memory != passwordMemoryKB || p.time != passwordTime || p.threads != passwordThreads || len(salt) != 16 || len(key) != 32 {
		t.Fatal("bad encoded parameters")
	}
}

func TestPasswordPolicyMalformedPHC(t *testing.T) {
	for _, password := range []string{"", strings.Repeat("a", MinPasswordBytes-1), strings.Repeat("a", MaxPasswordBytes+1), strings.Repeat("a", 12) + "\xff"} {
		if value, err := HashPassword(password); value != "" || !errors.Is(err, ErrInvalidPassword) {
			t.Fatal("unexpected password policy acceptance")
		}
	}
	for _, n := range []int{MinPasswordBytes, MaxPasswordBytes} {
		password := strings.Repeat("a", n)
		if !validPassword(password) {
			t.Fatal("valid boundary rejected")
		}
	}
	const valid = "dummy-password-for-test"
	hash, err := HashPassword(valid)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(hash, "$")
	for _, malformed := range []string{
		"", strings.Repeat("$", maxPasswordHashBytes+1),
		strings.Replace(hash, "argon2id", "argon2i", 1),
		strings.Replace(hash, "v=19", "v=16", 1),
		strings.Replace(hash, "m=65536", "m=4294967295", 1),
		strings.Replace(hash, "m=65536", "m=00065536", 1),
		strings.Replace(hash, "m=65536", "m=19000", 1),
		strings.Replace(hash, "m=65536", "m=-1", 1),
		strings.Replace(hash, "t=3", "t=99999999", 1),
		strings.Replace(hash, "t=3", "t=1", 1),
		strings.Replace(hash, "p=1", "p=255", 1),
		strings.Replace(hash, "p=1", "p=0", 1),
		strings.Replace(hash, "p=1", "p=+1", 1),
		strings.Replace(hash, "t=3,p=1", "p=1,t=3", 1),
		strings.Replace(hash, "p=1", "p=1,m=65536", 1),
		hash + "$", hash + "=", strings.Join(fields[:5], "$"),
		strings.Replace(hash, fields[4], "AA", 1),
		strings.Replace(hash, fields[5], strings.Repeat("!", len(fields[5])), 1),
	} {
		if _, _, _, ok := parsePasswordHash(malformed); ok || VerifyPassword(valid, malformed) {
			t.Fatal("malformed or excessive PHC accepted")
		}
	}
}

func TestTokenIdentity(t *testing.T) {
	seen := map[string]bool{}
	for range 16 {
		token, err := GenerateToken()
		if err != nil || len(token) != 43 || seen[token] {
			t.Fatal("random token failure")
		}
		seen[token] = true
		digest, err := DigestToken(token)
		if err != nil || digest != sha256.Sum256([]byte(token)) {
			t.Fatal("digest failure")
		}
		for _, bad := range []string{token + "=", token + " ", token[:42], strings.Repeat("!", 43), "\n" + token[1:]} {
			if _, err := DigestToken(bad); !errors.Is(err, ErrInvalidToken) {
				t.Fatal("noncanonical token accepted")
			}
		}
		// A 32-byte token has four data bits in the last base64 digit.
		// Toggle its discarded low bit; strict base64 must reject aliases.
		const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
		pos := strings.IndexByte(alphabet, token[42])
		alias := token[:42] + string(alphabet[pos|1])
		if alias == token {
			t.Fatal("unexpected canonical encoding")
		}
		if _, err := DigestToken(alias); !errors.Is(err, ErrInvalidToken) {
			t.Fatal("noncanonical token alias accepted")
		}
	}
	for raw, want := range map[string]string{"Dung_01": "dung_01", "A-B": "a-b", "Player123": "player123"} {
		if got, err := NormalizeUsername(raw); err != nil || got != want {
			t.Fatal("username canonicalization failed")
		}
	}
	for _, bad := range []string{"ab", strings.Repeat("a", 33), " Dung", "Dung ", "_abc", "abc-", "Đung", "a.b", "a/b", "a\x00b"} {
		if got, err := NormalizeUsername(bad); got != "" || !errors.Is(err, ErrInvalidUsername) {
			t.Fatal("invalid username accepted")
		}
	}
	pattern := regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	ids := map[string]bool{}
	for range 16 {
		id, err := GenerateUUID()
		if err != nil || !pattern.MatchString(id) || ids[id] {
			t.Fatal("invalid or repeated UUID")
		}
		ids[id] = true
	}
}

package client

import (
	"bytes"
	"encoding/json"
	"io"
	"time"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

const maxResponseMetadata = 64 << 10

// Unlike credentials and a small envelope, the snapshot may occupy the full
// permitted 16 MiB. Parse its surrounding fields case-sensitively, without
// applying the metadata cap to the opaque snapshot. The desktop separately
// validates the V12 domain state and cursor before displaying it.
func farmFields(b []byte) (map[string]json.RawMessage, error) {
	if !utf8.Valid(b) {
		return nil, ErrResponse
	}
	d := json.NewDecoder(bytes.NewReader(b))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, ErrResponse
	}
	fields := make(map[string]json.RawMessage, 8)
	for d.More() {
		tok, err = d.Token()
		if err != nil {
			return nil, ErrResponse
		}
		key, ok := tok.(string)
		if !ok {
			return nil, ErrResponse
		}
		switch key {
		case "farm_id", "schema_version", "revision", "server_time", "last_simulated_at", "snapshot", "nature_ready", "mode_commands_bound":
		default:
			return nil, ErrResponse
		}
		if _, exists := fields[key]; exists {
			return nil, ErrResponse
		}
		var raw json.RawMessage
		if err = d.Decode(&raw); err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, ErrResponse
		}
		limit := 4096
		if key == "snapshot" {
			limit = protocol.MaxSnapshotBytes
		}
		if len(raw) > limit {
			return nil, ErrResponse
		}
		fields[key] = raw
	}
	if tok, err = d.Token(); err != nil || tok != json.Delim('}') {
		return nil, ErrResponse
	}
	for _, key := range []string{"farm_id", "schema_version", "revision", "server_time", "last_simulated_at", "snapshot"} {
		if _, ok := fields[key]; !ok {
			return nil, ErrResponse
		}
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, ErrResponse
	}
	return fields, nil
}

type farmMetadata struct {
	NatureReady       bool      `json:"nature_ready"`
	ModeCommandsBound bool      `json:"mode_commands_bound"`
	FarmID            string    `json:"farm_id" required:"true"`
	SchemaVersion     int       `json:"schema_version" required:"true"`
	Revision          int64     `json:"revision" required:"true"`
	ServerTime        time.Time `json:"server_time" required:"true"`
	LastSimulatedAt   time.Time `json:"last_simulated_at" required:"true"`
}

func strictAccount(b []byte) (Account, error) {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(b, &envelope) != nil {
		return Account{}, ErrResponse
	}
	raw := envelope["account"]
	var a Account
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 4096, &a) != nil || !validWireID(a.ID) {
		return Account{}, ErrResponse
	}
	_, err := auth.NormalizeUsername(a.Username)
	if err != nil {
		return Account{}, ErrResponse
	}
	return a, nil
}
func validWireID(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func validUTC(t time.Time) bool { _, offset := t.Zone(); return !t.IsZero() && offset == 0 }
func validAuth(a Auth) bool {
	if !validWireID(a.Account.ID) || !validWireID(a.FarmID) || !validUTC(a.AccessExpiresAt) || !validUTC(a.RefreshExpiresAt) || !a.AccessExpiresAt.Before(a.RefreshExpiresAt) || a.AccessToken == a.RefreshToken {
		return false
	}
	_, err := auth.NormalizeUsername(a.Account.Username)
	if err != nil {
		return false
	}
	if _, err = auth.DigestToken(a.AccessToken); err != nil {
		return false
	}
	if _, err = auth.DigestToken(a.RefreshToken); err != nil {
		return false
	}
	return true
}

// Decode response DTOs with the same strict JSON implementation used on the
// server. Required nonzero/identity checks below cover response DTO fields
// which intentionally have no request-only required tags. The account is
// checked independently because nested struct member case matters as well.
func decodeResponse(b []byte, out any) error {
	switch dst := out.(type) {
	case *Auth:
		var a Auth
		if protocol.DecodeResponseJSON(bytes.NewReader(b), maxResponseMetadata, &a) != nil || !validAuth(a) {
			return ErrResponse
		}
		account, err := strictAccount(b)
		if err != nil || account != a.Account {
			return ErrResponse
		}
		*dst = a
	case *Profile:
		var p Profile
		if protocol.DecodeResponseJSON(bytes.NewReader(b), maxResponseMetadata, &p) != nil || !validWireID(p.FarmID) || !validWireID(p.AppearanceID) {
			return ErrResponse
		}
		account, err := strictAccount(b)
		if err != nil || account != p.Account {
			return ErrResponse
		}
		*dst = p
	case *Farm:
		fields, err := farmFields(b)
		if err != nil {
			return err
		}
		raw := fields["snapshot"]
		if !protocol.ValidResponseObject(raw, protocol.MaxSnapshotBytes) {
			return ErrResponse
		}
		delete(fields, "snapshot")
		header, err := json.Marshal(fields)
		if err != nil {
			return ErrResponse
		}
		var m farmMetadata
		if protocol.DecodeResponseJSON(bytes.NewReader(header), maxResponseMetadata, &m) != nil || !validWireID(m.FarmID) || m.SchemaVersion <= 0 || m.Revision < 0 || !validUTC(m.ServerTime) || !validUTC(m.LastSimulatedAt) || m.LastSimulatedAt.After(m.ServerTime) {
			return ErrResponse
		}
		*dst = Farm{NatureReady: m.NatureReady, ModeCommandsBound: m.ModeCommandsBound, FarmID: m.FarmID, SchemaVersion: m.SchemaVersion, Revision: m.Revision, ServerTime: m.ServerTime, LastSimulatedAt: m.LastSimulatedAt, Snapshot: raw}
	case *protocol.CommandResponse:
		var v protocol.CommandResponse
		if protocol.DecodeResponseJSON(bytes.NewReader(b), maxResponseMetadata, &v) != nil || !validUTC(v.ServerTime) || v.Revision < 0 || len(v.Result) == 0 {
			return ErrResponse
		}
		*dst = v
	default:
		return ErrResponse
	}
	return nil
}

func responseErrorCode(b []byte) string {
	var env struct {
		Error json.RawMessage `json:"error" required:"true"`
	}
	var body struct {
		Code    protocol.ErrorCode `json:"code" required:"true"`
		Message string             `json:"message" required:"true"`
	}
	if protocol.DecodeResponseJSON(bytes.NewReader(b), 8192, &env) != nil || protocol.DecodeResponseJSON(bytes.NewReader(env.Error), 8192, &body) != nil {
		return "HTTP_ERROR"
	}
	switch body.Code {
	case protocol.CodeUnauthenticated, protocol.CodeForbidden, protocol.CodeStaleRevision, protocol.CodeRequestConflict, protocol.CodeInvalidAction, protocol.CodeBagFull, protocol.CodeChannelFull, protocol.CodeInvalidCredentials, protocol.CodeUsernameTaken, protocol.CodeInvalidRequest, protocol.CodeInvalidJSON, protocol.CodeRequestTooLarge, protocol.CodeUnavailable, protocol.CodeRateLimited, protocol.CodeNotFound, protocol.CodeInternal, protocol.CodeCadenceRequired, protocol.CodeActionBusy, protocol.CodeActionLeaseExhausted:
		return string(body.Code)
	default:
		return "HTTP_ERROR"
	}
}

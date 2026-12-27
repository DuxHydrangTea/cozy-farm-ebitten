package protocol

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxJSONDepth = 32

// DecodeJSON reads at most maxBytes+1, requires exactly one JSON object, rejects
// invalid UTF-8 or unpaired escaped surrogates, duplicate keys (including nested payloads), unknown or
// wrong-case fields, missing/null required fields, and trailing values. The
// destination is only changed after decoding and validation succeed.
func DecodeJSON(r io.Reader, maxBytes int, dst any) error {
	if r == nil || maxBytes <= 0 || maxBytes > MaxSnapshotBytes {
		return ErrorFor(CodeInvalidRequest)
	}
	v := reflect.ValueOf(dst)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return ErrorFor(CodeInvalidRequest)
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(maxBytes)+1))
	if err != nil {
		return ErrorFor(CodeInvalidJSON)
	}
	if len(b) > maxBytes {
		return ErrorFor(CodeRequestTooLarge)
	}
	if !utf8.Valid(b) || !validEscapedSurrogates(b) || !oneObject(b) {
		return ErrorFor(CodeInvalidJSON)
	}
	if err = checkFields(b, v.Elem().Type()); err != nil {
		return err
	}
	target := reflect.New(v.Elem().Type())
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(target.Interface()); err != nil {
		return ErrorFor(CodeInvalidJSON)
	}
	if valid, ok := target.Interface().(interface{ validate() error }); ok {
		if err = valid.validate(); err != nil {
			return err
		}
	}
	v.Elem().Set(target.Elem())
	return nil
}

// encoding/json replaces lone escaped UTF-16 surrogates with U+FFFD.
// Reject them before tokenization so distinct malformed credentials or request
// fields cannot alias the same decoded text. Escaped backslashes are skipped.
func validEscapedSurrogates(b []byte) bool {
	inString := false
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '"':
			inString = !inString
		case '\\':
			if !inString {
				continue
			}
			i++
			if i >= len(b) {
				return false
			}
			if b[i] != 'u' {
				continue
			}
			v, ok := hexQuad(b[i+1:])
			if !ok {
				return false
			}
			i += 4
			if v >= 0xdc00 && v <= 0xdfff {
				return false
			}
			if v < 0xd800 || v > 0xdbff {
				continue
			}
			if i+6 >= len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
				return false
			}
			low, ok := hexQuad(b[i+3:])
			if !ok || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}

func hexQuad(b []byte) (uint16, bool) {
	if len(b) < 4 {
		return 0, false
	}
	var n uint16
	for _, c := range b[:4] {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n |= uint16(c - '0')
		case c >= 'a' && c <= 'f':
			n |= uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			n |= uint16(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return n, true
}

// oneObject validates the complete token stream, rejecting duplicate keys at any
// nesting level (encoding/json otherwise silently uses the last duplicate).
func oneObject(b []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	t, err := dec.Token()
	if err != nil || t != json.Delim('{') {
		return false
	}
	if !scanContainer(dec, '{', 1) {
		return false
	}
	_, err = dec.Token()
	return err == io.EOF
}

func scanContainer(dec *json.Decoder, opener json.Delim, depth int) bool {
	if depth > maxJSONDepth {
		return false
	}
	seen := map[string]struct{}{}
	for dec.More() {
		if opener == '{' {
			t, err := dec.Token()
			if err != nil {
				return false
			}
			key, ok := t.(string)
			if !ok {
				return false
			}
			if _, ok = seen[key]; ok {
				return false
			}
			seen[key] = struct{}{}
		}
		t, err := dec.Token()
		if err != nil {
			return false
		}
		if d, ok := t.(json.Delim); ok {
			if d != '{' && d != '[' {
				return false
			}
			if !scanContainer(dec, d, depth+1) {
				return false
			}
		}
	}
	end, err := dec.Token()
	if err != nil {
		return false
	}
	return opener == '{' && end == json.Delim('}') || opener == '[' && end == json.Delim(']')
}

// checkFields makes the v1 DTO names case-sensitive. Required tags distinguish
// valid numeric zero from missing and JSON null. RawMessage is intentionally
// opaque here; command payload gets its own strict typed pass.
func checkFields(b []byte, t reflect.Type) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		return ErrorFor(CodeInvalidJSON)
	}
	fields := map[string]reflect.StructField{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields[name] = f
	}
	for k, raw := range obj {
		f, ok := fields[k]
		if !ok {
			return ErrorFor(CodeInvalidJSON)
		}
		if f.Tag.Get("required") == "true" && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return ErrorFor(CodeInvalidRequest)
		}
	}
	for k, f := range fields {
		if f.Tag.Get("required") == "true" {
			if _, ok := obj[k]; !ok {
				return ErrorFor(CodeInvalidRequest)
			}
		}
	}
	return nil
}

func (r RegisterRequest) validate() error {
	if !boundedNonempty(r.Username, MaxUsernameBytes) || !boundedNonempty(r.Password, MaxPasswordBytes) {
		return ErrorFor(CodeInvalidRequest)
	}
	return nil
}
func (r RefreshRequest) validate() error {
	if !boundedNonempty(r.RefreshToken, MaxRefreshTokenBytes) {
		return ErrorFor(CodeInvalidRequest)
	}
	return nil
}
func (r JoinRequest) validate() error {
	if !validOpaqueID(r.ChannelID, MaxChannelIDBytes) {
		return ErrorFor(CodeInvalidRequest)
	}
	return nil
}
func boundedNonempty(s string, max int) bool { return len(s) > 0 && len(s) <= max }
func validOpaqueID(s string, max int) bool {
	return boundedNonempty(s, max) && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) == -1
}

// The idempotency key has a single canonical spelling: lowercase UUID v4
// with the RFC 4122 variant. It is not normalized or generated by the server.
func validRequestID(s string) bool {
	if len(s) != MaxRequestIDBytes || s[14] != '4' {
		return false
	}
	switch s[19] {
	case '8', '9', 'a', 'b':
	default:
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}
func (r CommandRequest) validate() error {
	if !validRequestID(r.RequestID) || r.ExpectedRevision < 0 {
		return ErrorFor(CodeInvalidRequest)
	}
	_, err := DecodeCommandPayload(r)
	return err
}
func (r TilePayload) validate() error {
	if r.Row < 0 || r.Row >= FarmRows || r.Col < 0 || r.Col >= FarmCols {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (r SowPayload) validate() error {
	if err := (TilePayload{Row: r.Row, Col: r.Col}).validate(); err != nil {
		return err
	}
	if r.CropID > MaxCropID {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

// DecodeCommandPayload validates the payload using the command's stable type
// and returns a typed value (SowPayload or TilePayload). Structural failures in
// the command body are INVALID_JSON/INVALID_REQUEST; invalid command payloads
// are INVALID_ACTION except an exceeded size limit.
func DecodeCommandPayload(r CommandRequest) (any, error) {
	if len(r.Payload) > MaxCommandPayloadBytes {
		return nil, ErrorFor(CodeRequestTooLarge)
	}
	switch r.Type {
	case CommandSow:
		var p SowPayload
		if err := DecodeJSON(bytes.NewReader(r.Payload), MaxCommandPayloadBytes, &p); err != nil {
			return nil, ErrorFor(CodeInvalidAction)
		}
		return p, nil
	case CommandWater, CommandHarvest:
		var p TilePayload
		if err := DecodeJSON(bytes.NewReader(r.Payload), MaxCommandPayloadBytes, &p); err != nil {
			return nil, ErrorFor(CodeInvalidAction)
		}
		return p, nil
	default:
		return nil, ErrorFor(CodeInvalidAction)
	}
}

func DecodeRegister(r io.Reader) (RegisterRequest, error) {
	var v RegisterRequest
	err := DecodeJSON(r, MaxAuthBodyBytes, &v)
	return v, err
}
func DecodeLogin(r io.Reader) (LoginRequest, error) { return DecodeRegister(r) }
func DecodeRefresh(r io.Reader) (RefreshRequest, error) {
	var v RefreshRequest
	err := DecodeJSON(r, MaxAuthBodyBytes, &v)
	return v, err
}
func DecodeLogout(r io.Reader) (LogoutRequest, error) {
	var v LogoutRequest
	if r == nil {
		return v, nil
	}
	b, err := io.ReadAll(io.LimitReader(r, MaxAuthBodyBytes+1))
	if err != nil {
		return v, ErrorFor(CodeInvalidJSON)
	}
	if len(b) > MaxAuthBodyBytes {
		return v, ErrorFor(CodeRequestTooLarge)
	}
	if len(b) == 0 {
		return v, nil
	}
	err = DecodeJSON(bytes.NewReader(b), MaxAuthBodyBytes, &v)
	return v, err
}
func DecodeCommand(r io.Reader) (CommandRequest, error) {
	var v CommandRequest
	err := DecodeJSON(r, MaxCommandBodyBytes, &v)
	return v, err
}
func DecodeJoin(r io.Reader) (JoinRequest, error) {
	var v JoinRequest
	err := DecodeJSON(r, MaxTownJoinBodyBytes, &v)
	return v, err
}

func (r MoveRequest) validate() error {
	if r.Type != MoveMessageType || r.Seq == 0 || r.Seq > math.MaxInt64 {
		return ErrorFor(CodeInvalidRequest)
	}
	switch r.Direction {
	case DirectionUp, DirectionDown, DirectionLeft, DirectionRight, DirectionStop:
		return nil
	}
	return ErrorFor(CodeInvalidAction)
}

func DecodeMove(data []byte) (MoveRequest, error) {
	var v MoveRequest
	err := DecodeJSON(bytes.NewReader(data), MaxMoveMessageBytes, &v)
	return v, err
}

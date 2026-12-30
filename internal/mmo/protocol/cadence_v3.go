package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"
	"unicode/utf8"
)

const (
	FarmCadenceV3Subprotocol  = "cozyfarm.farm.v3"
	FarmCadenceV31Subprotocol = "cozyfarm.farm.v3.1"
	MaxFarmV31PatchBytes      = 64 * 1024
	FarmV3ActionType          = "tool_action_v3"
	FarmV3AckType             = "farm_action_ack_v3"
	FarmV3RejectType          = "farm_action_reject_v3"
	FarmV3UnknownType         = "farm_action_unknown_v3"
	FarmV3CommittedType       = "farm_action_committed_v3"
	MaxFarmV3ActionBytes      = 6 * 1024
	MaxFarmV3EventBytes       = 128 * 1024
	MaxFarmV3ReceiptBytes     = 64 * 1024
	MaxFarmV3QueueBytes       = 256 * 1024
	MaxFarmV3QueueEvents      = 16
)

// ToolIntentHash preserves the existing durable cadence-v1 fingerprint.
// The v3 envelope and connection sequence never participate in it.
func ToolIntentHash(q ToolActionRequest) ([32]byte, error) {
	_, hash, e := DecodeToolIntentHash(q)
	return hash, e
}

// DecodeToolIntentHash returns validated canonical fields and their durable
// hash together, so the existing domain path need not decode twice.
func DecodeToolIntentHash(q ToolActionRequest) (ToolIntentFields, [32]byte, error) {
	p, e := DecodeToolIntent(q)
	if e != nil {
		return ToolIntentFields{}, [32]byte{}, e
	}
	raw, e := json.Marshal(struct {
		Version  string `json:"version"`
		ID       string `json:"request_id"`
		Revision int64  `json:"revision"`
		Kind     string `json:"kind"`
		Row, Col int
		CropID   uint8
	}{"cadence-v1", q.RequestID, q.ExpectedRevision, string(q.Type), p.Row, p.Col, p.CropID})
	if e != nil {
		return ToolIntentFields{}, [32]byte{}, e
	}
	return p, sha256.Sum256(raw), nil
}
func ToolIntentHashText(hash [32]byte) string { return "sha256:" + hex.EncodeToString(hash[:]) }

type FarmV3Action struct {
	Type         string            `json:"type"`
	OpSeq        uint64            `json:"op_seq"`
	Generation   uint64            `json:"generation"`
	Op           string            `json:"op"`
	Request      ToolActionRequest `json:"request"`
	BaseViewHash string            `json:"base_view_hash,omitempty"`
}

func validV3Op(op string) bool {
	switch op {
	case "arm", "release", "status", "cancel":
		return true
	}
	return false
}

func v3Object(raw []byte, max int) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if len(raw) == 0 || len(raw) > max || !utf8.Valid(raw) || !validEscapedSurrogates(raw) || !oneObject(raw) || json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, ErrorFor(CodeInvalidJSON)
	}
	for _, v := range obj {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, ErrorFor(CodeInvalidJSON)
		}
	}
	return obj, nil
}
func exactV3Fields(obj map[string]json.RawMessage, required, optional []string) bool {
	allowed := make(map[string]bool, len(required)+len(optional))
	for _, k := range required {
		if _, ok := obj[k]; !ok {
			return false
		}
		allowed[k] = true
	}
	for _, k := range optional {
		allowed[k] = true
	}
	for k := range obj {
		if !allowed[k] {
			return false
		}
	}
	return true
}
func DecodeFarmV3Action(raw []byte) (FarmV3Action, error)  { return decodeFarmV3Action(raw, false) }
func DecodeFarmV31Action(raw []byte) (FarmV3Action, error) { return decodeFarmV3Action(raw, true) }
func ValidFarmViewHash(s string) bool {
	return len(s) == 71 && s[:7] == "sha256:" && validDigest(s[7:])
}
func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && hex.EncodeToString(b) == s
}
func decodeFarmV3Action(raw []byte, delta bool) (FarmV3Action, error) {
	var a FarmV3Action
	obj, e := v3Object(raw, MaxFarmV3ActionBytes)
	var optional []string
	if delta {
		optional = []string{"base_view_hash"}
	}
	if e != nil || !exactV3Fields(obj, []string{"type", "op_seq", "generation", "op", "request"}, optional) || json.Unmarshal(raw, &a) != nil || a.Type != FarmV3ActionType || a.OpSeq == 0 || a.OpSeq > math.MaxInt64 || a.Generation == 0 || !validV3Op(a.Op) {
		return FarmV3Action{}, ErrorFor(CodeInvalidRequest)
	}
	if _, has := obj["base_view_hash"]; has && !ValidFarmViewHash(a.BaseViewHash) {
		return FarmV3Action{}, ErrorFor(CodeInvalidRequest)
	}
	a.Request, e = DecodeToolAction(bytes.NewReader(obj["request"]))
	if e != nil {
		return FarmV3Action{}, e
	}
	return a, nil
}

// Flat wire union. A v3.0 receipt-only event intentionally has no unproven
// post-image/schema/cursor metadata; that belongs to v3.1's actual projection.
type FarmV3Event struct {
	Type              string          `json:"type"`
	EventSeq          uint64          `json:"event_seq"`
	OpSeq             uint64          `json:"op_seq,omitempty"`
	Generation        uint64          `json:"generation"`
	RequestID         string          `json:"request_id"`
	ExpectedRevision  *int64          `json:"expected_revision,omitempty"`
	AckGeneration     *uint64         `json:"ack_generation,omitempty"`
	Phase             ActionPhase     `json:"phase,omitempty"`
	ServerTime        string          `json:"server_time,omitempty"`
	ImpactAt          string          `json:"impact_at,omitempty"`
	ExpiresAt         string          `json:"expires_at,omitempty"`
	Code              ErrorCode       `json:"code,omitempty"`
	RetryAt           string          `json:"retry_at,omitempty"`
	Proof             string          `json:"proof,omitempty"`
	FarmID            string          `json:"farm_id,omitempty"`
	RequestHash       string          `json:"request_hash,omitempty"`
	BaseRevision      *int64          `json:"base_revision,omitempty"`
	Revision          *int64          `json:"revision,omitempty"`
	ReceiptB64        string          `json:"receipt_b64,omitempty"`
	PatchMode         string          `json:"patch_mode,omitempty"`
	Reason            string          `json:"reason,omitempty"`
	SchemaVersion     *int            `json:"schema_version,omitempty"`
	ProjectionVersion *int            `json:"projection_version,omitempty"`
	ContentDigest     string          `json:"content_digest,omitempty"`
	LastSimulatedAt   string          `json:"last_simulated_at,omitempty"`
	NatureReady       *bool           `json:"nature_ready,omitempty"`
	ModeCommandsBound *bool           `json:"mode_commands_bound,omitempty"`
	BaseViewHash      string          `json:"base_view_hash,omitempty"`
	ResultViewHash    string          `json:"result_view_hash,omitempty"`
	Patch             json.RawMessage `json:"patch,omitempty"`
}

func UTCText(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func parseV3Time(t string) bool {
	v, e := time.Parse(time.RFC3339Nano, t)
	_, offset := v.Zone()
	return e == nil && !v.IsZero() && offset == 0
}
func DecodeFarmV3Event(raw []byte) (FarmV3Event, error)  { return decodeFarmV3Event(raw, false) }
func DecodeFarmV31Event(raw []byte) (FarmV3Event, error) { return decodeFarmV3Event(raw, true) }
func decodeFarmV3Event(raw []byte, delta bool) (FarmV3Event, error) {
	var v FarmV3Event
	obj, e := v3Object(raw, MaxFarmV3EventBytes)
	invalid := func() (FarmV3Event, error) { return FarmV3Event{}, ErrorFor(CodeInvalidJSON) }
	if e != nil || json.Unmarshal(raw, &v) != nil || v.EventSeq == 0 || v.EventSeq > math.MaxInt64 || v.OpSeq > math.MaxInt64 || v.Generation == 0 || !validRequestID(v.RequestID) {
		return invalid()
	}
	common := []string{"type", "event_seq", "generation", "request_id"}
	var req, opt []string
	switch v.Type {
	case FarmV3AckType:
		req = append(common, "op_seq", "expected_revision", "ack_generation", "phase", "server_time")
		opt = []string{"impact_at", "expires_at"}
		if v.OpSeq == 0 || v.AckGeneration == nil || !parseV3Time(v.ServerTime) {
			return invalid()
		}
		for key, val := range map[string]string{"impact_at": v.ImpactAt, "expires_at": v.ExpiresAt} {
			if _, ok := obj[key]; ok && !parseV3Time(val) {
				return invalid()
			}
		}
	case FarmV3RejectType:
		req = append(common, "op_seq", "expected_revision", "code", "proof")
		opt = []string{"retry_at"}
		if v.OpSeq == 0 || v.Proof == "" {
			return invalid()
		}
		switch v.Code {
		case CodeInvalidAction, CodeBagFull, CodeActionBusy:
			if _, ok := obj["retry_at"]; ok {
				return invalid()
			}
		case CodeActionCooldown:
			if !parseV3Time(v.RetryAt) {
				return invalid()
			}
		default:
			return invalid()
		}
	case FarmV3UnknownType:
		req = append(common, "expected_revision", "code")
		opt = []string{"op_seq"}
		if v.Code == "" || ErrorFor(v.Code).Code != v.Code {
			return invalid()
		}
	case FarmV3CommittedType:
		req = append(common, "farm_id", "request_hash", "base_revision", "revision", "server_time", "receipt_b64", "patch_mode")
		opt = []string{"op_seq"}
		if v.FarmID == "" || !ValidFarmViewHash(v.RequestHash) || v.BaseRevision == nil || v.Revision == nil || *v.BaseRevision < 0 || *v.BaseRevision == math.MaxInt64 || *v.Revision != *v.BaseRevision+1 || !parseV3Time(v.ServerTime) || v.ReceiptB64 == "" {
			return invalid()
		}
		switch v.PatchMode {
		case "receipt_only":
			req = append(req, "reason")
			switch v.Reason {
			case "no_base", "replay":
			case "base_mismatch", "oversized", "unsupported_schema", "projection_failed", "budget", "authority_refresh_required":
				if !delta {
					return invalid()
				}
			default:
				return invalid()
			}
		case "delta_v1":
			if !delta || v.OpSeq != 0 || v.SchemaVersion == nil || *v.SchemaVersion <= 0 || v.ProjectionVersion == nil || *v.ProjectionVersion != 1 || !validDigest(v.ContentDigest) || !parseV3Time(v.LastSimulatedAt) || v.NatureReady == nil || v.ModeCommandsBound == nil || !ValidFarmViewHash(v.BaseViewHash) || !ValidFarmViewHash(v.ResultViewHash) || len(v.Patch) == 0 || len(v.Patch) > MaxFarmV31PatchBytes {
				return invalid()
			}
			req = append(req, "schema_version", "projection_version", "content_digest", "last_simulated_at", "nature_ready", "mode_commands_bound", "base_view_hash", "result_view_hash", "patch")
			// Only asynchronous committed actions may carry a transactional delta.
			opt = nil
		default:
			return invalid()
		}

	default:
		return invalid()
	}
	if !exactV3Fields(obj, req, opt) {
		return invalid()
	}
	if v.Type != FarmV3CommittedType && (v.ExpectedRevision == nil || *v.ExpectedRevision < 0 || *v.ExpectedRevision == math.MaxInt64) {
		return invalid()
	}
	return v, nil
}

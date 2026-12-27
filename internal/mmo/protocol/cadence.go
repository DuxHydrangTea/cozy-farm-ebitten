package protocol

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"time"
	"unicode/utf8"
)

// Native cadence HTTP routes; only the server-approved movement generation is
// echoed in a header. It is a lease correlation check, never authority.
const (
	RouteFarmActionArm     = "/api/v1/farm/action/arm"
	RouteFarmActionRelease = "/api/v1/farm/action/release"
	RouteFarmActionStatus  = "/api/v1/farm/action/status"
	RouteFarmActionCancel  = "/api/v1/farm/action/cancel"
	FarmGenerationHeader   = "X-Cozy-Farm-Generation"
)

type ToolCooldownBody struct {
	Code    ErrorCode `json:"code" required:"true"`
	Message string    `json:"message" required:"true"`
	RetryAt time.Time `json:"retry_at" required:"true"`
}
type ToolCooldownResponse struct {
	Error ToolCooldownBody `json:"error" required:"true"`
}

// ToolActionRequest is the same immutable intent for arm, release, status,
// and cancel. It never includes elapsed time, charge, pose, session or yield.
type ToolActionRequest struct {
	RequestID        string          `json:"request_id" required:"true"`
	ExpectedRevision int64           `json:"expected_revision" required:"true"`
	Type             CommandType     `json:"type" required:"true"`
	Payload          json.RawMessage `json:"payload" required:"true"`
}

// DecodeToolAction is the dedicated strict request decoder for cadence.
// Only this exact envelope's Payload is opaque for one typed second pass.
// Do not add a general RawMessage/custom-codec exception to DecodeJSON.
func DecodeToolAction(reader io.Reader) (ToolActionRequest, error) {
	var v ToolActionRequest
	if reader == nil {
		return v, ErrorFor(CodeInvalidRequest)
	}
	b, err := io.ReadAll(io.LimitReader(reader, MaxCommandBodyBytes+1))
	if err != nil {
		return v, ErrorFor(CodeInvalidJSON)
	}
	if len(b) > MaxCommandBodyBytes {
		return v, ErrorFor(CodeRequestTooLarge)
	}
	if !utf8.Valid(b) || !validEscapedSurrogates(b) || !oneObject(b) {
		return v, ErrorFor(CodeInvalidJSON)
	}
	var obj map[string]json.RawMessage
	if err = json.Unmarshal(b, &obj); err != nil || len(obj) != 4 {
		return v, ErrorFor(CodeInvalidJSON)
	}
	for _, key := range []string{"request_id", "expected_revision", "type", "payload"} {
		raw, ok := obj[key]
		if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return v, ErrorFor(CodeInvalidRequest)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&v); err != nil {
		return ToolActionRequest{}, ErrorFor(CodeInvalidJSON)
	}
	if err = v.validate(); err != nil {
		return ToolActionRequest{}, err
	}
	return v, nil
}

type ToolIntentFields struct {
	Row, Col int
	CropID   uint8
}

func IsTimedTool(kind string) bool {
	switch kind {
	case "sow", "water", "harvest", "hoe", "clear", "strike_surface", "water_pattern":
		return true
	default:
		return false
	}
}
func (v *ToolActionRequest) validate() error {
	_, err := DecodeToolIntent(*v)
	return err
}

// DecodeToolIntent also validates programmatically constructed requests, so
// the service cannot rely solely on the transport's strict decoder.
func DecodeToolIntent(v ToolActionRequest) (ToolIntentFields, error) {
	var p ToolIntentFields
	if !validRequestID(v.RequestID) || v.ExpectedRevision < 0 || v.ExpectedRevision == math.MaxInt64 || len(v.Payload) == 0 || len(v.Payload) > MaxCommandPayloadBytes {
		return p, ErrorFor(CodeInvalidRequest)
	}
	switch string(v.Type) {
	case "sow":
		var sow SowPayload
		if err := DecodeJSON(bytes.NewReader(v.Payload), MaxCommandPayloadBytes, &sow); err != nil {
			return p, err
		}
		p = ToolIntentFields{sow.Row, sow.Col, sow.CropID}
		if p.CropID > MaxCropID {
			return ToolIntentFields{}, ErrorFor(CodeInvalidRequest)
		}
	case "water", "harvest", "hoe", "clear", "strike_surface":
		var target TilePayload
		if err := DecodeJSON(bytes.NewReader(v.Payload), MaxCommandPayloadBytes, &target); err != nil {
			return p, err
		}
		p = ToolIntentFields{Row: target.Row, Col: target.Col}
	default:
		// water_pattern is a legacy server-generated command only. A tool
		// action's measured hold selects the native watering footprint.
		return p, ErrorFor(CodeInvalidRequest)
	}
	if p.Row < 0 || p.Row >= FarmRows || p.Col < 0 || p.Col >= FarmCols {
		return ToolIntentFields{}, ErrorFor(CodeInvalidRequest)
	}
	return p, nil
}

const FarmActionAckType = "farm_action_ack"

type ActionPhase string

const (
	ActionArmed      ActionPhase = "armed"
	ActionScheduled  ActionPhase = "scheduled"
	ActionCancelled  ActionPhase = "cancelled"
	ActionNotPending ActionPhase = "not_pending"
)

// An acknowledgement is not an economic receipt. Transport emits committed
// receipt.Response verbatim instead, correlated with the original UUID.
type FarmActionAck struct {
	Type       string      `json:"type"`
	RequestID  string      `json:"request_id"`
	Generation uint64      `json:"generation"`
	Phase      ActionPhase `json:"phase"`
	Revision   int64       `json:"revision"`
	ServerTime time.Time   `json:"server_time"`
	ImpactAt   *time.Time  `json:"impact_at,omitempty"`
	ExpiresAt  *time.Time  `json:"expires_at,omitempty"`
}

package protocol

import (
	"io"
	"math"
)

const (
	RouteIndoorEnter       = APIPrefix + "/indoor/enter"
	RouteIndoorLeave       = APIPrefix + "/indoor/leave"
	RouteIndoorWS          = APIPrefix + "/indoor/ws"
	IndoorGenerationHeader = "X-Cozy-Indoor-Generation"
)

type IndoorTransitionRequest struct {
	ExpectedRevision int64 `json:"expected_revision" required:"true"`
}

func DecodeIndoorTransition(body io.Reader) (IndoorTransitionRequest, error) {
	var v IndoorTransitionRequest
	if err := DecodeJSON(body, MaxCommandBodyBytes, &v); err != nil {
		return v, err
	}
	if v.ExpectedRevision < 0 || v.ExpectedRevision == math.MaxInt64 {
		return v, ErrorFor(CodeInvalidRequest)
	}
	return v, nil
}

type IndoorPose struct {
	Type       string    `json:"type"`
	RoomID     string    `json:"room_id"`
	Generation uint64    `json:"generation"`
	AckSeq     uint64    `json:"ack_seq"`
	ServerTick uint64    `json:"server_tick"`
	Revision   int64     `json:"revision"`
	X          float64   `json:"x"`
	Y          float64   `json:"y"`
	Facing     Direction `json:"facing"`
	Moving     bool      `json:"moving"`
	Busy       bool      `json:"busy"`
}

// Entry success confirms the durable revision and authored interior mode;
// the private socket is established separately.
type IndoorEnterResponse struct {
	Revision int64  `json:"revision"`
	RoomID   string `json:"room_id"`
}

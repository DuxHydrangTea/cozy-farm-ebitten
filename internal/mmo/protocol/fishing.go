package protocol

import (
	"io"
	"math"
)

const (
	RouteFishingAction     = APIPrefix + "/fishing/action"
	RouteFishingStart      = APIPrefix + "/fishing/start"
	RouteFishingInput      = APIPrefix + "/fishing/input"
	RouteFishingStatus     = APIPrefix + "/fishing/status"
	RouteFishingClose      = APIPrefix + "/fishing/close"
	TownGenerationHeader   = "X-Cozy-Town-Generation"
	FishingTownSubprotocol = "cozy-fishing-v1"
	MaxFishingBodyBytes    = 512
)

type FishingActionRequest struct {
	RequestID        string `json:"request_id" required:"true"`
	ExpectedRevision int64  `json:"expected_revision" required:"true"`
	Action           string `json:"action" required:"true"`
	CastID           uint64 `json:"cast_id" required:"true"`
	Confirm          bool   `json:"confirm" required:"true"`
}
type FishingStartRequest struct {
	RequestID        string `json:"request_id" required:"true"`
	ExpectedRevision int64  `json:"expected_revision" required:"true"`
	Mode             string `json:"mode" required:"true"`
}
type FishingHandleRequest struct {
	StartRequestID string `json:"start_request_id" required:"true"`
	Generation     uint64 `json:"generation" required:"true"`
}
type FishingInputRequest struct {
	StartRequestID string `json:"start_request_id" required:"true"`
	Generation     uint64 `json:"generation" required:"true"`
	Seq            uint64 `json:"seq" required:"true"`
	Down           bool   `json:"down" required:"true"`
}

func DecodeFishingAction(r io.Reader) (FishingActionRequest, error) {
	var v FishingActionRequest
	if e := DecodeJSON(r, MaxFishingBodyBytes, &v); e != nil {
		return v, e
	}
	if !validRequestID(v.RequestID) || v.ExpectedRevision < 0 || v.ExpectedRevision == math.MaxInt64 {
		return v, ErrorFor(CodeInvalidRequest)
	}
	switch v.Action {
	case "introduce":
		if v.Confirm && v.CastID == 0 {
			return v, nil
		}
	case "claim":
		if !v.Confirm && v.CastID != 0 {
			return v, nil
		}
	case "release":
		if v.Confirm && v.CastID != 0 {
			return v, nil
		}
	}
	return v, ErrorFor(CodeInvalidRequest)
}
func DecodeFishingStart(r io.Reader) (FishingStartRequest, error) {
	var v FishingStartRequest
	if e := DecodeJSON(r, MaxFishingBodyBytes, &v); e != nil {
		return v, e
	}
	if !validRequestID(v.RequestID) || v.ExpectedRevision < 0 || v.ExpectedRevision >= math.MaxInt64-2 || (v.Mode != "easy" && v.Mode != "standard") {
		return v, ErrorFor(CodeInvalidRequest)
	}
	return v, nil
}
func validFishingHandle(id string, g uint64) bool {
	return validRequestID(id) && g > 0 && g <= math.MaxInt64
}
func DecodeFishingHandle(r io.Reader) (FishingHandleRequest, error) {
	var v FishingHandleRequest
	if e := DecodeJSON(r, MaxFishingBodyBytes, &v); e != nil {
		return v, e
	}
	if !validFishingHandle(v.StartRequestID, v.Generation) {
		return v, ErrorFor(CodeInvalidRequest)
	}
	return v, nil
}
func DecodeFishingInput(r io.Reader) (FishingInputRequest, error) {
	var v FishingInputRequest
	if e := DecodeJSON(r, MaxFishingBodyBytes, &v); e != nil {
		return v, e
	}
	if !validFishingHandle(v.StartRequestID, v.Generation) || v.Seq == 0 || v.Seq > math.MaxInt64 {
		return v, ErrorFor(CodeInvalidRequest)
	}
	return v, nil
}

// FishingView is explicit public runtime state. It intentionally cannot
// serialize the private domain binding, seed, rolled species or pending catch.
type FishingView struct {
	Phase           uint8  `json:"phase"`
	Spot            string `json:"spot"`
	Tick            int64  `json:"tick"`
	Deadline        int64  `json:"deadline"`
	ReelRound       uint8  `json:"reel_round"`
	ReelHits        uint8  `json:"reel_hits"`
	ReelTargetStart int64  `json:"reel_target_start"`
	ReelTargetEnd   int64  `json:"reel_target_end"`
}
type FishingCatch struct {
	CastID   uint64 `json:"cast_id"`
	Spot     string `json:"spot"`
	Species  string `json:"species"`
	Quantity int    `json:"quantity"`
}

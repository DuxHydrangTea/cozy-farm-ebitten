package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

// TownAPI is an optional native adapter. The shell must keep the current farm
// socket until Join succeeds, and enter presentation only after DialTown
// receives a valid self-containing snapshot. Leave requires the current town
// socket at the actual exit, and is followed by a fresh farm socket/snapshot.
// No operation imports, writes, or advances a local farm.
type TownAPI interface {
	Channels(context.Context, string) (protocol.ChannelsResponse, error)
	Join(context.Context, string, string) (protocol.JoinResponse, error)
	Leave(context.Context, string) error
	DialTown(context.Context, string, protocol.JoinResponse) (*TownConnection, error)
}

var _ TownAPI = (*HTTP)(nil)

// TownFishingAPI is explicitly opt-in: callers expecting fishing must not
// silently retry DialTown after negotiation or first-frame rejection.
type TownFishingAPI interface {
	DialTownFishing(context.Context, string, protocol.JoinResponse) (*TownConnection, error)
}

var _ TownFishingAPI = (*HTTP)(nil)

// TownPredictionAPI is explicit opt-in. A caller can use legacy town APIs
// when capability is intentionally disabled, but a negotiated stream never
// silently downgrades after a malformed/unsupported frame.
type TownPredictionAPI interface {
	DialTownPrediction(context.Context, string, protocol.JoinResponse) (*TownConnection, error)
}

var _ TownPredictionAPI = (*HTTP)(nil)

const maxTownWireBytes = 64 << 10
const maxTownChannels = 128

// Required local wire mirrors distinguish zero-valued coordinates/counts from
// absent fields. The shared decoder rejects unknown names, duplicate keys,
// malformed UTF-8/surrogates, null fields and trailing JSON.
type townChannelWire struct {
	ID       string `json:"id" required:"true"`
	Online   int    `json:"online" required:"true"`
	Capacity int    `json:"capacity" required:"true"`
}
type townChannelsWire struct {
	Channels []townChannelWire `json:"channels" required:"true"`
}
type townJoinWire struct {
	ChannelID     string `json:"channel_id" required:"true"`
	PublicActorID string `json:"public_actor_id" required:"true"`
}
type townPeerWire struct {
	ID         string             `json:"public_actor_id" required:"true"`
	Name       string             `json:"display_name" required:"true"`
	X          float64            `json:"x" required:"true"`
	Y          float64            `json:"y" required:"true"`
	Facing     protocol.Direction `json:"facing" required:"true"`
	Motion     protocol.Motion    `json:"motion" required:"true"`
	Appearance string             `json:"appearance_key" required:"true"`
}
type townFrameWire struct {
	Type       string         `json:"type" required:"true"`
	ChannelID  string         `json:"channel_id" required:"true"`
	Sequence   uint64         `json:"sequence" required:"true"`
	ServerTick uint64         `json:"server_tick" required:"true"`
	Peers      []townPeerWire `json:"peers" required:"true"`
}

type townPredictionFrameWire struct {
	Type     string                `json:"type" required:"true"`
	Snapshot townFrameWire         `json:"snapshot" required:"true"`
	Self     protocol.MovementSelf `json:"self" required:"true"`
}

func validTownChannel(s string) bool {
	if len(s) != 8 || !strings.HasPrefix(s, "town-") {
		return false
	}
	n, e := strconv.Atoi(s[5:])
	return e == nil && n >= 1 && n <= maxTownChannels && s[5:] == strconv.Itoa(1000 + n)[1:]
}
func validActorID(s string) bool {
	if len(s) != 36 || s[14] != '4' || !strings.ContainsRune("89ab", rune(s[19])) {
		return false
	}
	for i, c := range []byte(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func validTownJoin(j protocol.JoinResponse) bool {
	return validTownChannel(j.ChannelID) && validActorID(j.PublicActorID)
}

// Use the exact configured origin, existing TLS/client redirect policy, and
// canonical bearer validation. Never report remote error bodies or include
// credentials in request URLs.
func (h *HTTP) townHTTP(ctx context.Context, method, path, token string, body any, want int, out any) error {
	if _, e := auth.DigestToken(token); e != nil {
		return ErrResponse
	}
	u := *h.base
	u.Path = path
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return ErrResponse
		}
		reader = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if e != nil {
		return ErrTransport
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := h.http.Do(req)
	if e != nil {
		return ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			return ErrResponse
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 8193))
		return &Error{Status: res.StatusCode, Code: responseErrorCode(b)}
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxTownWireBytes+1))
	if e != nil || len(b) > maxTownWireBytes {
		return ErrResponse
	}
	if out == nil {
		if len(b) != 0 {
			return ErrResponse
		}
		return nil
	}
	if protocol.DecodeResponseJSON(bytes.NewReader(b), maxTownWireBytes, out) != nil {
		return ErrResponse
	}
	return nil
}
func (h *HTTP) Channels(ctx context.Context, token string) (protocol.ChannelsResponse, error) {
	var wire townChannelsWire
	if e := h.townHTTP(ctx, http.MethodGet, protocol.RouteTownChannels, token, nil, http.StatusOK, &wire); e != nil {
		return protocol.ChannelsResponse{}, e
	}
	if len(wire.Channels) == 0 || len(wire.Channels) > maxTownChannels {
		return protocol.ChannelsResponse{}, ErrResponse
	}
	seen := map[string]bool{}
	out := protocol.ChannelsResponse{Channels: make([]protocol.Channel, 0, len(wire.Channels))}
	for _, c := range wire.Channels {
		if !validTownChannel(c.ID) || seen[c.ID] || c.Capacity != protocol.MaxTownPeers || c.Online < 0 || c.Online > c.Capacity {
			return protocol.ChannelsResponse{}, ErrResponse
		}
		seen[c.ID] = true
		out.Channels = append(out.Channels, protocol.Channel{ID: c.ID, Online: c.Online, Capacity: c.Capacity})
	}
	return out, nil
}
func (h *HTTP) Join(ctx context.Context, token, channel string) (protocol.JoinResponse, error) {
	if !validTownChannel(channel) {
		return protocol.JoinResponse{}, ErrResponse
	}
	var wire townJoinWire
	if e := h.townHTTP(ctx, http.MethodPost, protocol.RouteTownJoin, token, protocol.JoinRequest{ChannelID: channel}, http.StatusOK, &wire); e != nil {
		return protocol.JoinResponse{}, e
	}
	out := protocol.JoinResponse{ChannelID: wire.ChannelID, PublicActorID: wire.PublicActorID}
	if !validTownJoin(out) || out.ChannelID != channel {
		return protocol.JoinResponse{}, ErrResponse
	}
	return out, nil
}
func (h *HTTP) Leave(ctx context.Context, token string) error {
	return h.townHTTP(ctx, http.MethodPost, protocol.RouteTownLeave, token, nil, http.StatusNoContent, nil)
}

var townConnectionCounter atomic.Uint64

func nextTownConnection() uint64 {
	for {
		old := townConnectionCounter.Load()
		if old == math.MaxUint64 {
			return 0
		}
		if townConnectionCounter.CompareAndSwap(old, old+1) {
			return old + 1
		}
	}
}

// TownFrame is a detached snapshot delivered with an immutable local stream
// generation. The receiving game thread MUST discard frames whose Generation
// differs from its active connection. Self is the authoritative pose, never
// an inferred local prediction; Snapshot contains self and all visible peers.
type TownFrame struct {
	Generation    uint64
	Snapshot      protocol.TownSnapshot
	Self          protocol.TownPeer
	Received      time.Time
	Prediction    protocol.MovementSelf // private self observation, never position authority
	HasPrediction bool
}
type TownConnection struct {
	conn                                 *websocket.Conn
	origin                               *HTTP
	accessDigest                         [32]byte
	latest                               atomic.Pointer[TownFrame]
	generation                           uint64
	fishingGeneration                    uint64 // exact opaque server value; never local stream epoch
	prediction                           bool
	lastPrediction                       protocol.MovementSelf
	lastPredictionSentThrough            uint64     // frozen at accept, under predictionMu
	predictionMu                         sync.Mutex // atomic private pose + intent observation
	predictionInputs                     MovementInputRing
	sendAllocated                        uint64 // under predictionMu; includes in-flight allocated seq
	selfReady                            atomic.Bool
	joined                               protocol.JoinResponse
	readMu, writeMu                      sync.Mutex
	lastSequence, lastTick, sendSequence uint64
	closed                               atomic.Bool
}

// TownPredictionObservation is detached presentation input only. The exact
// authoritative pose and coherent private metadata are paired with a bounded
// local history. No public peer slice, state pointer, or bearer is exposed.
type TownPredictionObservation struct {
	Pose                                    protocol.TownPeer
	Self                                    protocol.MovementSelf
	Generation, Lease, Sequence, ServerTick uint64
	SentThrough                             uint64 // locally allocated sequence ceiling at this frame acceptance
	ChannelID                               string
	Received                                time.Time
	Inputs                                  MovementInputHistory
}

func (c *TownConnection) LatestTownPrediction() (TownPredictionObservation, bool) {
	if c == nil || c.conn == nil || !c.prediction || c.closed.Load() {
		return TownPredictionObservation{}, false
	}
	c.predictionMu.Lock()
	defer c.predictionMu.Unlock()
	f := c.latest.Load()
	if c.closed.Load() || !c.selfReady.Load() || f == nil || !f.HasPrediction || f.Generation != c.generation || f.Prediction.Generation != c.fishingGeneration {
		return TownPredictionObservation{}, false
	}
	return TownPredictionObservation{
		Pose: f.Self, Self: f.Prediction, Generation: f.Generation, Lease: c.fishingGeneration,
		Sequence: f.Snapshot.Sequence, ServerTick: f.Snapshot.ServerTick, ChannelID: f.Snapshot.ChannelID,
		Received: f.Received, Inputs: c.predictionInputs.Snapshot(), SentThrough: c.lastPredictionSentThrough,
	}, true
}

func (c *TownConnection) Generation() uint64            { return c.generation }
func (c *TownConnection) Joined() protocol.JoinResponse { return c.joined }
func (c *TownConnection) Close() error {
	if c == nil || c.conn == nil || c.closed.Swap(true) {
		return nil
	}
	return c.conn.CloseNow()
}

// DialTown transfers no identity or coordinates beyond the canonical auth
// header. The first frame must still be read before adopting the mode. The
// bound Join response is not treated as a connected actor.
func (h *HTTP) DialTown(ctx context.Context, token string, join protocol.JoinResponse) (*TownConnection, error) {
	return h.dialTown(ctx, token, join, "")
}

// DialTownFishing negotiates one explicit protocol and consumes exactly
// one lease frame before ordinary snapshots. No legacy retry or downgrade.
func (h *HTTP) DialTownFishing(ctx context.Context, token string, join protocol.JoinResponse) (*TownConnection, error) {
	return h.dialTown(ctx, token, join, protocol.FishingTownSubprotocol)
}

// DialTownPrediction inherits the existing server-generation lease handshake,
// and thereafter accepts only the explicit prediction envelope.
func (h *HTTP) DialTownPrediction(ctx context.Context, token string, join protocol.JoinResponse) (*TownConnection, error) {
	return h.dialTown(ctx, token, join, protocol.MovementPredictionSubprotocol)
}

// FishingModeLease is usable only after a validated self snapshot on this
// opted-in live connection. The game must additionally check this object is
// its active stream when beginning/sending an action; a superseded remote
// socket is invalidated as soon as read/close observes its termination.
func (c *TownConnection) FishingModeLease() (FishingLease, bool) {
	if c == nil || c.conn == nil || c.fishingGeneration == 0 || !c.selfReady.Load() || c.closed.Load() {
		return FishingLease{}, false
	}
	return FishingLease{TownGeneration: c.fishingGeneration}, true
}

func (h *HTTP) dialTown(ctx context.Context, token string, join protocol.JoinResponse, expectedSubprotocol string) (*TownConnection, error) {
	digest, e := auth.DigestToken(token)
	if e != nil || !validTownJoin(join) {
		return nil, ErrResponse
	}
	u := *h.base
	u.Path = protocol.RouteTownWS
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	head := http.Header{"Authorization": []string{"Bearer " + token}}
	opts := &websocket.DialOptions{HTTPClient: h.http, HTTPHeader: head, CompressionMode: websocket.CompressionDisabled}
	if expectedSubprotocol != "" {
		opts.Subprotocols = []string{expectedSubprotocol}
	}
	handshake, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	conn, resp, e := websocket.Dial(handshake, u.String(), opts)
	if e != nil {
		if resp != nil {
			if resp.Body == nil {
				return nil, &Error{Status: resp.StatusCode, Code: "HTTP_ERROR"}
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8193))
			return nil, &Error{Status: resp.StatusCode, Code: responseErrorCode(raw)}
		}
		return nil, ErrTransport
	}
	var fishingGeneration uint64
	if expectedSubprotocol != "" {
		if conn.Subprotocol() != expectedSubprotocol {
			_ = conn.CloseNow()
			return nil, ErrResponse
		}
		conn.SetReadLimit(512)
		typ, raw, readErr := conn.Read(handshake)
		if readErr != nil {
			_ = conn.CloseNow()
			return nil, ErrTransport
		}
		if typ != websocket.MessageText {
			_ = conn.CloseNow()
			return nil, ErrResponse
		}
		fishingGeneration, e = DecodeFishingTownLeaseFrame(raw)
		if e != nil {
			_ = conn.CloseNow()
			return nil, ErrResponse
		}
	} else if conn.Subprotocol() != "" {
		_ = conn.CloseNow()
		return nil, ErrResponse
	}
	gen := nextTownConnection()
	if gen == 0 {
		conn.CloseNow()
		return nil, ErrTransport
	}
	conn.SetReadLimit(maxTownWireBytes)
	return &TownConnection{conn: conn, origin: h, accessDigest: digest, generation: gen, fishingGeneration: fishingGeneration, prediction: expectedSubprotocol == protocol.MovementPredictionSubprotocol, joined: join}, nil
}
func validTownDirection(d protocol.Direction, stop bool) bool {
	switch d {
	case protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight:
		return true
	case protocol.DirectionStop:
		return stop
	}
	return false
}

// SendDirection serializes a single per-connection sequence; only eight discrete
// directions and explicit stop cross the wire. Call at direction changes and
// a bounded heartbeat interval (e.g. 250 ms while held), never per render draw.
func (c *TownConnection) SendDirection(ctx context.Context, d protocol.Direction) error {
	return c.sendDirection(ctx, d, 0, 0)
}

// SendDirectionWithIntent attaches a local-only visual intent binding to the
// exact direction selected by the owner input pump. Neither epoch nor ID is
// sent on wire, changes movement authority, or bypasses the existing gate.
// Zero-valued/unbound intent is deliberately conservative for legacy callers.
func (c *TownConnection) SendDirectionWithIntent(ctx context.Context, d protocol.Direction, bindingEpoch, intentID uint64) error {
	return c.sendDirection(ctx, d, bindingEpoch, intentID)
}

func (c *TownConnection) sendDirection(ctx context.Context, d protocol.Direction, bindingEpoch, intentID uint64) error {
	if d != protocol.DirectionStop && !protocol.IsMoveDirection(d) {
		return ErrResponse
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil || c.closed.Load() || c.sendSequence >= math.MaxInt64 {
		return ErrTransport
	}
	c.sendSequence++
	raw, e := json.Marshal(protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: c.sendSequence, Direction: d})
	if e != nil {
		return ErrResponse
	}
	if c.prediction {
		c.predictionMu.Lock()
		c.sendAllocated = c.sendSequence
		if bindingEpoch == 0 || intentID == 0 {
			bindingEpoch, intentID = 0, 0
		}
		c.predictionInputs.BeginBound(c.sendSequence, d, time.Now(), bindingEpoch, intentID)
		c.predictionMu.Unlock()
	}
	if e = c.conn.Write(ctx, websocket.MessageText, raw); e != nil {
		_ = c.Close()
		return ErrTransport
	}
	if c.prediction {
		c.predictionMu.Lock()
		ok := c.predictionInputs.Confirm(c.sendSequence, time.Now())
		c.predictionMu.Unlock()
		if !ok {
			_ = c.Close()
			return ErrTransport
		}
	}
	return nil
}
func decodeTownFrame(raw []byte, join protocol.JoinResponse, gen uint64, received time.Time) (TownFrame, error) {
	var wire townFrameWire
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), maxTownWireBytes, &wire) != nil {
		return TownFrame{}, ErrResponse
	}
	return validateTownFrameWire(wire, join, gen, received)
}

func decodeTownPredictionFrame(raw []byte, join protocol.JoinResponse, gen, lease uint64, received time.Time) (TownFrame, error) {
	var wire townPredictionFrameWire
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), maxTownWireBytes, &wire) != nil || wire.Type != protocol.TownPredictionMessageType || wire.Self.Generation != lease {
		return TownFrame{}, ErrResponse
	}
	out, err := validateTownFrameWire(wire.Snapshot, join, gen, received)
	if err != nil || !wire.Self.Valid(out.Snapshot.ServerTick, out.Self.Motion == protocol.MotionWalk) {
		return TownFrame{}, ErrResponse
	}
	out.Prediction, out.HasPrediction = wire.Self, true
	return out, nil
}

func validateTownFrameWire(wire townFrameWire, join protocol.JoinResponse, gen uint64, received time.Time) (TownFrame, error) {
	if wire.Type != protocol.SnapshotMessageType || wire.ChannelID != join.ChannelID || wire.Sequence == 0 || len(wire.Peers) == 0 || len(wire.Peers) > protocol.MaxTownPeers {
		return TownFrame{}, ErrResponse
	}
	spec := rc.Active().Town
	width, height := float64(spec.Cols*r.Tile), float64(spec.Rows*r.Tile)
	out := TownFrame{Generation: gen, Received: received, Snapshot: protocol.TownSnapshot{Type: wire.Type, ChannelID: wire.ChannelID, Sequence: wire.Sequence, ServerTick: wire.ServerTick, Peers: make([]protocol.TownPeer, 0, len(wire.Peers))}}
	seen := map[string]bool{}
	for _, p := range wire.Peers {
		_, nameErr := auth.NormalizeUsername(p.Name)
		if !validActorID(p.ID) || seen[p.ID] || nameErr != nil || strings.TrimSpace(p.Name) != p.Name || math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || p.X < 0 || p.Y < 0 || p.X >= width || p.Y >= height || !validTownDirection(p.Facing, false) || (p.Motion != protocol.MotionIdle && p.Motion != protocol.MotionWalk) || p.Appearance != protocol.DefaultAppearanceKey {
			return TownFrame{}, ErrResponse
		}
		seen[p.ID] = true
		x := protocol.TownPeer{PublicActorID: p.ID, DisplayName: p.Name, X: p.X, Y: p.Y, Facing: p.Facing, Motion: p.Motion, AppearanceKey: p.Appearance}
		out.Snapshot.Peers = append(out.Snapshot.Peers, x)
		if p.ID == join.PublicActorID {
			out.Self = x
		}
	}
	if out.Self.PublicActorID == "" {
		return TownFrame{}, ErrResponse
	}
	return out, nil
}

// Read returns a fresh detached frame or closes on invalid, stale or foreign
// wire input. A read deadline is terminal for this websocket; the controller
// must rejoin explicitly rather than silently substituting a new generation.
func (c *TownConnection) Read(ctx context.Context) (TownFrame, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	if c.conn == nil || c.closed.Load() {
		return TownFrame{}, ErrTransport
	}
	typ, raw, e := c.conn.Read(ctx)
	if e != nil {
		_ = c.Close()
		return TownFrame{}, ErrTransport
	}
	if typ != websocket.MessageText {
		_ = c.Close()
		return TownFrame{}, ErrResponse
	}
	var out TownFrame
	received := time.Now()
	if c.prediction {
		out, e = decodeTownPredictionFrame(raw, c.joined, c.generation, c.fishingGeneration, received)
	} else {
		out, e = decodeTownFrame(raw, c.joined, c.generation, received)
	}
	if e != nil || out.Snapshot.Sequence <= c.lastSequence || out.Snapshot.ServerTick < c.lastTick {
		_ = c.Close()
		return TownFrame{}, ErrResponse
	}
	if c.prediction {
		c.predictionMu.Lock()
		defer c.predictionMu.Unlock()
		// Permit an accepted in-flight write (a fast server may respond
		// before Write returns). The core will see it separately, never
		// consider it confirmed, and re-anchor if history is ambiguous.
		if out.Prediction.AcceptedSeq > c.sendAllocated || c.lastSequence != 0 && !out.Prediction.Follows(c.lastPrediction) {
			_ = c.Close()
			return TownFrame{}, ErrResponse
		}
		c.lastPrediction = out.Prediction
		c.lastPredictionSentThrough = c.sendAllocated
	}
	c.lastSequence, c.lastTick = out.Snapshot.Sequence, out.Snapshot.ServerTick
	c.latest.Store(&out)
	c.selfReady.Store(true)
	return out, nil
}

// Frames runs the sole reader in a bounded, latest-only mailbox. The game
// thread consumes detached frames and drops any prior stream generation.
// Errors use a separate one-slot terminal channel so a lost frame cannot
// hide a disconnect. Cancel the context or Close on logout, mode switch or
// shutdown. Do not call Read concurrently with Frames.
func (c *TownConnection) Frames(ctx context.Context) (<-chan TownFrame, <-chan error) {
	frames := make(chan TownFrame, 1)
	done := make(chan error, 1)
	go func() {
		defer close(frames)
		defer close(done)
		defer c.Close()
		for {
			f, e := c.Read(ctx)
			if e != nil {
				done <- e
				return
			}
			if ctx.Err() != nil {
				done <- ctx.Err()
				return
			}
			select {
			case frames <- f:
			default:
				select {
				case <-frames:
				default:
				}
				select {
				case frames <- f:
				case <-ctx.Done():
					done <- ctx.Err()
					return
				}
			}
		}
	}()
	return frames, done
}

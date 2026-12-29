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
	Generation uint64
	Snapshot   protocol.TownSnapshot
	Self       protocol.TownPeer
	Received   time.Time
}
type TownConnection struct {
	conn                                 *websocket.Conn
	origin                               *HTTP
	accessDigest                         [32]byte
	latest                               atomic.Pointer[TownFrame]
	generation                           uint64
	fishingGeneration                    uint64 // exact opaque server value; never local stream epoch
	selfReady                            atomic.Bool
	joined                               protocol.JoinResponse
	readMu, writeMu                      sync.Mutex
	lastSequence, lastTick, sendSequence uint64
	closed                               atomic.Bool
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
	return h.dialTown(ctx, token, join, false)
}

// DialTownFishing negotiates one explicit protocol and consumes exactly
// one lease frame before ordinary snapshots. No legacy retry or downgrade.
func (h *HTTP) DialTownFishing(ctx context.Context, token string, join protocol.JoinResponse) (*TownConnection, error) {
	return h.dialTown(ctx, token, join, true)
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

func (h *HTTP) dialTown(ctx context.Context, token string, join protocol.JoinResponse, fishing bool) (*TownConnection, error) {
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
	if fishing {
		opts.Subprotocols = []string{protocol.FishingTownSubprotocol}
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
	if fishing {
		if conn.Subprotocol() != protocol.FishingTownSubprotocol {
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
	return &TownConnection{conn: conn, origin: h, accessDigest: digest, generation: gen, fishingGeneration: fishingGeneration, joined: join}, nil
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

// SendDirection serializes a single per-connection sequence; only cardinal
// directions and explicit stop cross the wire. Call at direction changes and
// a bounded heartbeat interval (e.g. 250 ms while held), never per render draw.
func (c *TownConnection) SendDirection(ctx context.Context, d protocol.Direction) error {
	if !validTownDirection(d, true) {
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
	if e = c.conn.Write(ctx, websocket.MessageText, raw); e != nil {
		_ = c.Close()
		return ErrTransport
	}
	return nil
}
func decodeTownFrame(raw []byte, join protocol.JoinResponse, gen uint64, received time.Time) (TownFrame, error) {
	var wire townFrameWire
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), maxTownWireBytes, &wire) != nil || wire.Type != protocol.SnapshotMessageType || wire.ChannelID != join.ChannelID || wire.Sequence == 0 || len(wire.Peers) == 0 || len(wire.Peers) > protocol.MaxTownPeers {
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
	out, e := decodeTownFrame(raw, c.joined, c.generation, time.Now())
	if e != nil || out.Snapshot.Sequence <= c.lastSequence || out.Snapshot.ServerTick < c.lastTick {
		_ = c.Close()
		return TownFrame{}, ErrResponse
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

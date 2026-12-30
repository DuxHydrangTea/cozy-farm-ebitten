//go:build !js

package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sync"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Online town owns only stream/presentation state. The committed farm
// snapshot stays in mmoShell.preview.s, never gets a persistent TownVisit.
type mmoTownRuntime struct {
	mode           string // "" private farm; choose; joining; town; recover_join; leaving; recover_leave
	previous       string
	target         string
	epoch          uint64
	joined         protocol.JoinResponse
	panel          *riverMMOTown
	conn           *client.TownConnection
	frames         <-chan client.TownFrame
	terminal       <-chan error
	cancel         context.CancelFunc
	pump           *mmoTownDirectionPump
	frame          client.TownFrame
	hasFrame       bool
	stride         float64
	walkVisual     mmoWalkPhase
	presentation   mmoTownPresentation // render only; no authoritative pose replacement
	prediction     mmoTownPrediction   // negotiated, detached self-only visual state
	requireNeutral bool
	focusBlocked   bool
	uncertain      bool
	recoverFrom    string
	revisionFloor  int64
}
type mmoTownResult struct {
	kind   string
	epoch  uint64
	target string
	list   protocol.ChannelsResponse
	joined protocol.JoinResponse
	conn   *client.TownConnection
	frame  client.TownFrame
	auth   client.Auth
	loaded client.Loaded
	state  *r.State
	farm   *client.FarmSocket
	err    error
}
type mmoTownDirectionPump struct {
	mu                     sync.Mutex
	desired                protocol.Direction
	bindingEpoch, intentID uint64
	changed                chan struct{}
}

func newMMOTownDirectionPump(ctx context.Context, c *client.TownConnection) *mmoTownDirectionPump {
	p := &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-p.changed:
			}
			d, bindingEpoch, intentID := p.directionForWrite()
			op, stop := context.WithTimeout(ctx, 2*time.Second)
			err := c.SendDirectionWithIntent(op, d, bindingEpoch, intentID)
			stop()
			if err != nil {
				_ = c.Close()
				return
			}
		}
	}()
	return p
}
func (p *mmoTownDirectionPump) directionForWrite() (protocol.Direction, uint64, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.desired, p.bindingEpoch, p.intentID
}
func (p *mmoTownDirectionPump) set(d protocol.Direction) {
	p.setBound(d, 0, 0)
}

// The sole local direction writer captures the exact direction and binding
// together. A coalesced edge that was never selected by the pump cannot
// be bound to any actual transport sequence. All ordinary stops are unbound.
func (p *mmoTownDirectionPump) setBound(d protocol.Direction, epoch, intentID uint64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	changed := p.desired != d
	p.desired = d
	if epoch == 0 || intentID == 0 {
		epoch, intentID = 0, 0
	}
	p.bindingEpoch, p.intentID = epoch, intentID
	p.mu.Unlock()
	if changed {
		select {
		case p.changed <- struct{}{}:
		default:
		}
	}
}
func (g *mmoShell) townAPI() (client.TownAPI, bool) { a, ok := g.api.(client.TownAPI); return a, ok }
func (g *mmoShell) townBlocksFarm() bool            { return g.town.mode != "" }
func (g *mmoShell) closeTownStream() {
	g.townMarket = mmoTownMarketUI{}
	g.townShop = mmoTownShop{}
	t := &g.town
	t.pump.set(protocol.DirectionStop)
	if t.cancel != nil {
		t.cancel()
	}
	if t.conn != nil {
		_ = t.conn.Close()
	}
	t.conn = nil
	t.cancel = nil
	t.frames = nil
	t.terminal = nil
	t.pump = nil
	t.hasFrame = false
	t.stride = 0
	t.walkVisual = mmoWalkPhase{}
	t.presentation = mmoTownPresentation{}
	t.prediction = mmoTownPrediction{}
	t.frame = client.TownFrame{}
	if t.panel != nil {
		t.panel.peers.Leave()
		t.panel.streamEpoch = 0
	}
}
func (g *mmoShell) resetMMOTown() {
	g.closeTownStream()
	if g.preview != nil {
		g.preview.mmoTown = nil
	}
	if g.cachedPreview != nil {
		g.cachedPreview.mmoTown = nil
	}
	g.town = mmoTownRuntime{}
}

// Compare a fresh socket pose with the exact loaded revision, not a
// persisted gate position or an interpolated camera preview.
func (g *mmoShell) canJoinTown() bool { return g.canJoinTownPhysical(indoorDirection()) }

// Recheck real neutral input both on opening and choosing a channel; a
// previously stopped wire ACK is not proof that the player is no longer
// holding movement after a modal/focus transition.
func (g *mmoShell) canJoinTownPhysical(direction protocol.Direction) bool {
	if direction != protocol.DirectionStop || g.farmNeutral || g.inputFocusBlocked || g.farmMap.phase != "" || g.fishingLocked() || g.indoor.mode != "" || g.preview == nil || g.preview.s == nil || g.preview.s.InTown() || g.preview.s.InInterior() ||
		g.movement.socket == nil || g.auth.AccessToken == "" || g.loaded.Profile.Account != g.auth.Account || g.loaded.Profile.FarmID != g.auth.FarmID || g.loaded.Farm.FarmID != g.auth.FarmID || !g.hasRevision || g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[g.commandOwner()] || g.pending != nil || g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.cadenceVisualActive() || g.shipping.open || g.building.open || g.productive.open {
		return false
	}
	p, lease, ok := g.movement.socket.StoppedWitness()
	if !ok || lease.AccountID != g.auth.Account.ID || lease.FarmID != g.auth.FarmID || p.Generation != lease.Generation || p.Revision != g.loaded.Farm.Revision || p.Moving {
		return false
	}
	view := *g.preview.s
	view.Player = world.Vec{X: p.X, Y: p.Y}
	return view.NearTravel()
}
func (g *mmoShell) initTownPanel() {
	if g.town.panel != nil {
		return
	}
	spec := rc.Active().Town
	p := newRiverMMOTown(float64(spec.Cols*r.Tile), float64(spec.Rows*r.Tile), time.Now)
	p.refresh = func() { g.refreshTownChannels() }
	p.join = func(epoch uint64, channel string) { g.beginTownJoin(epoch, channel, false) }
	g.town.panel = p
}
func (g *mmoShell) refreshTownChannels() {
	a, ok := g.townAPI()
	if !ok || g.pending != nil || g.auth.AccessToken == "" {
		if g.town.panel != nil {
			g.town.panel.loading = false
		}
		return
	}
	token := g.auth.AccessToken
	g.start(func(ctx context.Context) mmoResult {
		list, err := a.Channels(ctx, token)
		return mmoResult{town: &mmoTownResult{kind: "list", list: list, err: err}}
	})
}
func (g *mmoShell) openTownChooser() {
	if !g.canJoinTown() {
		g.notice = "Đến cổng phố, dừng lại và chờ vị trí server."
		return
	}
	g.initTownPanel()
	g.town.mode = "choose"
	g.town.panel.open = true
	g.movement.socket.SetDirection(protocol.DirectionStop)
	g.town.panel.refreshChannels()
}

// A first farm->town POST may fail after its private checkpoint committed
// (e.g. concurrent capacity loss). Only an actual existing town switch
// with a fresh old stream can prove a definite reject did not change mode.
func townJoinCanKeepOld(previous string, uncertain, accepted, freshOldTown bool, err error) bool {
	return previous == "town" && !uncertain && !accepted && freshOldTown && townKnownReject(err)
}
func freshTownFrame(now time.Time, f client.TownFrame) bool {
	return !f.Received.IsZero() && !now.Before(f.Received) && now.Sub(f.Received) <= time.Second
}
func townJoinSnapshotValid(want client.Auth, floor int64, got client.Auth, loaded client.Loaded, state *r.State) bool {
	return floor >= 0 && got.AccessToken != "" && got.Account == want.Account && got.FarmID == want.FarmID &&
		loaded.Profile.Account == want.Account && loaded.Profile.FarmID == want.FarmID && loaded.Profile.AppearanceID == protocol.DefaultAppearanceKey &&
		loaded.Farm.FarmID == want.FarmID && loaded.Farm.Revision >= floor && loaded.Farm.SchemaVersion == r.UnitEconomySaveVersion &&
		state != nil && state.UnitEconomyActive() && !state.InTown() && !state.InInterior() && state.NearTravel()
}

type mmoTownFishingDialer interface {
	DialTownFishing(context.Context, string, protocol.JoinResponse) (*client.TownConnection, error)
}

func (g *mmoShell) beginTownJoin(epoch uint64, channel string, retry bool) {
	a, ok := g.townAPI()
	if !ok || g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	t := &g.town
	if !retry {
		if t.mode == "choose" && !g.canJoinTown() {
			t.panel.joined(epoch, channel, "", "INVALID_ACTION")
			return
		}
		if t.mode != "choose" && t.mode != "town" {
			return
		}
		if t.mode == "town" && (!t.hasFrame || t.conn == nil || !freshTownFrame(time.Now(), t.frame)) {
			return
		}
		t.previous = t.mode
		t.uncertain = false
		t.revisionFloor = max(g.loaded.Farm.Revision, g.lastRevision, g.acknowledgedFloor[g.commandOwner()])
		t.epoch = epoch
		t.target = channel
	} else if t.mode != "recover_join" || channel != t.target {
		return
	}
	t.presentation = mmoTownPresentation{}
	t.mode = "joining"
	t.revisionFloor = max(t.revisionFloor, g.loaded.Farm.Revision, g.lastRevision, g.acknowledgedFloor[g.commandOwner()])
	if g.movement.socket != nil {
		if pose, ok := g.movement.socket.LatestPose(); ok {
			t.revisionFloor = max(t.revisionFloor, pose.Revision)
		}
	}
	floor := t.revisionFloor
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
	t.pump.set(protocol.DirectionStop)
	auth, api := g.auth, g.api
	predictionEnabled := g.townPredictionEnabled
	g.start(func(ctx context.Context) mmoResult {
		op, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		joined, err := a.Join(op, auth.AccessToken, channel)
		res := &mmoTownResult{kind: "join", epoch: epoch, target: channel, joined: joined, err: err}
		if err != nil {
			return mmoResult{town: res}
		}
		// POST may checkpoint a newer private revision. Read the exact owned
		// V12 snapshot AFTER success and BEFORE attaching/presenting the room.
		loaded := loadMMO(op, api, auth)
		res.auth, res.loaded, res.state, res.err = loaded.auth, loaded.loaded, loaded.state, loaded.err
		if res.err == nil && !townJoinSnapshotValid(auth, floor, res.auth, res.loaded, res.state) {
			res.err = client.ErrResponse
		}
		if res.err == nil {
			res.conn, res.err = dialMMOTownMovement(op, a, res.auth.AccessToken, joined, predictionEnabled)
		}
		if res.err == nil {
			res.frame, res.err = res.conn.Read(op)
		}
		if res.err != nil && res.conn != nil {
			_ = res.conn.Close()
			res.conn = nil
		}
		return mmoResult{town: res}
	})

}
func townKnownReject(err error) bool {
	var h *client.Error
	if !errors.As(err, &h) {
		return false
	}
	switch h.Code {
	case "CHANNEL_FULL", "NOT_FOUND":
		return h.Status == http.StatusConflict || h.Status == http.StatusNotFound
	case "INVALID_ACTION", "INVALID_REQUEST":
		return h.Status == http.StatusBadRequest
	}
	return false
}
func townErrorCode(err error) string {
	var h *client.Error
	if errors.As(err, &h) {
		return h.Code
	}
	return "DISCONNECTED"
}

// A terminal stream signal supersedes any buffered latest frame. Never
// present old-room peers after a stream dies or a new generation is installed.
// pullTownFrame is bounded and terminal-first; an invalidated generation
// cannot resurrect an old-room peer or self pose in the game thread.
func pullTownFrame(frames <-chan client.TownFrame, terminal <-chan error, generation uint64, joined protocol.JoinResponse) (client.TownFrame, bool, bool) {
	select {
	case <-terminal:
		return client.TownFrame{}, false, true
	default:
	}
	select {
	case f, ok := <-frames:
		if !ok {
			return client.TownFrame{}, false, true
		}
		select {
		case <-terminal:
			return client.TownFrame{}, false, true
		default:
		}
		if f.Generation != generation || f.Snapshot.ChannelID != joined.ChannelID || f.Self.PublicActorID != joined.PublicActorID {
			return client.TownFrame{}, false, false
		}
		return f, true, false
	default:
		return client.TownFrame{}, false, false
	}
}
func (g *mmoShell) pollTownStream() {
	t := &g.town
	if t.conn == nil {
		return
	}
	f, ok, dead := pullTownFrame(t.frames, t.terminal, t.conn.Generation(), t.joined)
	if dead {
		g.closeTownStream()
		if t.mode == "town" {
			t.mode = "recover_join"
			t.target = t.joined.ChannelID
			t.uncertain = true
		}
		return
	}
	if ok {
		if g.preview == nil {
			g.closeTownStream()
			t.mode = "recover_join"
			t.target = t.joined.ChannelID
			t.uncertain = true
			return
		}
		if _, valid := mmoTownProjection(g.preview.s, f); !valid {
			g.closeTownStream()
			t.mode = "recover_join"
			t.target = t.joined.ChannelID
			t.uncertain = true
			return
		}
		if t.mode == "town" && t.hasFrame && !t.focusBlocked && !t.requireNeutral {
			t.presentation = nextMMOTownPresentation(t.presentation, t.frame, f, t.stride)
		} else {
			t.presentation = mmoTownPresentation{}
		}
		if t.hasFrame && f.Self.Motion == protocol.MotionWalk {
			previous := world.Vec{X: t.frame.Self.X, Y: t.frame.Self.Y}
			next := world.Vec{X: f.Self.X, Y: f.Self.Y}
			t.stride = math.Mod(t.stride+math.Sqrt(world.Dist2(previous, next)), 63)
		} else {
			t.stride = 0
		}
		t.frame = f
		t.hasFrame = true
		if t.panel != nil {
			_, _ = t.panel.acceptSnapshot(f.Generation, f.Snapshot, f.Received)
		}
	}
	if t.mode == "town" && (!t.hasFrame || !freshTownFrame(time.Now(), t.frame)) {
		t.pump.set(protocol.DirectionStop)
		g.closeTownStream()
		t.mode = "recover_join"
		t.target = t.joined.ChannelID
		t.uncertain = true
		g.notice = "Mất cập nhật vị trí phố. Đang tự kết nối lại đúng kênh."
	}
}
func (g *mmoShell) finishTown(res *mmoTownResult) {
	if res == nil {
		return
	}
	t := &g.town
	switch res.kind {
	case "list":
		if t.panel == nil {
			return
		}
		if res.err != nil {
			t.panel.channelsError(townErrorCode(res.err))
		} else {
			_ = t.panel.channelsResponse(res.list)
		}
	case "join":
		if t.mode != "joining" || res.epoch != t.epoch || res.target != t.target {
			if res.conn != nil {
				_ = res.conn.Close()
			}
			return
		}
		if res.joined.ChannelID != "" && townJoinSnapshotValid(g.auth, t.revisionFloor, res.auth, res.loaded, res.state) {
			// A valid private checkpoint observed before a failed town attach is
			// still a durable revision floor on all later recovery branches.
			t.revisionFloor = max(t.revisionFloor, res.loaded.Farm.Revision)
		}
		if res.err != nil || res.conn == nil {
			// Only a definite rejection of the first POST can preserve an old
			// connected mode. Once a join response arrived, the old lease is
			// invalid even if attaching the new WS failed.
			if townJoinCanKeepOld(t.previous, t.uncertain, res.joined.ChannelID != "", t.conn != nil && t.hasFrame && freshTownFrame(time.Now(), t.frame), res.err) {
				t.mode = t.previous
				t.panel.joined(t.epoch, t.target, "", townErrorCode(res.err))
				return
			}
			if res.joined.ChannelID != "" {
				g.closeFarmMovement()
				g.closeTownStream()
				t.joined = res.joined
				if res.auth.AccessToken != "" && res.auth.Account == g.auth.Account && res.auth.FarmID == g.auth.FarmID {
					g.auth = res.auth
				}
			}
			t.mode = "recover_join"
			t.uncertain = true
			g.notice = "Chưa xác nhận kênh. Đang tự xác minh đúng kênh."
			return
		}
		// A typed self frame alone is not mutation/refresh readiness. Require the
		// owned private checkpoint at the retained revision floor, then install.
		validSnapshot := townJoinSnapshotValid(g.auth, t.revisionFloor, res.auth, res.loaded, res.state)
		_, validPose := mmoTownProjection(res.state, res.frame)
		if !validSnapshot || !validPose || !freshTownFrame(time.Now(), res.frame) || res.frame.Generation != res.conn.Generation() || res.frame.Self.PublicActorID != res.joined.PublicActorID || res.frame.Snapshot.ChannelID != res.joined.ChannelID {
			_ = res.conn.Close()
			g.closeFarmMovement()
			g.closeTownStream()
			if res.auth.AccessToken != "" && res.auth.Account == g.auth.Account && res.auth.FarmID == g.auth.FarmID {
				g.auth = res.auth
			}
			t.joined = res.joined
			t.uncertain = true
			t.mode = "recover_join"
			return
		}
		g.closeFarmMovement()
		g.closeTownStream()
		g.auth = res.auth
		if !g.installMMOSnapshot(res.loaded, res.state) {
			_ = res.conn.Close()
			t.joined = res.joined
			t.uncertain = true
			t.mode = "recover_join"
			return
		}
		t.joined = res.joined
		t.conn = res.conn
		t.frame = res.frame
		t.hasFrame = true
		t.mode = "town"
		t.requireNeutral = true
		// Complete the UI join only after the actual self frame. A recovery may
		// have no pending selector (disconnect), so rebind a fresh selector epoch.
		if !t.panel.joined(t.epoch, t.target, res.joined.PublicActorID, "") {
			_ = t.panel.channels.ConfirmConnected(res.joined.ChannelID)
			_ = t.panel.peers.Join(res.joined.ChannelID, res.joined.PublicActorID)
		}
		t.panel.streamEpoch = res.conn.Generation()
		t.uncertain = false
		t.panel.open = false
		_, _ = t.panel.acceptSnapshot(res.frame.Generation, res.frame.Snapshot, res.frame.Received)
		life, cancel := context.WithCancel(context.Background())
		t.cancel = cancel
		t.frames, t.terminal = t.conn.Frames(life)
		t.pump = newMMOTownDirectionPump(life, t.conn)
		g.bindTownPrediction()
		g.notice = "Đã vào phố chung. F6 đổi kênh; E tại cổng để về."
		t.panel.refreshChannels()
	case "leave", "recover_farm":
		if res.err != nil || res.farm == nil {
			if res.auth.AccessToken != "" && res.auth.Account == g.auth.Account && res.auth.FarmID == g.auth.FarmID && res.auth.AccessToken != g.auth.AccessToken {
				g.closeFarmMovement()
				g.closeTownStream()
				g.auth = res.auth
			}
			if res.kind == "recover_farm" && t.recoverFrom == "recover_join" {
				t.mode = "recover_join"
			} else {
				t.mode = "recover_leave"
			}
			g.notice = "Chưa xác nhận về nông trại. Đang tự xác minh tiến trình."
			return
		}
		if res.auth.Account != g.auth.Account || res.auth.FarmID != g.auth.FarmID || res.loaded.Farm.Revision < t.revisionFloor {
			res.farm.Close()
			t.mode = "recover_leave"
			return
		}
		g.closeFarmMovement()
		g.resetMMOTown()
		g.auth = res.auth
		if !g.installMMOSnapshot(res.loaded, res.state) {
			res.farm.Close()
			return
		}
		g.finishFarmMovement(mmoResult{movement: res.farm})
	}
}

// Render/inspect only: copy the trusted farm state and overlay the exact
// current self pose. Never mutate the original Player/TownVisit/clock.
func mmoTownProjection(s *r.State, f client.TownFrame) (*r.State, bool) {
	if s == nil || s.InTown() || s.InInterior() || f.Self.PublicActorID == "" {
		return nil, false
	}
	pos := world.Vec{X: f.Self.X, Y: f.Self.Y}
	if !r.TownSweepClear(pos, pos) {
		return nil, false
	}
	cp := *s
	cp.TownVisit = &r.TownVisit{Zone: rc.Active().Town.ID, Content: rc.Active().Digest(), FarmReturn: s.Player}
	cp.Player = pos
	return &cp, true
}
func (g *mmoShell) townCanReturn() bool {
	t := &g.town
	return t.mode == "town" && t.hasFrame && t.conn != nil && !t.panel.open && t.frame.Generation == t.conn.Generation() && freshTownFrame(time.Now(), t.frame) && t.frame.Self.Motion == protocol.MotionIdle && r.TownPortalReach(world.Vec{X: t.frame.Self.X, Y: t.frame.Self.Y})
}
func (g *mmoShell) beginTownLeave(retry bool) {
	a, ok := g.townAPI()
	if !ok || g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	t := &g.town
	if !retry && !g.townCanReturn() {
		return
	}
	if retry && t.mode != "recover_leave" {
		return
	}
	if t.conn == nil {
		g.recoverFarmMode()
		return
	}
	t.presentation = mmoTownPresentation{}
	t.mode = "leaving"
	t.pump.set(protocol.DirectionStop)
	conn := t.conn
	auth := g.auth
	api, enabled := g.api, g.farmPredictionEnabled
	g.start(func(ctx context.Context) mmoResult {
		op, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		_ = conn.SendDirection(op, protocol.DirectionStop)
		err := a.Leave(op, auth.AccessToken)
		if err != nil {
			return mmoResult{town: &mmoTownResult{kind: "leave", err: err}}
		}
		_ = conn.Close()
		return mmoResult{town: g.loadFarmMode(op, api, auth, "leave", enabled)}
	})
}
func (g *mmoShell) loadFarmMode(ctx context.Context, api client.API, auth client.Auth, kind string, enabled bool) *mmoTownResult {
	out := loadMMO(ctx, api, auth)
	res := &mmoTownResult{kind: kind, auth: out.auth, loaded: out.loaded, state: out.state, err: out.err}
	if out.err != nil {
		return res
	}
	movement, ok := api.(client.FarmMovementAPI)
	if !ok || out.state == nil || out.state.InTown() || out.state.InInterior() {
		res.err = client.ErrResponse
		return res
	}
	res.farm, res.err = dialMMOFarmMovement(ctx, movement, out.auth, enabled)
	return res
}
func (g *mmoShell) recoverFarmMode() {
	if g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	g.town.recoverFrom = g.town.mode
	g.town.mode = "recover_leave"
	g.town.pump.set(protocol.DirectionStop)
	api, auth, enabled := g.api, g.auth, g.farmPredictionEnabled
	g.start(func(ctx context.Context) mmoResult {
		return mmoResult{town: g.loadFarmMode(ctx, api, auth, "recover_farm", enabled)}
	})
}

// Cardinal helper for indoor movement and existing non-movement action
// gates. Outdoor movement reads mmoSampleMovementKeys instead.
func townDirection() protocol.Direction {
	switch {
	case e.IsKeyPressed(e.KeyW) || e.IsKeyPressed(e.KeyArrowUp):
		return protocol.DirectionUp
	case e.IsKeyPressed(e.KeyS) || e.IsKeyPressed(e.KeyArrowDown):
		return protocol.DirectionDown
	case e.IsKeyPressed(e.KeyA) || e.IsKeyPressed(e.KeyArrowLeft):
		return protocol.DirectionLeft
	case e.IsKeyPressed(e.KeyD) || e.IsKeyPressed(e.KeyArrowRight):
		return protocol.DirectionRight
	}
	return protocol.DirectionStop
}

// A focus/modal interruption requires a neutral physical state before
// accepting another held direction.
func townInputEdge(d protocol.Direction, focused, blocked bool, neutral *bool) protocol.Direction {
	return townInputEdgePhysical(d, d == protocol.DirectionStop, focused, blocked, neutral)
}

func townInputEdgePhysical(d protocol.Direction, physicalNeutral, focused, blocked bool, neutral *bool) protocol.Direction {
	if !focused || blocked {
		*neutral = true
		return protocol.DirectionStop
	}
	if *neutral {
		if physicalNeutral && d == protocol.DirectionStop {
			*neutral = false
		}
		return protocol.DirectionStop
	}
	return d
}
func (g *mmoShell) advanceMMOTown(inputReady bool) bool {
	if _, ok := g.townAPI(); !ok {
		return false
	}
	t := &g.town
	g.pollTownStream()
	if t.mode == "" {
		if inputReady && e.IsFocused() && g.auth.AccessToken != "" && g.pending == nil && !g.cadencePending() && !g.shipping.open && inpututil.IsKeyJustPressed(e.KeyF6) {
			g.openTownChooser()
			return true
		}
		return false
	}
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
	if !e.IsFocused() {
		g.townShop.interrupt()
		g.townMarket.interrupt()
		t.focusBlocked = true
		t.presentation = mmoTownPresentation{}
		t.pump.set(townInputEdge(protocol.DirectionStop, false, false, &t.requireNeutral))
		if t.panel != nil {
			t.panel.press = ""
		}
		return true
	}
	if t.focusBlocked {
		held := mmoMovementInputDown() || e.IsMouseButtonPressed(e.MouseButtonLeft) || (g.townMarket.open && !marketNeutral())
		for _, key := range []e.Key{e.KeyF6, e.KeyE, e.KeyF, e.KeyT, e.KeyEscape, e.KeyEnter, e.KeyPageUp, e.KeyPageDown, e.KeySpace, e.KeyMinus, e.KeyEqual, e.KeyEnd, e.Key1, e.Key2, e.Key3, e.Key5, e.KeyTab} {

			held = held || e.IsKeyPressed(key)
		}
		t.pump.set(protocol.DirectionStop)
		if !held {
			t.focusBlocked = false
		}
		return true
	}
	if !inputReady || g.pending != nil {
		t.pump.set(protocol.DirectionStop)
		return true
	}
	if g.commands.retry != nil {
		t.pump.set(protocol.DirectionStop)
		if inpututil.IsKeyJustPressed(e.KeyEscape) {
			g.openMMOSystemMenu(false)
		}
		return true
	}
	switch t.mode {
	case "choose":
		if g.preview == nil {
			t.mode = "recover_leave"
			return true
		}
		old := g.preview.mmoTown
		g.preview.mmoTown = t.panel
		g.preview.tickMMOTown()
		g.preview.mmoTown = old
		if !t.panel.open && t.mode == "choose" {
			g.resetMMOTown()
		}
	case "town":
		if !t.hasFrame || t.conn == nil {
			t.mode = "recover_join"
			return true
		}
		if g.preview == nil {
			t.mode = "recover_join"
			return true
		}
		if g.updateMMOTownMarket() {
			return true
		}
		if g.updateMMOTownShop() {
			return true
		}
		old := g.preview.mmoTown
		g.preview.mmoTown = t.panel
		handled := g.preview.tickMMOTown()
		g.preview.mmoTown = old
		if t.mode != "town" || handled || t.panel.open {
			t.pump.set(townInputEdge(protocol.DirectionStop, true, true, &t.requireNeutral))
			return true
		}
		if inpututil.IsKeyJustPressed(e.KeyE) && g.townCanReturn() {
			g.beginTownLeave(false)
			return true
		}
		if (inpututil.IsKeyJustPressed(e.KeyE) || farmPadTap(e.StandardGamepadButtonRightBottom)) && g.openMMOTownMarket() {
			return true
		}
		if inpututil.IsKeyJustPressed(e.KeyE) && g.openMMOTownShop() {
			return true
		}
		if inpututil.IsKeyJustPressed(e.KeyE) && g.openMMONearbySocial() {
			return true
		}
		if inpututil.IsKeyJustPressed(e.KeyEscape) {
			g.openMMOSystemMenu(false)
			return true
		}
		keys := mmoSampleMovementKeys()
		physical := keys.direction()
		actual := townInputEdgePhysical(physical, keys.neutral(), true, false, &t.requireNeutral)
		g.advanceTownPredictionPhysical(time.Now(), physical, actual, keys.neutral())
	case "recover_join", "recover_leave":
		// Recovery is owned by the shared Update-thread coordinator.
		if inpututil.IsKeyJustPressed(e.KeyEscape) {
			g.openMMOSystemMenu(false)
		}
	}
	return true
}
func (g *mmoShell) drawNativeTown(screen *e.Image) bool {
	t := &g.town
	if t.mode == "" {
		return false
	}
	if t.mode == "choose" && g.preview != nil {
		g.drawMMOFarmScene(screen)
		old := g.preview.mmoTown
		g.preview.mmoTown = t.panel
		g.preview.drawMMOChannelPanel(screen)
		g.preview.mmoTown = old
		return true
	}
	if t.mode == "town" && t.hasFrame && g.preview != nil {
		if cp, ok := mmoTownProjection(g.preview.s, t.frame); ok {
			p := g.preview
			old, oldTown := p.s, p.mmoTown
			p.s = cp
			p.mmoTown = t.panel
			p.frame = g.frame
			p.walk = t.frame.Self.Motion == protocol.MotionWalk
			p.stride = t.stride
			oldPresentation := p.townRenderPosition
			// Always isolate the online camera from stale farm follow, even
			// for idle or suppressed interpolation. The detached state stays
			// at the exact server pose. Accepted movement is essential spatial
			// presentation, not a cosmetic FX or reduced-motion clock.
			p.townRenderPosition = &cp.Player
			facing := t.frame.Self.Facing
			if visual, ok := g.sampleTownPrediction(time.Now()); ok {
				p.townRenderPosition = &visual.Position
				p.walk = visual.Moving
				facing = visual.Facing
				p.stride = townPredictedStride(t.stride, cp.Player, visual)
				// Do not reveal an earlier accepted interpolation segment when
				// the predictor expires or is suspended.
				t.presentation = mmoTownPresentation{}
			} else if !t.focusBlocked && !t.requireNeutral && !p.debugCollision && !g.fishingLocked() && t.presentation.matches(t.frame) {
				pos, stride := t.presentation.sample(t.frame, time.Now(), t.stride)
				p.townRenderPosition = &pos
				p.stride = stride
			} else {
				// A suppressed visual segment must not reappear if a modal
				// or debug view closes inside the interpolation window.
				t.presentation = mmoTownPresentation{}
			}
			held := protocol.DirectionStop
			if t.pump != nil {
				held, _, _ = t.pump.directionForWrite()
			}
			walk, stride, face := t.walkVisual.present(t.frame.Generation, *p.townRenderPosition, facing, p.walk, t.frame.Self.Motion == protocol.MotionWalk, held, e.IsFocused() && !t.focusBlocked)
			p.walk, p.stride, facing = walk, stride, face
			p.idle = float64(g.frame%120) / 60
			p.dir = map[protocol.Direction]r.Cell{protocol.DirectionUp: r.At(-1, 0), protocol.DirectionDown: r.At(1, 0), protocol.DirectionLeft: r.At(0, -1), protocol.DirectionRight: r.At(0, 1)}[facing]
			p.drawRiverFrame(screen)
			p.townRenderPosition = oldPresentation
			p.stride = t.stride
			p.walk = t.frame.Self.Motion == protocol.MotionWalk
			p.dir = map[protocol.Direction]r.Cell{protocol.DirectionUp: r.At(-1, 0), protocol.DirectionDown: r.At(1, 0), protocol.DirectionLeft: r.At(0, -1), protocol.DirectionRight: r.At(0, 1)}[t.frame.Self.Facing]
			p.s = old
			p.mmoTown = oldTown
			if !t.panel.open {
				fill(screen, 0, 626, 1280, 94, dark)
				g.ui.fitLabel(screen, 25, 640, 1230, "Phố chung · WASD · F1 trợ giúp · F3 nhật ký/gần đây · F6 kênh · E quầy/hội/cửa hàng/cổng · Esc: menu", 22, white)

				status := g.townHUDNotice.status(g.loaded.Farm.ModeCommandsBound, g.commands.busy, g.commands.retry != nil)
				hint := g.mmoFishingHint()
				width := 1230.
				if hint != "" {
					width = 925
					g.ui.fitLabel(screen, 975, 675, 280, hint, 18, mint)
				}
				g.ui.fitLabel(screen, 25, 675, width, fmt.Sprintf("%s · %d xu · revision %d · %s", g.auth.Account.Username, g.preview.s.Coins, g.loaded.Farm.Revision, status), 18, mint)

			}
			g.drawMMOTownShop(screen)
			g.drawMMOTownMarket(screen)
			return true
		}
	}
	screen.Fill(dark)
	g.ui.center(screen, 640, 230, "Đang kiểm tra chế độ online", 31, cream)
	g.ui.center(screen, 640, 292, g.notice, 20, mint)
	if g.commands.retry != nil {
		g.ui.center(screen, 640, 350, "Đang xác minh lệnh cũ · Esc: menu", 20, cream)
	} else if t.mode == "recover_leave" || t.mode == "recover_join" {
		g.ui.center(screen, 640, 350, "Đang tự xác minh chế độ · Esc: menu", 20, cream)
	}
	return true
}

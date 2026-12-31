//go:build !js

package desktop

import (
	"context"
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"math"
	"net/http"
	"time"
)

// Compare a fresh socket pose with the exact loaded revision, not a
// persisted gate position or an interpolated camera preview.
func (g *mmoShell) canJoinTown() bool { return g.canJoinTownPhysical(g.indoorDirection()) }

// Recheck real neutral input both on opening and choosing a channel; a
// previously stopped wire ACK is not proof that the player is no longer
// holding movement after a modal/focus transition.
func (g *mmoShell) canJoinTownPhysical(direction protocol.Direction) bool {
	if direction != protocol.DirectionStop || g.gameplayPolicy(actionTownJoin) != inputAllowed ||
		g.movement.socket == nil || g.auth.AccessToken == "" || g.loaded.Profile.Account != g.auth.Account ||
		g.loaded.Profile.FarmID != g.auth.FarmID || g.loaded.Farm.FarmID != g.auth.FarmID || !g.hasRevision ||
		g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[g.commandOwner()] {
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
		return &mmoTownResult{kind: "list", list: list, err: err}
	})
}
func (g *mmoShell) openTownChooser() {
	if !g.canJoinTown() {
		g.notify(msgTownGate)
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
			return res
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
		return res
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
		g.notify(msgTownLost)
	}
}

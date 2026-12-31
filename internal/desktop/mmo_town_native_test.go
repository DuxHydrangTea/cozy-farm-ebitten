//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOTownProjectionLeavesDurableFarmUntouched(t *testing.T) {
	s := r.New()
	s.Player = r.FarmTownGate().Center()
	pos := r.At(rc.Active().Town.Portal.TownArrival[0], rc.Active().Town.Portal.TownArrival[1]).Center()
	raw, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	f := client.TownFrame{Generation: 42, Self: protocol.TownPeer{PublicActorID: "self", X: pos.X, Y: pos.Y, Facing: protocol.DirectionDown}}
	view, ok := mmoTownProjection(s, f)
	if !ok || !view.InTown() || view.Player != pos || view.TownVisit.FarmReturn != s.Player || s.InTown() {
		t.Fatal("projection invalid")
	}
	after, e := json.Marshal(s)
	if e != nil || !bytes.Equal(raw, after) {
		t.Fatal("durable projection changed")
	}
	f.Self.X = -100
	if _, ok = mmoTownProjection(s, f); ok {
		t.Fatal("invalid town pose")
	}
	if !r.TownPortalReach(r.TownExit().Center()) || r.TownPortalReach(world.Vec{X: -100, Y: 0}) {
		t.Fatal("portal witness")
	}
}
func TestMMOTownTerminalBeforeQueuedAndGeneration(t *testing.T) {
	j := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: "self"}
	frame := client.TownFrame{Generation: 123, Self: protocol.TownPeer{PublicActorID: "self"}, Snapshot: protocol.TownSnapshot{ChannelID: "town-001"}, Received: time.Now()}
	frames := make(chan client.TownFrame, 1)
	terminal := make(chan error, 1)
	frames <- frame
	terminal <- errors.New("closed")
	if _, ok, dead := pullTownFrame(frames, terminal, 123, j); ok || !dead {
		t.Fatal("queued frame overrode terminal")
	}
	frames = make(chan client.TownFrame, 1)
	terminal = make(chan error, 1)
	frames <- frame
	if _, ok, dead := pullTownFrame(frames, terminal, 124, j); ok || dead {
		t.Fatal("stale generation adopted")
	}
	frames <- frame
	if got, ok, dead := pullTownFrame(frames, terminal, 123, j); !ok || dead || got.Generation != 123 {
		t.Fatal("valid frame lost")
	}
	close(frames)
	if _, ok, dead := pullTownFrame(frames, terminal, 123, j); ok || !dead {
		t.Fatal("closed stream accepted")
	}
}
func TestMMOTownFocusNeutralAndConfirmedSelector(t *testing.T) {
	neutral := false
	if d := townInputEdge(protocol.DirectionRight, false, false, &neutral); d != protocol.DirectionStop || !neutral {
		t.Fatal("focus stop")
	}
	if d := townInputEdge(protocol.DirectionRight, true, false, &neutral); d != protocol.DirectionStop || !neutral {
		t.Fatal("stale held focus input")
	}
	if d := townInputEdge(protocol.DirectionStop, true, false, &neutral); d != protocol.DirectionStop || neutral {
		t.Fatal("neutral did not reset")
	}
	if d := townInputEdge(protocol.DirectionRight, true, false, &neutral); d != protocol.DirectionRight {
		t.Fatal("fresh move blocked")
	}
	p := newRiverMMOTown(100, 100, nil)
	if e := p.channelsResponse(protocol.ChannelsResponse{Channels: []protocol.Channel{{ID: "town-001", Online: 2, Capacity: 50}}}); e != nil {
		t.Fatal(e)
	}
	if e := p.channels.ConfirmConnected("town-002"); e != nil {
		t.Fatal(e)
	}
	if p.channels.Current() != "town-002" || p.channels.Channels()[0].Online != 2 || len(p.channels.Channels()) != 1 {
		t.Fatal("invented occupancy")
	}
}

func TestMMOTownPostCheckpointRejectionNeverResumesFarm(t *testing.T) {
	for _, e := range []error{
		&client.Error{Status: 409, Code: "CHANNEL_FULL"},
		&client.Error{Status: 404, Code: "NOT_FOUND"},
		&client.Error{Status: 400, Code: "INVALID_ACTION"},
	} {
		// Even a locally fresh farm socket cannot prove ExitFarmAtPortal did
		// not commit. A fresh town switch is the only recoverable known reject.
		if townJoinCanKeepOld("choose", false, false, true, e) {
			t.Fatal("post-checkpoint failure resumed farm")
		}
		if !townJoinCanKeepOld("town", false, false, true, e) {
			t.Fatal("known town switch rejection lost old room")
		}
		if townJoinCanKeepOld("town", true, false, true, e) || townJoinCanKeepOld("town", false, true, true, e) || townJoinCanKeepOld("town", false, false, false, e) {
			t.Fatal("ambiguous/stale switch restored")
		}
		g := &mmoShell{
			mmoPlayerController: mmoPlayerController{town: mmoTownRuntime{mode: "joining", previous: "choose", target: "town-001", epoch: 7}},
		}
		g.finishTown(&mmoTownResult{kind: "join", target: "town-001", epoch: 7, err: e})
		if g.town.mode != "recover_join" || !g.town.uncertain || !g.townBlocksFarm() {
			t.Fatal("failed join unlocked", g.town.mode)
		}
	}
}
func TestMMOTownStaleFrameWatchdog(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		received time.Time
		valid    bool
	}{
		{now, true}, {now.Add(-time.Second), true}, {now.Add(-time.Second - time.Nanosecond), false}, {now.Add(time.Nanosecond), false}, {time.Time{}, false},
	} {
		if freshTownFrame(now, client.TownFrame{Received: tc.received}) != tc.valid {
			t.Fatal("fresh gate", tc)
		}
	}
}
func TestMMOTownPostJoinSnapshotIdentityAndRevisionFloor(t *testing.T) {
	f := mmoTestSnapshot(t)
	state, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	state.Player = r.FarmTownGate().Center()
	f.Snapshot, e = json.Marshal(state)
	if e != nil {
		t.Fatal(e)
	}
	auth := client.Auth{Account: client.Account{ID: "acct", Username: "farmer"}, FarmID: f.FarmID, AccessToken: "valid-from-Fetch"}
	f.Revision = 6
	loaded := client.Loaded{Profile: client.Profile{Account: auth.Account, FarmID: auth.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: f}
	if !townJoinSnapshotValid(auth, 6, auth, loaded, state) {
		t.Fatal("valid checkpoint rejected")
	}
	if townJoinSnapshotValid(auth, 7, auth, loaded, state) {
		t.Fatal("below retained floor adopted")
	}
	wrong := auth
	wrong.FarmID = "other"
	if townJoinSnapshotValid(auth, 6, wrong, loaded, state) {
		t.Fatal("other farm auth adopted")
	}
	bad := loaded
	bad.Farm.FarmID = "other"
	if townJoinSnapshotValid(auth, 6, auth, bad, state) {
		t.Fatal("other snapshot adopted")
	}
	bad = loaded
	bad.Profile.Account.ID = "other"
	if townJoinSnapshotValid(auth, 6, auth, bad, state) {
		t.Fatal("other profile adopted")
	}
	state.Player = r.StarterPosition().Center()
	if townJoinSnapshotValid(auth, 6, auth, loaded, state) {
		t.Fatal("non-gate checkpoint adopted")
	}
}

func TestMMOTownFailedAttachRetainsObservedRevisionFloor(t *testing.T) {
	f := mmoTestSnapshot(t)
	state, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	state.Player = r.FarmTownGate().Center()
	f.Revision = 9
	auth := client.Auth{Account: client.Account{ID: "acct", Username: "farmer"}, FarmID: f.FarmID, AccessToken: "from-fetch"}
	loaded := client.Loaded{Profile: client.Profile{Account: auth.Account, FarmID: auth.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: f}
	g := &mmoShell{
		mmoSession:          mmoSession{auth: auth},
		mmoPlayerController: mmoPlayerController{town: mmoTownRuntime{mode: "joining", previous: "choose", target: "town-001", epoch: 1, revisionFloor: 6}},
	}
	g.finishTown(&mmoTownResult{kind: "join", target: "town-001", epoch: 1, joined: protocol.JoinResponse{ChannelID: "town-001", PublicActorID: "actor"}, auth: auth, loaded: loaded, state: state, err: client.ErrTransport})
	if g.town.mode != "recover_join" || g.town.revisionFloor != 9 || g.preview != nil {
		t.Fatal("failed attach lost floor or presented state", g.town.mode, g.town.revisionFloor)
	}
}

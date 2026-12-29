//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	fx "cozyfarm.local/golang/internal/testfixture/interior"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Synthetic local WS production client witness. Whole-State projection was
// removed only after the existing atomic stopped socket gate; neither a stale
// persisted position nor a presentation position becomes action authority.
func TestMMOScopeAllocationAuthority(t *testing.T) {
	fx.Activate(t)
	g, m, _ := makeMMOCommandQA(t)
	state := g.preview.s
	door := state.Objects[0].Door().Center()
	wireState := *state
	wireState.Player = door
	if !wireState.NearInteriorEntrance() {
		t.Fatal("authored door fixture")
	}
	profile := client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: "default"}
	farm := mmoTestSnapshot(t)
	farm.ModeCommandsBound = true
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+m.a.AccessToken {
			w.WriteHeader(401)
			return
		}
		switch req.URL.Path {
		case protocol.RouteFarmWS:
			serveMovementWitness(w, req, &wireState, farm.Revision, stop)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	defer close(stop)
	api, err := client.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	g.api = api
	g.loaded = client.Loaded{Profile: profile, Farm: farm}
	g.movement.enabled = true
	socket, err := api.OpenFarmSocket(context.Background(), g.auth)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	g.movement.socket = socket
	pose, ok := socket.LatestPose()
	if !ok {
		t.Fatal("no pose")
	}
	g.acceptFarmPose(pose)
	wait := func(pred func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !pred() {
			if time.Now().After(deadline) {
				t.Fatal("stopped witness timeout")
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(func() bool {
		_, ok := g.plainFarmView()
		return ok
	})
	// Keep three positions different: model persisted stale feet, presented
	// camera feet and actual stopped wire feet. Only the last may be used.
	state.Player = r.FishingSpots()[0].Stance.Center()
	g.movement.lastVisual = state.Player
	if state.NearInteriorEntrance() || state.Player == door {
		t.Fatal("persisted position is not stale")
	}
	before, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	ready := func() bool {
		v, ok := g.plainFarmView()
		if !ok {
			return false
		}
		old := *v.state
		old.Player = v.position
		q, geometry, ok := g.fishingScopeFresh()
		if !ok {
			return false // routine stop may briefly be in-flight
		}
		spot, found := geometry.spot()
		legacy, oldFound := old.FishingSpotAt(mmoFishingFacing(v.facing))
		if q.owner != v.owner || q.farm != socket || q.account != m.a ||
			q.lease.FarmGeneration != v.lease.Generation || q.x != v.position.X || q.y != v.position.Y || q.facing != v.facing ||
			!reflect.DeepEqual(spot, legacy) || found != oldFound || geometry.canIntroduce() ||
			geometry.state != v.state || geometry.feet != v.position {
			t.Fatalf("scope/geometry differs from old stopped projection: %v %v", found, oldFound)
		}
		// Scope can be briefly invalidated by another stop keepalive; only
		// a true entry is required for this legal exact door.
		return g.canEnterMMOIndoor() && old.NearInteriorEntrance()
	}
	wait(ready)
	after, err := json.Marshal(state)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("scope/hint mutated persisted state", err)
	}

	denied := func(name string, change func(), restore func()) {
		t.Helper()
		change()
		_, _, ok := g.fishingScopeFresh()
		if ok || g.canEnterMMOIndoor() {
			t.Fatal("blocked gate accepted", name)
		}
		restore()
		wait(ready)
	}
	owner := g.commandOwner()
	denied("owner", func() { g.loaded.Profile.Account.ID = "other" }, func() { g.loaded.Profile.Account = profile.Account })
	denied("auth", func() { g.auth.AccessToken = "" }, func() { g.auth = m.a })
	denied("revision", func() { g.lastRevision++ }, func() { g.lastRevision-- })
	denied("floor", func() { g.acknowledgedFloor = map[mmoCommandOwner]int64{owner: farm.Revision + 1} }, func() { g.acknowledgedFloor = nil })
	denied("mode", func() { g.loaded.Farm.ModeCommandsBound = false }, func() { g.loaded.Farm.ModeCommandsBound = true })
	denied("town", func() { g.town.mode = "town" }, func() { g.town.mode = "" })
	denied("indoor", func() { g.indoor.mode = "entering" }, func() { g.indoor.mode = "" })
	denied("focus", func() { g.inputFocusBlocked = true }, func() { g.inputFocusBlocked = false })
	denied("lease", func() { g.movement.pose.Generation++ }, func() { g.movement.pose.Generation-- })

	// Local movement invalidates a stopped witness immediately, before a
	// server frame can change. A matching preview position still cannot help.
	state.Player = door
	if !socket.SetDirection(protocol.DirectionDown) {
		t.Fatal("movement intent unavailable")
	}
	_, _, ok = g.fishingScopeFresh()
	if ok || g.canEnterMMOIndoor() {
		t.Fatal("desired movement accepted")
	}
}

// Town still uses its detached scene projection and original rod-introduction
// gate; farm geometry never gains access to a town-only introduction.
func TestMMOScopeAllocationGeometryTown(t *testing.T) {
	state := r.New()
	spot := r.FishingSpots()[1]
	feet := spot.Stance.Center()
	frame := client.TownFrame{Self: protocol.TownPeer{PublicActorID: "qa", X: feet.X, Y: feet.Y}}
	original := state.Player
	cp, ok := mmoTownProjection(state, frame)
	if !ok {
		t.Fatal("town geometry fixture")
	}
	g := mmoFishingGeometry{state: cp, feet: feet, town: true, facing: spot.Facing}
	want, old := cp.FishingSpotAt(spot.Facing)
	got, found := g.spot()
	if !found || !old || !reflect.DeepEqual(got, want) ||
		g.canIntroduce() != cp.FishingCanIntroduce(r.FishingInput{Facing: spot.Facing}) ||
		state.Player != original || state.InTown() {
		t.Fatal("town geometry changed")
	}
	farm := mmoFishingGeometry{state: state, feet: world.Vec{X: feet.X, Y: feet.Y}, facing: spot.Facing}
	if farm.canIntroduce() {
		t.Fatal("farm geometry introduced town rod")
	}
}

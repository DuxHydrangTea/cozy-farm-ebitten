package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func privateFishingGate(t *testing.T) (Farm, world.Vec, TownCommandPose) {
	t.Helper()
	s := decoded(t, fresh(t))
	s.Player = r.FarmTownGate().Center()
	s.Player.X++ // deliberately preserve exact actual gate, not preferred return
	if !s.NearTravel() {
		t.Fatal("private gate")
	}
	f := fieldSnapshot(t, s)
	p := TownCommandPose{Position: r.At(32, 119).Center(), Facing: protocol.DirectionUp}
	w := decoded(t, f)
	restore, e := projectTown(w, p)
	if e != nil {
		t.Fatal(e)
	}
	if spot, ok := w.FishingSpotAt(r.FishNorth); !ok || spot.ID != r.FishingTownPond {
		t.Fatal("authored pond unavailable", spot)
	}
	if e = restore(); e != nil || w.Player != s.Player || w.TownVisit != nil {
		t.Fatal("fixture restore", e)
	}
	return f, s.Player, p
}

func assertPrivateFishingSnapshot(t *testing.T, f Farm, gate world.Vec) *r.State {
	t.Helper()
	s := decoded(t, f)
	if s.InTown() || s.TownVisit != nil || s.InInterior() || s.Player != gate || !s.NearTravel() {
		t.Fatal("town projection leaked into durable state")
	}
	return s
}
func otherFishingFields(t *testing.T, f Farm) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(f.Data, &fields); e != nil {
		t.Fatal(e)
	}
	delete(fields, "fishing")
	return fields
}

func TestTownFishingProjectionStartLandClaimAndPrivateTick(t *testing.T) {
	ctx := context.Background()
	f, gate, pose := privateFishingGate(t)
	raw := bytes.Clone(f.Data)
	intro, receipt, e := StageFishingTownIntroduce(ctx, f, epoch, pose, FishingIntent{Action: FishingIntroduce, Confirm: true})
	if e != nil || !receipt.Rod {
		t.Fatal(receipt, e)
	}
	rod := assertPrivateFishingSnapshot(t, intro, gate)
	if rod.Fishing == nil || rod.Fishing.Seed == 0 || rod.Fishing.Progress.CastSerial != 0 {
		t.Fatal("rod not durable")
	}
	if !reflect.DeepEqual(otherFishingFields(t, f), otherFishingFields(t, intro)) || !bytes.Equal(raw, f.Data) {
		t.Fatal("intro changed unrelated farm")
	}
	// Start just before the next economy minute so the actual fishing tick
	// must settle a minute while temporarily projected into the town.
	startAt := epoch.Add(59 * time.Second)
	start, a, e := StageFishingTownStart(ctx, intro, startAt, pose, r.FishingEasy, 21, 5)
	if e != nil {
		t.Fatal(e)
	}
	s := assertPrivateFishingSnapshot(t, start, gate)
	if s.Fishing.Progress.CastSerial != 1 || s.Fishing.Progress.Pending != nil {
		t.Fatal("start serial or pending")
	}
	if a.state == nil || !a.state.InTown() || a.state.Player != pose.Position {
		t.Fatal("live attempt must remain town-bound")
	}
	runtimeState := a.state
	if e = a.Activate(6, intro); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong start snapshot", e)
	}
	if e = a.Activate(7, start); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong start revision", e)
	}
	if e = a.Activate(6, start); e != nil {
		t.Fatal(e)
	}
	if !a.Input(21, 1, false) || a.Input(20, 2, true) || a.Input(21, 1, true) {
		t.Fatal("input lease/sequence")
	}
	v, _ := a.View()
	for i := 1; i <= int(v.Deadline); i++ {
		p, e := a.Tick(ctx, startAt.Add(time.Duration(i)*time.Second/60))
		if e != nil || p != nil {
			t.Fatal("early land or tick", i, e)
		}
		if a.state != runtimeState || !a.state.InTown() || a.state.Player != pose.Position {
			t.Fatal("live binding replaced or misplaced")
		}
	}
	v, ok := a.View()
	if !ok || v.Phase != r.FishingBite {
		t.Fatal("no bite", v)
	}
	if !a.Input(21, 2, true) {
		t.Fatal("hook")
	}
	landed, e := a.Tick(ctx, startAt.Add(time.Duration(v.Tick+1)*time.Second/60))
	if e != nil || landed == nil {
		t.Fatal("land", e)
	}
	land := assertPrivateFishingSnapshot(t, *landed, gate)
	if land.Fishing.Progress.Pending == nil || land.Fishing.Progress.Pending.Quantity != 1 || land.Minutes <= s.Minutes {
		t.Fatal("pending or private minute advancement missing")
	}
	expected, e := Sync(ctx, start, landed.LastSimulatedAt)
	if e != nil || !reflect.DeepEqual(otherFishingFields(t, expected.Farm), otherFishingFields(t, *landed)) {
		t.Fatal("town tick changed private farm catch-up relative to ordinary sync", e)
	}
	if _, ok = a.View(); ok {
		t.Fatal("precommit pending visible")
	}
	if _, e = a.ConfirmLand(7, start); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong land bytes", e)
	}
	if _, e = a.ConfirmLand(8, *landed); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong land revision", e)
	}
	catch, e := a.ConfirmLand(7, *landed)
	if e != nil || catch.CastID != 1 || catch.Quantity != 1 || catch.Spot != r.FishingTownPond {
		t.Fatal(catch, e)
	}
	item, ok := r.FishingItemForSpecies(catch.Species)
	if !ok || land.BagQty(item) != 0 {
		t.Fatal("preclaim bag changed")
	}
	// Even with the exact durable pending catch, an old saved TownVisit
	// must not be accepted on the generic claim/release paths.
	rogue := decoded(t, *landed)
	if !rogue.TryTravel() {
		t.Fatal("old pending town fixture")
	}
	rogue.Player = pose.Position
	rogueSnapshot := fieldSnapshot(t, rogue)
	for _, intent := range []FishingIntent{{Action: FishingClaim, CastID: catch.CastID}, {Action: FishingRelease, CastID: catch.CastID, Confirm: true}} {
		if candidate, _, e := StageFishingAction(ctx, rogueSnapshot, rogueSnapshot.LastSimulatedAt, r.FishNorth, intent); !errors.Is(e, ErrInvalidAction) || candidate.Data != nil {
			t.Fatal("generic pending town accepted", e)
		}
	}
	// Native River policy: already-landed pending can be claimed from the
	// durable private farm, without requiring current proximity to its pond.
	next, out, e := StageFishingAction(ctx, *landed, landed.LastSimulatedAt, r.FishNorth, FishingIntent{Action: FishingClaim, CastID: catch.CastID})
	if e != nil || out.Quantity != 1 || out.ItemID == nil || *out.ItemID != int(item) {
		t.Fatal(out, e)
	}
	after := assertPrivateFishingSnapshot(t, next, gate)
	if after.BagQty(item) != 1 || after.Coins != land.Coins || after.Fishing.Progress.Pending != nil {
		t.Fatal("claim conservation")
	}
	if _, _, e = StageFishingAction(ctx, next, next.LastSimulatedAt, r.FishNorth, FishingIntent{Action: FishingClaim, CastID: catch.CastID}); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("duplicate claim", e)
	}
	release, out, e := StageFishingAction(ctx, *landed, landed.LastSimulatedAt, r.FishNorth, FishingIntent{Action: FishingRelease, CastID: catch.CastID, Confirm: true})
	if e != nil || !out.Released || assertPrivateFishingSnapshot(t, release, gate).BagQty(item) != 0 {
		t.Fatal("release", e)
	}
}
func TestTownFishingProjectionRejectCancelReconnect(t *testing.T) {
	ctx := context.Background()
	f, gate, pose := privateFishingGate(t)
	intent := FishingIntent{Action: FishingIntroduce, Confirm: true}
	badPoses := []TownCommandPose{
		{Position: pose.Position, Facing: protocol.DirectionDown},
		{Position: pose.Position, Facing: protocol.DirectionStop},
		{Position: world.Vec{X: math.NaN()}, Facing: protocol.DirectionUp},
		{Position: r.At(31, 119).Center(), Facing: protocol.DirectionUp}, // water
		{Position: r.TownExit().Center(), Facing: protocol.DirectionUp},  // wrong authored stance
	}
	for _, bad := range badPoses {
		if out, _, e := StageFishingTownIntroduce(ctx, f, epoch, bad, intent); !errors.Is(e, ErrInvalidAction) || out.Data != nil {
			t.Fatal("invalid intro accepted", e)
		}
	}
	if out, _, e := StageFishingTownIntroduce(ctx, fresh(t), epoch, pose, intent); !errors.Is(e, ErrInvalidAction) || out.Data != nil {
		t.Fatal("remote intro without gate", e)
	}
	rod, _, e := StageFishingTownIntroduce(ctx, f, epoch, pose, intent)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range badPoses {
		if out, a, e := StageFishingTownStart(ctx, rod, epoch, bad, r.FishingEasy, 1, 1); !errors.Is(e, ErrInvalidAction) || out.Data != nil || a != nil {
			t.Fatal("invalid cast accepted", e)
		}
	}
	start, a, e := StageFishingTownStart(ctx, rod, epoch, pose, r.FishingEasy, 1, 1)
	if e != nil || a.Activate(2, start) != nil {
		t.Fatal(e)
	}
	a.Cancel()
	if a.Input(1, 1, true) {
		t.Fatal("canceled runtime accepted input")
	}
	if s := assertPrivateFishingSnapshot(t, start, gate); s.Fishing.Progress.CastSerial != 1 || s.Fishing.Progress.Pending != nil {
		t.Fatal("cancel lost consumed serial")
	}
	next, b, e := StageFishingTownStart(ctx, start, epoch, pose, r.FishingEasy, 2, 2)
	if e != nil || b.Activate(3, next) != nil {
		t.Fatal(e)
	}
	if assertPrivateFishingSnapshot(t, next, gate).Fishing.Progress.CastSerial != 2 {
		t.Fatal("reconnect reused serial")
	}
	if _, e = b.Tick(ctx, epoch.Add(-time.Second)); !errors.Is(e, ErrClockBackwards) {
		t.Fatal("backward time accepted", e)
	}
	if b.Input(2, 1, true) {
		t.Fatal("rollback retained live generation")
	}
	// Corrupt a live transient position; restoration refuses it before an
	// economy tick can encode it or silently move the private farm.
	next, c, e := StageFishingTownStart(ctx, next, epoch, pose, r.FishingEasy, 3, 3)
	if e != nil || c.Activate(4, next) != nil {
		t.Fatal(e)
	}
	c.state.Player.X++
	if candidate, e := c.Tick(ctx, epoch); !errors.Is(e, ErrInvalidAction) || candidate != nil {
		t.Fatal("misplaced runtime was not canceled", e)
	}
	if c.Input(3, 1, true) {
		t.Fatal("invalid projection retained generation")
	}
}

func TestFishingGenericPathsRejectPersistedTownAndKeepFarmCast(t *testing.T) {
	ctx := context.Background()
	private, _, pose := privateFishingGate(t)
	town := decoded(t, private)
	if !town.TryTravel() {
		t.Fatal("old town fixture")
	}
	town.Player = pose.Position
	old := fieldSnapshot(t, town)
	if next, _, e := StageFishingAction(ctx, old, epoch, r.FishNorth, FishingIntent{Action: FishingIntroduce, Confirm: true}); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
		t.Fatal("generic persisted town intro accepted", e)
	}
	rod, _, e := StageFishingTownIntroduce(ctx, private, epoch, pose, FishingIntent{Action: FishingIntroduce, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	town = decoded(t, rod)
	if !town.TryTravel() {
		t.Fatal("old rod town fixture")
	}
	town.Player = pose.Position
	old = fieldSnapshot(t, town)
	if next, a, e := StageFishingStart(ctx, old, epoch, r.FishNorth, r.FishingEasy, 1, 1); !errors.Is(e, ErrInvalidAction) || next.Data != nil || a != nil {
		t.Fatal("generic persisted town cast accepted", e)
	}
	if next, _, e := StageFishingAction(ctx, old, epoch, r.FishNorth, FishingIntent{Action: FishingClaim, CastID: 1}); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
		t.Fatal("generic persisted town claim accepted", e)
	}
	if next, _, e := StageFishingAction(ctx, old, epoch, r.FishNorth, FishingIntent{Action: FishingRelease, CastID: 1, Confirm: true}); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
		t.Fatal("generic persisted town release accepted", e)
	}
	s := decoded(t, rod)
	s.Player = r.At(94, 145).Center() // actual authored farm-side pier
	spot, ok := s.FishingSpotAt(r.FishNorth)
	if !ok || spot.ID != r.FishingLakePier {
		t.Fatal("farm pier fixture invalid", spot)
	}
	farm := fieldSnapshot(t, s)
	start, a, e := StageFishingStart(ctx, farm, epoch, r.FishNorth, r.FishingEasy, 4, 1)
	if e != nil || a.Activate(2, start) != nil {
		t.Fatal("farm cast broke", e)
	}
	committed := decoded(t, start)
	if committed.TownVisit != nil || committed.Player != s.Player || committed.Fishing.Progress.CastSerial != 1 {
		t.Fatal("farm cast changed scene")
	}
	a.Cancel()
}

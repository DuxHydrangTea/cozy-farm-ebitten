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
	fx "cozyfarm.local/golang/internal/testfixture/interior"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func actualIndoorEntry(t *testing.T) (Farm, IndoorEntry, world.Vec) {
	t.Helper()
	// Ensure the real shipped authored room is active; helper opens only a
	// separate disposable native fixture to verify the asset registry.
	_, room := fixtureInterior(t)
	f := fresh(t)
	s := decoded(t, f)
	center := s.Objects[0].Door().Center()
	exterior := world.Vec{X: center.X + 1.25, Y: center.Y}
	s.Player = exterior
	if !s.NearInteriorEntrance() || exterior == center {
		t.Fatal("actual fractional house doorstep fixture unavailable")
	}
	entered, err := StageIndoorEnter(context.Background(), f, epoch, exterior)
	if err != nil || !entered.Anchor.Ready() || entered.Anchor.Exterior() != exterior || entered.Anchor.Geometry().RoomID() != room.ID {
		t.Fatal("entry", err)
	}
	return f, entered, exterior
}
func assertExterior(t *testing.T, f Farm, exterior world.Vec) *r.State {
	t.Helper()
	s := decoded(t, f)
	if s.Player != exterior || s.InTown() || s.TownVisit != nil || s.InInterior() || s.Interior == nil || s.Interior.Visit != nil || s.Version != SchemaVersion || !s.NearInteriorEntrance() || s.Routes() != "" {
		t.Fatal("private durable checkpoint leaked/replaced temporary visit")
	}
	return s
}

func TestIndoorEntryActualDoorStarterAndExitNoDurableVisit(t *testing.T) {
	ctx := context.Background()
	original, entry, exterior := actualIndoorEntry(t)
	originalData := bytes.Clone(original.Data)
	originalState := decoded(t, original)
	room := r.ActiveInteriorRoom()
	s := assertExterior(t, entry.Farm, exterior)
	if s.Coins != originalState.Coins || s.Economy.TransactionSeq != originalState.Economy.TransactionSeq || s.Minutes != originalState.Minutes || !entry.Farm.LastSimulatedAt.Equal(original.LastSimulatedAt) || len(s.InteriorPlacements()) != len(room.Starter) || s.Interior.NextPlacementID != uint64(len(room.Starter)) {
		t.Fatal("first indoor entry changed economy/time or starter layout")
	}
	for i, starter := range room.Starter {
		p := s.InteriorPlacements()[i]
		if p.ID != uint64(i+1) || p.Decor != starter.Decor || p.X != starter.At[0] || p.Y != starter.At[1] {
			t.Fatal("starter data differs from native authored room")
		}
	}
	anchor, err := LoadIndoorAnchor(entry.Farm)
	if err != nil || !anchor.SameCheckpoint(entry.Anchor) {
		t.Fatal("committed anchor reload mismatch", err)
	}
	// No duplicate starter furniture or IDs on re-entry.
	repeat, err := StageIndoorEnter(ctx, entry.Farm, epoch, exterior)
	if err != nil || !repeat.Anchor.SameCheckpoint(anchor) || !reflect.DeepEqual(assertExterior(t, repeat.Farm, exterior).Interior, s.Interior) {
		t.Fatal("re-entry altered layout", err)
	}
	spawn := anchor.Geometry().Spawn()
	if spawn != (world.Vec{X: float64(room.Door[0]), Y: float64(room.Door[1])}) || !anchor.Geometry().NearExit(spawn) {
		t.Fatal("actor spawn differs from actual native door")
	}
	pose := IndoorCommandPose{Exterior: exterior, Position: spawn, Facing: protocol.DirectionDown}
	durableBefore := bytes.Clone(entry.Farm.Data)
	back, err := VerifyIndoorExit(ctx, entry.Farm, pose)
	if err != nil || back != exterior || !bytes.Equal(durableBefore, entry.Farm.Data) {
		t.Fatal("exit did not recover precise unmodified private doorway", err)
	}
	// A valid interior point away from actual exit cannot be used to leave.
	away := indoorAway(t, anchor.Geometry())
	pose.Position = away
	if _, err = VerifyIndoorExit(ctx, entry.Farm, pose); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("remote interior exit accepted", err)
	}
	pose.Position = spawn
	pose.Exterior = originalState.Player
	if _, err = VerifyIndoorExit(ctx, entry.Farm, pose); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("forged exterior return accepted", err)
	}
	if !bytes.Equal(originalData, original.Data) || !bytes.Equal(durableBefore, entry.Farm.Data) {
		t.Fatal("entry/exit mutated input snapshot")
	}
}
func indoorAway(t *testing.T, g *r.IndoorGeometry) world.Vec {
	t.Helper()
	for y := 48; y < 120; y += 4 {
		for x := 16; x < 176; x += 4 {
			p := world.Vec{X: float64(x), Y: float64(y)}
			if g.RoutesFrom(p) && !g.NearExit(p) {
				return p
			}
		}
	}
	t.Fatal("actual room has no reachable non-door point")
	return world.Vec{}
}

func TestIndoorEntryRejectsRemoteTownLegacyVisitClockAndBadFeet(t *testing.T) {
	ctx := context.Background()
	f, entry, exterior := actualIndoorEntry(t)
	s := decoded(t, f)
	if _, err := LoadIndoorAnchor(f); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("uninitialized farmhouse anchor accepted", err)
	}
	for _, p := range []world.Vec{s.Player, s.Objects[0].Door().Add(1, 0).Center(), {X: math.NaN(), Y: 0}, {X: math.Inf(1), Y: 0}} {
		s.Player = p
		if s.NearInteriorEntrance() {
			continue
		}
		if _, err := StageIndoorEnter(ctx, f, epoch, p); !errors.Is(err, ErrInvalidAction) {
			t.Fatal("invalid doorstep accepted", p, err)
		}
	}
	s = decoded(t, f)
	goTownFixture(t, s)
	if _, err := StageIndoorEnter(ctx, fieldSnapshot(t, s), epoch, exterior); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("native TownVisit treated as indoor room", err)
	}
	legacy, _ := fixtureInterior(t)
	lf := fieldSnapshot(t, legacy)
	if _, err := StageIndoorEnter(ctx, lf, epoch, exterior); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("persisted native InteriorVisit used as MMO entry", err)
	}
	if _, err := LoadIndoorAnchor(lf); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("persisted visit converted into a server lease", err)
	}
	if _, err := StageIndoorEnter(ctx, f, epoch.Add(-time.Minute), exterior); !errors.Is(err, ErrClockBackwards) {
		t.Fatal("backward clock accepted", err)
	}
	if _, err := StageIndoorEnter(ctx, f, epoch.Add((MaxSyncMinutes+1)*time.Minute), exterior); !errors.Is(err, ErrCatchupRequired) {
		t.Fatal("unbounded entry catchup", err)
	}
	later, err := StageIndoorEnter(ctx, entry.Farm, epoch.Add(time.Minute), exterior)
	if err != nil || !later.Farm.LastSimulatedAt.Equal(epoch.Add(time.Minute)) {
		t.Fatal("private farm catchup before entry", err)
	}
	assertExterior(t, later.Farm, exterior)
}

func indoorAction(t *testing.T, f Farm, pose IndoorCommandPose, revision int64, kind string, payload any) (Farm, Result) {
	t.Helper()
	p, err := PrepareCommand(context.Background(), epoch, revision, Command{Type: kind, Payload: json.RawMessage(buildJSON(t, payload))})
	if err != nil {
		t.Fatal(err)
	}
	next, raw, err := p.MutateInteriorAt(f, pose)
	if err != nil {
		t.Fatal(kind, err)
	}
	var out Result
	if err = json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	assertExterior(t, next, pose.Exterior)
	return next, out
}
func rejectIndoor(t *testing.T, f Farm, pose IndoorCommandPose, kind string, payload any) {
	t.Helper()
	old := bytes.Clone(f.Data)
	p, err := PrepareCommand(context.Background(), epoch, 0, Command{Type: kind, Payload: json.RawMessage(buildJSON(t, payload))})
	if err == nil {
		next, raw, e := p.MutateInteriorAt(f, pose)
		if e == nil || len(next.Data) != 0 || raw != nil {
			t.Fatal("invalid indoor command accepted or candidate leaked", kind, e)
		}
	}
	if !bytes.Equal(old, f.Data) {
		t.Fatal("invalid indoor command changed input")
	}
}

func TestIndoorFurnitureAllFourNativeCommandsGeometryAndHash(t *testing.T) {
	_, entry, exterior := actualIndoorEntry(t)
	f := entry.Farm
	pose := IndoorCommandPose{Exterior: exterior, Position: entry.Anchor.Geometry().Spawn(), Facing: protocol.DirectionUp}
	state := assertExterior(t, f, exterior)
	oldCoins, oldStock, oldCount, oldID := state.Coins, state.InteriorStock("interior.chair"), len(state.InteriorPlacements()), state.Interior.NextPlacementID
	chair, ok := r.ActiveInteriorRoom().Find("interior.chair")
	if !ok {
		t.Fatal("actual chair absent")
	}
	buy := protocol.FurnitureBuyPayload{Decor: chair.ID}
	prep, err := PrepareCommand(context.Background(), epoch, 0, Command{Type: "furniture_buy", Payload: json.RawMessage(`{"decor":"interior.chair"}`)})
	if err != nil {
		t.Fatal(err)
	}
	same, err := PrepareCommand(context.Background(), epoch.Add(time.Minute), 0, Command{Type: "furniture_buy", Payload: json.RawMessage(`{ "decor" : "interior.chair" }`)})
	if err != nil || same.Hash != prep.Hash {
		t.Fatal("canonical fingerprint changed with observation/whitespace")
	}
	if _, _, err = prep.Mutate(f); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("durable private farm allowed direct furniture", err)
	}
	if _, _, err = prep.MutateAt(f, exterior); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("farm pose used as indoor mode", err)
	}
	if _, _, err = prep.MutateTownAt(f, TownCommandPose{Position: pose.Position, Facing: pose.Facing}); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("town pose used as indoor mode", err)
	}
	bad := pose
	bad.Exterior.X += .25
	rejectIndoor(t, f, bad, "furniture_buy", buy)
	bad = pose
	bad.Position.X = math.Inf(1)
	rejectIndoor(t, f, bad, "furniture_buy", buy)
	bad = pose
	bad.Position = world.Vec{X: 0, Y: 0}
	rejectIndoor(t, f, bad, "furniture_buy", buy)
	bad = pose
	bad.Facing = protocol.DirectionStop
	rejectIndoor(t, f, bad, "furniture_buy", buy)
	rejectIndoor(t, f, pose, "resident_pin", protocol.ResidentPinPayload{OfferID: "x", Pinned: true})
	rejectIndoor(t, f, pose, "kitchen_collect", protocol.KitchenCollectPayload{JobID: 1})
	rejectIndoor(t, f, pose, "furniture_buy", protocol.FurnitureBuyPayload{Decor: "town.fake-room-chair"})

	f, bought := indoorAction(t, f, pose, 0, "furniture_buy", buy)
	state = assertExterior(t, f, exterior)
	if bought.Furniture == nil || bought.Furniture.CoinDelta != -state.CoinScale(chair.Price) || bought.Furniture.StockDelta != 1 || state.Coins != oldCoins-state.CoinScale(chair.Price) || state.InteriorStock(chair.ID) != oldStock+1 || state.Interior.NextPlacementID != oldID || len(state.InteriorPlacements()) != oldCount {
		t.Fatal("native furniture purchase mismatch")
	}
	// Choose a legal authored chair spot that is currently reachable by feet.
	anchor, err := LoadIndoorAnchor(f)
	if err != nil {
		t.Fatal(err)
	}
	disposable := decoded(t, f)
	if _, err = projectIndoor(disposable, pose); err != nil {
		t.Fatal(err)
	}
	var x, y int
	found := false
	for yy := 48; yy < 144 && !found; yy += chair.Step {
		for xx := 16; xx < 176; xx += chair.Step {
			v := world.Vec{X: float64(xx), Y: float64(yy)}
			if !anchor.Geometry().RoutesFrom(v) || anchor.Geometry().NearExit(v) {
				continue
			}
			req := r.InteriorRequest{Operation: r.InteriorPlace, Decor: chair.ID, X: xx, Y: yy}
			if ticket, e := disposable.PreviewInterior(req); e == nil {
				ticket.Cancel()
				x, y = xx, yy
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no native legal chair position with reachable current feet")
	}
	place := protocol.FurniturePlacePayload{Decor: chair.ID, X: x, Y: y}
	occupied := pose
	occupied.Position = world.Vec{X: float64(x), Y: float64(y)}
	rejectIndoor(t, f, occupied, "furniture_place", place)                                                                                         // native player route/solid check
	rejectIndoor(t, f, pose, "furniture_place", protocol.FurniturePlacePayload{Decor: chair.ID, X: int(pose.Position.X), Y: int(pose.Position.Y)}) // door clearance
	f, placed := indoorAction(t, f, pose, 1, "furniture_place", place)
	state = assertExterior(t, f, exterior)
	ref := *placed.Furniture.Placement
	afterPlace, err := LoadIndoorAnchor(f)
	if err != nil || ref.PlacementID != oldID+1 || state.InteriorStock(chair.ID) != oldStock || len(state.InteriorPlacements()) != oldCount+1 || afterPlace.Geometry().Fits(occupied.Position) || !anchor.Geometry().Fits(occupied.Position) || anchor.Geometry().SameLayout(afterPlace.Geometry()) {
		t.Fatal("placement geometry not rebuilt or prior view mutated", err)
	}
	rejectIndoor(t, f, occupied, "furniture_buy", buy) // now standing inside solid chair is not a valid actor pose
	disposable = decoded(t, f)
	if _, err = projectIndoor(disposable, pose); err != nil {
		t.Fatal(err)
	}
	nx, ny := legalFurniture(t, disposable, chair, r.InteriorMove, ref.PlacementID, [2]int{x, y})
	move := protocol.FurnitureMovePayload{Target: ref, To: protocol.FurnitureDestination{X: nx, Y: ny}}
	wrong := move
	wrong.Target.X++
	rejectIndoor(t, f, pose, "furniture_move", wrong)
	f, moved := indoorAction(t, f, pose, 2, "furniture_move", move)
	state = assertExterior(t, f, exterior)
	m := *moved.Furniture.Placement
	if m.PlacementID != ref.PlacementID || m.X != nx || m.Y != ny || state.InteriorStock(chair.ID) != oldStock || state.Interior.NextPlacementID != oldID+1 || moved.Furniture.CoinDelta != 0 {
		t.Fatal("move changed identity/stock")
	}
	rejectIndoor(t, f, pose, "furniture_move", move)
	rejectIndoor(t, f, pose, "furniture_reclaim", protocol.FurnitureReclaimPayload{Target: m, Confirm: false})
	f, reclaimed := indoorAction(t, f, pose, 3, "furniture_reclaim", protocol.FurnitureReclaimPayload{Target: m, Confirm: true})
	state = assertExterior(t, f, exterior)
	if reclaimed.Furniture.StockDelta != 1 || reclaimed.Furniture.CoinDelta != 0 || len(state.InteriorPlacements()) != oldCount || state.InteriorStock(chair.ID) != oldStock+1 || state.Interior.NextPlacementID != oldID+1 || state.Coins != oldCoins-state.CoinScale(chair.Price) {
		t.Fatal("reclaim created refund or reused id")
	}
	rejectIndoor(t, f, pose, "furniture_reclaim", protocol.FurnitureReclaimPayload{Target: m, Confirm: true})
}

// Frozen indoor geometry is private and uses a conservative diagonal sweep; native furniture sweep
// prevents long segments through solid feet even if endpoints are clear.
func TestIndoorNavigatorNativeSweepBoundariesAndDiagonal(t *testing.T) {
	_, entry, _ := actualIndoorEntry(t)
	g := entry.Anchor.Geometry()
	door := g.Spawn()
	if !g.Fits(door) || !g.SweepClear(door, door.Add(world.Vec{X: 4, Y: 4})) || g.SweepClear(door, world.Vec{X: door.X, Y: 200}) || g.SweepClear(door, world.Vec{X: math.NaN(), Y: door.Y}) {
		t.Fatal("unsafe indoor sweep")
	}
	// Find a real starter furnishing crossing with clear endpoints.
	s := decoded(t, entry.Farm)
	found, foundDiagonal := false, false
	for _, placement := range s.InteriorPlacements() {
		foot, ok := r.InteriorPlacementFoot(placement)
		if !ok {
			t.Fatal("authored starter foot missing")
		}
		for yy := foot.Min.Y - 8; yy <= foot.Max.Y+8 && !(found && foundDiagonal); yy++ {
			for xx := foot.Min.X - 16; xx < foot.Min.X && !(found && foundDiagonal); xx++ {
				a := world.Vec{X: float64(xx), Y: float64(yy)}
				b := world.Vec{X: float64(foot.Max.X + 16), Y: float64(yy)}
				for _, dy := range []float64{-4, 4} {
					diagonal := b.Add(world.Vec{Y: dy})
					if g.Fits(a) && g.Fits(diagonal) && !g.SweepClear(a, diagonal) {
						foundDiagonal = true
					}
				}
				if g.Fits(a) && g.Fits(b) && !g.SweepClear(a, b) {
					found = true
				}
			}
		}
	}
	if !found || !foundDiagonal {
		t.Fatal("no real cardinal/diagonal furniture crossing witness")
	}
}

// The native fixture defines a valid alternate room for offline tests,
// which must not accidentally become an admitted MMO room.
func TestIndoorUnknownRoomAndRegistryChangeFailClosed(t *testing.T) {
	_, entry, _ := actualIndoorEntry(t)
	fx.Activate(t)
	if room := r.ActiveInteriorRoom(); room == nil || room.ID == r.MMOIndoorRoomID {
		t.Fatal("alternate room fixture missing")
	}
	if entry.Anchor.Ready() {
		t.Fatal("old geometry survived registry change")
	}
	f := fresh(t)
	st := decoded(t, f)
	door := st.Objects[0].Door().Center()
	if _, err := StageIndoorEnter(context.Background(), f, epoch, door); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("unknown authored room admitted", err)
	}
	// Native offline room still functions, but the MMO projection refuses it.
	st.Player = door
	if !st.EnterInterior() {
		t.Fatal("offline fixture stopped working")
	}
	if _, err := st.NewIndoorGeometry(); err == nil {
		t.Fatal("unknown native room geometry exposed to MMO")
	}
}

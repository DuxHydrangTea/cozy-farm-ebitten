package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestCommandLocationExhaustive(t *testing.T) {
	got := map[CommandLocation]int{}
	for kind := range commandRegistry {
		loc := LocationsForCommand(kind)
		if loc == LocationUnsupported {
			t.Fatalf("unclassified %s", kind)
		}
		got[loc]++
	}
	if len(commandRegistry) != 74 || got[LocationFarm] != 45 || got[LocationTown] != 22 || got[LocationJournal] != 3 || got[LocationInterior] != 4 {
		t.Fatalf("command policy changed: registry=%d location=%v", len(commandRegistry), got)
	}
	for kind, want := range map[protocol.CommandType]CommandLocation{
		protocol.CommandSow: LocationFarm, protocol.CommandLocalOrder: LocationFarm,
		protocol.CommandTownTrade: LocationTown, protocol.CommandTreeBuy: LocationTown, protocol.CommandKitchenStart: LocationTown, protocol.CommandKitchenCollect: LocationTown,
		protocol.CommandResidentStory: LocationJournal, protocol.CommandResidentPin: LocationJournal, protocol.CommandCollectionClaim: LocationJournal,
		protocol.CommandFurnitureBuy: LocationInterior, protocol.CommandFurniturePlace: LocationInterior, protocol.CommandFurnitureMove: LocationInterior, protocol.CommandFurnitureReclaim: LocationInterior,
		"fishing_start": LocationUnsupported, "unknown": LocationUnsupported,
	} {
		if LocationsForCommand(kind) != want {
			t.Fatalf("%s policy", kind)
		}
	}
}
func bridgePrepared(t *testing.T, kind, payload string, at time.Time) PreparedCommand {
	t.Helper()
	p, e := PrepareCommand(context.Background(), at, 0, Command{kind, json.RawMessage(payload)})
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func bridgeAction(t *testing.T, f Farm, p PreparedCommand, pose world.Vec) (Farm, Result) {
	t.Helper()
	original := bytes.Clone(f.Data)
	before := decoded(t, f)
	next, raw, e := p.MutateTownAt(f, TownCommandPose{pose, protocol.DirectionUp})
	if e != nil {
		t.Fatal(e)
	}
	var res Result
	if e = json.Unmarshal(raw, &res); e != nil {
		t.Fatal(e)
	}
	after := decoded(t, next)
	if after.Player != before.Player || after.TownVisit != nil || after.InInterior() || !after.NearTravel() || after.Version != before.Version || !bytes.Equal(original, f.Data) {
		t.Fatal("private gate/projection leaked")
	}
	return next, res
}
func bridgeReject(t *testing.T, f Farm, p PreparedCommand, pose TownCommandPose) {
	t.Helper()
	old := bytes.Clone(f.Data)
	next, raw, e := p.MutateTownAt(f, pose)
	if e == nil || next.Data != nil || raw != nil || !bytes.Equal(old, f.Data) {
		t.Fatal("invalid projection committed", e)
	}
}
func TestTownProjectionRealTradeGardenForgeResident(t *testing.T) {
	s := decoded(t, fresh(t))
	s.Player = r.FarmTownGate().Center()
	s.Player.X++
	s.Coins = 50000
	s.Wood = 100
	s.Economy.Bag[r.OreItem] = 20
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 600
	f := fieldSnapshot(t, s)
	town := decoded(t, f)
	if !town.TryTravel() {
		t.Fatal("travel")
	}
	townAtService(t, town, "seed_shop")
	trade := bridgePrepared(t, "town_trade", `{"mode":"buy","item_id":0,"quantity":2}`, epoch)
	if trade.Location() != LocationTown {
		t.Fatal("classification")
	}
	if next, _, e := trade.Mutate(f); e == nil || next.Data != nil {
		t.Fatal("trade without town context")
	}
	f, res := bridgeAction(t, f, trade, town.Player)
	if res.Commerce == nil || res.Commerce.CoinDelta != -400 || !decoded(t, f).ResidentMet("lien") {
		t.Fatal(res)
	}
	// Saplings use the actual same Liên service; no remote purchase in farm.
	treeBuy := bridgePrepared(t, "tree_buy", `{"species":"tree.oak","quantity":2}`, epoch)
	if treeBuy.Location() != LocationTown {
		t.Fatal("sapling purchase requires town")
	}
	if next, _, e := treeBuy.Mutate(f); e == nil || next.Data != nil {
		t.Fatal("remote farm sapling purchase accepted")
	}
	f, res = bridgeAction(t, f, treeBuy, town.Player)
	if res.Tree == nil || res.Tree.StockDelta != 2 || res.Affected != 2 || res.Tree.CoinDelta >= 0 {
		t.Fatal(res)
	}

	// Already introduced at actual counter; the daily greeting does not grant
	// duplicate points, and a gift consumes one actual unit at that counter.
	p, _ := r.AffinityProfile("lien")
	s = decoded(t, f)
	s.Economy.Bag[p.Likes[0]] = 20
	f = fieldSnapshot(t, s)
	gift := bridgePrepared(t, "resident_gift", buildJSON(t, protocol.ResidentGiftPayload{ResidentID: "lien", ItemID: int(p.Likes[0])}), epoch)
	f, res = bridgeAction(t, f, gift, town.Player)
	if res.Social == nil || res.Quantity != 1 || decoded(t, f).BagQty(p.Likes[0]) != 19 {
		t.Fatal(res)
	}
	bridgeReject(t, f, gift, TownCommandPose{town.Player, protocol.DirectionUp})
	f, res = bridgeAction(t, f, bridgePrepared(t, "garden_donate", `{"material":"wheat","quantity":600}`, epoch), r.At(4, 43).Center())
	if res.Social == nil || decoded(t, f).BagQty(r.ProduceItem(r.CropWheat)) != 0 {
		t.Fatal(res)
	}
	forge := bridgePrepared(t, "forge_upgrade", `{"tool":"axe"}`, epoch.Add(10*time.Second))
	f, res = bridgeAction(t, f, forge, r.At(34, 40).Center())
	if res.Forge == nil || res.Forge.CoinDelta != -12000 || !f.LastSimulatedAt.Equal(epoch.Add(10*time.Second)) {
		t.Fatal(res)
	}
	bridgeReject(t, f, forge, TownCommandPose{r.At(34, 40).Center(), protocol.DirectionUp})
}
func TestTownProjectionFailClosedModesAndPose(t *testing.T) {
	s := decoded(t, fresh(t))
	p := bridgePrepared(t, "garden_donate", `{"material":"wood","quantity":1}`, epoch)
	s.Wood = 20
	f := fieldSnapshot(t, s)
	bridgeReject(t, f, p, TownCommandPose{r.At(4, 43).Center(), protocol.DirectionUp}) // not at farm gate
	s.Player = r.FarmTownGate().Center()
	f = fieldSnapshot(t, s)
	for _, pose := range []TownCommandPose{{r.TownExit().Center(), protocol.DirectionUp}, {world.Vec{X: math.NaN()}, protocol.DirectionUp}, {world.Vec{X: -1, Y: -1}, protocol.DirectionUp}, {r.At(4, 43).Center(), protocol.DirectionStop}} {
		bridgeReject(t, f, p, pose)
	}
	for _, cmd := range []struct{ k, raw string }{{"sow", `{"row":59,"col":94,"crop_id":0}`}, {"furniture_buy", `{"decor":"bed"}`}} {
		prepared := bridgePrepared(t, cmd.k, cmd.raw, epoch)
		bridgeReject(t, f, prepared, TownCommandPose{r.At(4, 43).Center(), protocol.DirectionUp})
	}
	if !s.TryTravel() {
		t.Fatal("town fixture")
	}
	bridgeReject(t, fieldSnapshot(t, s), p, TownCommandPose{r.At(4, 43).Center(), protocol.DirectionUp})
}

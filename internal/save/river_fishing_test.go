package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func fishingReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fishingStateBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fishingViewForSaveTest(t *testing.T, s *r.State) r.FishingView {
	t.Helper()
	v, rod, err := s.FishingStatus()
	if !rod || err != nil {
		t.Fatal("rod not committed", rod, err)
	}
	return v
}

func fishingPondForSaveTest(t *testing.T, s *r.State) r.FishingSpot {
	t.Helper()
	if !s.InTown() {
		s.Player = r.FarmTownGate().Center()
		if !s.TryTravel() {
			t.Fatal("actual portal")
		}
	}
	// The world regression separately walks every actual route via Move.
	// This fixture uses the same approved stance and real terrain check.
	s.Player = r.At(32, 119).Center()
	spot, ok := s.FishingSpotAt(r.FishNorth)
	if !ok || spot.ID != r.FishingTownPond {
		t.Fatal("audited pond missing")
	}
	return spot
}

func fishingSaveTestCatch(t *testing.T, s *r.State, spot r.FishingSpot, tick int64) r.FishingCatch {
	t.Helper()
	in := r.FishingInput{Facing: spot.Facing, ActionDown: true}
	if err := s.FishingCast(spot.ID, spot.Targets[0], in, r.FishingEasy, tick, true); err != nil {
		t.Fatal(err)
	}
	wait := fishingViewForSaveTest(t, s).Deadline
	if err := s.FishingAdvance(tick+1, r.FishingInput{Facing: spot.Facing}); err != nil {
		t.Fatal(err)
	}
	if err := s.FishingAdvance(wait, in); err != nil {
		t.Fatal(err)
	}
	v := fishingViewForSaveTest(t, s)
	if v.Pending == nil || v.Phase != r.FishingPending {
		t.Fatal("pending catch missing", v)
	}
	return *v.Pending
}

func TestFishingObservedIntroBusyWriteRetriesSeedBeforeAnyCast(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	spot := fishingPondForSaveTest(t, s)
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	diskBefore := fishingReadFile(t, path)
	memoryBefore := fishingStateBytes(t, s)
	if bytes.Contains(diskBefore, []byte(`"fishing"`)) || s.Fishing != nil {
		t.Fatal("legacy save invented fishing")
	}
	read, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, rod, err := read.FishingStatus(); err != nil || rod || v.Phase != r.FishingIdle || !bytes.Equal(diskBefore, fishingReadFile(t, path)) {
		t.Fatal("legacy read unlocked or wrote", v, rod, err)
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	release, err := acquireWriterNamed(root, riverWriterName(filepath.Base(path)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	revBefore := rev
	seedCalls, writeCalls := 0, 0
	seed := func() (uint64, error) { seedCalls++; return 98760 + uint64(seedCalls), nil }
	writer := func(owner *r.State) error {
		writeCalls++
		if owner != s || owner.Fishing == nil || owner.Fishing.Seed != 98761 || !owner.Fishing.Progress.Rod {
			t.Fatal("actual writer candidate missing")
		}
		return SaveRiverObserved(path, owner, &rev)
	}
	in := r.FishingInput{Facing: r.FishNorth}
	if changed, err := s.FishingIntroduce(true, in, seed, writer); changed || !errors.Is(err, ErrBusy) || rev != revBefore || s.Fishing != nil || !bytes.Equal(memoryBefore, fishingStateBytes(t, s)) || !bytes.Equal(diskBefore, fishingReadFile(t, path)) || seedCalls != 1 || writeCalls != 1 {
		t.Fatal("busy observed writer enabled cast or wrote", changed, err)
	}
	if err := s.FishingCast(spot.ID, spot.Targets[0], r.FishingInput{Facing: r.FishNorth, ActionDown: true}, r.FishingEasy, 0, true); !errors.Is(err, r.ErrFishingNoRod) {
		t.Fatal("failed actual intro enabled cast", err)
	}
	release()
	release = nil
	if changed, err := s.FishingIntroduce(true, in, seed, writer); !changed || err != nil || seedCalls != 1 || writeCalls != 2 || rev == revBefore {
		t.Fatal("retry changed seed or no durable success", changed, err)
	}
	diskAfter := fishingReadFile(t, path)
	if bytes.Equal(diskBefore, diskAfter) || !bytes.Contains(diskAfter, []byte(`"fishing":{"version":1,"seed":98761,"progress":{"rod":true}}`)) {
		t.Fatal("intro not in real State JSON")
	}
	reopened, rev2, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := fishingViewForSaveTest(t, reopened); v.Phase != r.FishingIdle || reopened.Fishing.Seed != 98761 || reopened.Economy.TransactionSeq != 0 || rev2 != rev {
		t.Fatal("loaded intro changed seed/economy", v)
	}
	if changed, err := reopened.FishingIntroduce(true, in, seed, writer); changed || err != nil || seedCalls != 1 || writeCalls != 2 {
		t.Fatal("repeat loaded intro called writer", changed, err)
	}
	// Save an active accepted cast: the consumed serial persists, but the
	// timing state does not resume/reroll after re-opening a real JSON save.
	if err := reopened.FishingCast(spot.ID, spot.Targets[0], r.FishingInput{Facing: spot.Facing, ActionDown: true}, r.FishingEasy, 0, true); err != nil {
		t.Fatal(err)
	}
	if err := SaveRiverObserved(path, reopened, &rev2); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := fishingViewForSaveTest(t, loaded); v.Phase != r.FishingIdle || loaded.Fishing.Progress.CastSerial != 1 || loaded.Fishing.Progress.Pending != nil {
		t.Fatal("active cast restarted from file", v)
	}
	if next := fishingSaveTestCatch(t, loaded, spot, 0); next.CastID != 2 {
		t.Fatal("consumed serial rerolled", next)
	}
}

func TestFishingObservedFullBagReloadAtomicClaimAndStaleWriter(t *testing.T) {
	for _, matching := range []bool{false, true} {
		name := "free-slot"
		if matching {
			name = "matching-stack-with-all-slots-used"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "river.json")
			s, rev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			spot := fishingPondForSaveTest(t, s)
			in := r.FishingInput{Facing: r.FishNorth}
			if changed, err := s.FishingIntroduce(true, in, func() (uint64, error) { return 1234, nil }, func(owner *r.State) error { return SaveRiverObserved(path, owner, &rev) }); !changed || err != nil {
				t.Fatal(changed, err)
			}
			pending := fishingSaveTestCatch(t, s, spot, 0)
			if pending.Species != "common" || pending.Quantity != 1 || s.Economy.TransactionSeq != 0 {
				t.Fatal("fixture pending", pending)
			}
			if matching {
				s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: 35 * r.StackLimit, r.CommonFishItem: r.StackLimit}
			} else {
				s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
			}
			if err := SaveRiverObserved(path, s, &rev); err != nil {
				t.Fatal(err)
			}
			diskPending := fishingReadFile(t, path)
			live, liveRev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			stale, staleRev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			if v := fishingViewForSaveTest(t, live); v.Pending == nil || *v.Pending != pending || live.Fishing.Seed != 1234 || live.BagSpace(r.CommonFishItem).UsedSlots != r.BagSlots {
				t.Fatal("real load changed catch/full bag", v)
			}
			before := fishingStateBytes(t, live)
			if event, err := live.FishingClaim(pending.CastID); !errors.Is(err, r.ErrEconomyCapacity) || !reflect.DeepEqual(event, r.EconomyEvent{}) || !bytes.Equal(before, fishingStateBytes(t, live)) || !bytes.Equal(diskPending, fishingReadFile(t, path)) {
				t.Fatal("actual full bag modified state/event", event, err)
			}
			if changed, err := live.FishingRelease(pending.CastID, false); changed || err != nil || !bytes.Equal(before, fishingStateBytes(t, live)) {
				t.Fatal("unconfirmed release", changed, err)
			}
			free := func(v *r.State) {
				if matching {
					v.Economy.Bag[r.CommonFishItem]--
					if v.BagSpace(r.CommonFishItem).UsedSlots != r.BagSlots {
						t.Fatal("no longer all slots occupied")
					}
				} else {
					v.Economy.Bag[r.StoneItem] -= r.StackLimit
				}
			}
			free(live)
			qty := live.BagQty(r.CommonFishItem)
			coins := live.Coins
			// Alias of the actual State uses one binding. The event is returned
			// only after the same canonical payload no longer contains the offer.
			alias := live
			event, err := alias.FishingClaim(pending.CastID)
			if err != nil || event.Sequence != 1 || event.Transaction.EventKind != r.EventFishCaught || event.Transaction.SourceID != "fishing:town-pond:1" || live.BagQty(r.CommonFishItem) != qty+1 || live.Coins != coins || live.Fishing.Progress.Pending != nil || !live.Fishing.Progress.Discovered["common"] {
				t.Fatal("single grant", event, err)
			}
			after := fishingStateBytes(t, live)
			if event, err := live.FishingClaim(pending.CastID); !errors.Is(err, r.ErrFishingStale) || !reflect.DeepEqual(event, r.EconomyEvent{}) || !bytes.Equal(after, fishingStateBytes(t, live)) {
				t.Fatal("same-owner double claim", event, err)
			}
			if err := SaveRiverObserved(path, live, &liveRev); err != nil {
				t.Fatal(err)
			}
			diskClaim := fishingReadFile(t, path)
			if bytes.Equal(diskPending, diskClaim) {
				t.Fatal("claim not persisted")
			}
			// Another separately opened farm may differ in memory; its stale
			// observed writer cannot overwrite the already committed grant.
			free(stale)
			if event, err := stale.FishingClaim(pending.CastID); err != nil || event.Sequence != 1 {
				t.Fatal("stale fixture", event, err)
			}
			if err := SaveRiverObserved(path, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(diskClaim, fishingReadFile(t, path)) {
				t.Fatal("stale writer overwrote claim", err)
			}
			loaded, loadedRev, err := OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			if v := fishingViewForSaveTest(t, loaded); v.Pending != nil || loaded.Fishing.Progress.CastSerial != 1 || loaded.BagQty(r.CommonFishItem) != qty+1 || loaded.Economy.TransactionSeq != 1 || loaded.Coins != coins {
				t.Fatal("real file stored hybrid/double grant", v)
			}
			if event, err := loaded.FishingClaim(pending.CastID); !errors.Is(err, r.ErrFishingStale) || !reflect.DeepEqual(event, r.EconomyEvent{}) {
				t.Fatal("post-save stale claim", event, err)
			}
			// Same canonical inventory item can ship through the existing
			// ledger (price 6), no separate fish wallet/category side-effect.
			loaded.Player = r.TownExit().Center()
			if !loaded.TryTravel() {
				t.Fatal("farm return")
			}
			if !loaded.Ship(r.CommonFishItem, 1) || loaded.ShipQty(r.CommonFishItem) != 1 || loaded.ShipmentValue() != 6 {
				t.Fatal("fish catalog shipping integration")
			}
			if err := SaveRiverObserved(path, loaded, &loadedRev); err != nil {
				t.Fatal(err)
			}
			last, _, err := OpenRiverObserved(path)
			if err != nil || last.InTown() || last.ShipQty(r.CommonFishItem) != 1 || last.Fishing.Progress.Pending != nil || last.Fishing.Seed != 1234 {
				t.Fatal("V1 save changed fish grant", err)
			}
		})
	}
}

func TestFishingObservedMalformedProgressRejectedWithoutRewriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	spot := fishingPondForSaveTest(t, s)
	if changed, err := s.FishingIntroduce(true, r.FishingInput{Facing: r.FishNorth}, func() (uint64, error) { return 1234, nil }, func(owner *r.State) error { return SaveRiverObserved(path, owner, &rev) }); !changed || err != nil {
		t.Fatal(changed, err)
	}
	fishingSaveTestCatch(t, s, spot, 0)
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	valid := fishingReadFile(t, path)
	for name, mutate := range map[string]func(*r.FishingSave){
		"seed": func(v *r.FishingSave) { v.Seed = 0 }, "version": func(v *r.FishingSave) { v.Version++ }, "rod": func(v *r.FishingSave) { v.Progress.Rod = false },
		"quantity": func(v *r.FishingSave) { v.Progress.Pending.Quantity = 2 }, "species": func(v *r.FishingSave) { v.Progress.Pending.Species = "unknown" },
		"spot": func(v *r.FishingSave) { v.Progress.Pending.Spot = "unknown" }, "sequence": func(v *r.FishingSave) { v.Progress.Pending.CastID++ },
		"future-cooldown": func(v *r.FishingSave) { v.Progress.CooldownUntil[spot.ID] = s.Minutes + 100 },
	} {
		t.Run(name, func(t *testing.T) {
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(valid, &raw); err != nil {
				t.Fatal(err)
			}
			var member r.FishingSave
			if err := json.Unmarshal(raw["fishing"], &member); err != nil {
				t.Fatal(err)
			}
			mutate(&member)
			raw["fishing"], err = json.Marshal(member)
			if err != nil {
				t.Fatal(err)
			}
			corrupt, err := json.Marshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			bad := filepath.Join(t.TempDir(), "bad.json")
			if err = os.WriteFile(bad, corrupt, 0600); err != nil {
				t.Fatal(err)
			}
			if loaded, _, err := OpenRiverObserved(bad); loaded != nil || err == nil || !bytes.Equal(corrupt, fishingReadFile(t, bad)) {
				t.Fatal("malformed real save accepted/reset", err)
			}
		})
	}
	if seed, err := NewFishingSeed(); err != nil || seed == 0 {
		t.Fatal("new seed factory", err)
	}
}

// Retain a sealed historical receipt with the previous test release's
// actual units, while loading the same pending identity, bag and unpaid
// quantities using the changed current catalog. The cross-build test also
// probes a separate actual old release save; this permanent fixture keeps
// the historical receipt regression independent of an old binary.
func TestFishingObservedPriceRebalanceHistoricalReceiptPendingAndCurrentSettlement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	fish := []r.FarmItem{r.CommonFishItem, r.RiverFishItem, r.RareFishItem}
	oldReceipt := &r.ShipmentReceipt{PaidDay: 0, Total: 47, Lines: []r.ShipmentLine{{Item: fish[0], Quantity: 1, UnitPrice: 8}, {Item: fish[1], Quantity: 1, UnitPrice: 14}, {Item: fish[2], Quantity: 1, UnitPrice: 25}}}
	s.Economy.LatestReceipt = oldReceipt
	s.Economy.LastPayment = 47
	s.Coins += 47
	for _, id := range fish {
		s.Economy.Bag[id] = 3
		if !s.Ship(id, 1) {
			t.Fatal("queue fixture", id)
		}
	}
	spot := fishingPondForSaveTest(t, s)
	if changed, err := s.FishingIntroduce(true, r.FishingInput{Facing: r.FishNorth}, func() (uint64, error) { return 1234, nil }, func(owner *r.State) error { return SaveRiverObserved(path, owner, &rev) }); !changed || err != nil {
		t.Fatal(changed, err)
	}
	pending := fishingSaveTestCatch(t, s, spot, 0)
	if pending.CastID != 1 || pending.Species != "common" {
		t.Fatal(pending)
	}
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	disk := fishingReadFile(t, path)
	before, err := s.FishingSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	minute, phase, remaining, weather, seq, wallet := s.Minutes, s.Phase, s.Remaining, s.Seed, s.Economy.TransactionSeq, s.Coins
	loaded, rev2, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loaded.FishingSnapshot()
	if err != nil || !reflect.DeepEqual(got, before) || loaded.Minutes != minute || loaded.Phase != phase || loaded.Remaining != remaining || loaded.Seed != weather || loaded.Economy.TransactionSeq != seq || loaded.Coins != wallet || loaded.Economy.LastPayment != 47 || !reflect.DeepEqual(loaded.Economy.LatestReceipt, oldReceipt) || loaded.ShipmentValue() != 36 || !bytes.Equal(disk, fishingReadFile(t, path)) {
		t.Fatal("historical receipt, pending, price estimate, or save mutated", err)
	}
	for _, id := range fish {
		if loaded.BagQty(id) != 2 || loaded.ShipQty(id) != 1 {
			t.Fatal("fish quantities changed", id)
		}
	}
	if event, err := loaded.FishingClaim(pending.CastID); err != nil || event.Sequence != seq+1 || event.Transaction.EventKind != r.EventFishCaught || event.Transaction.SourceID != "fishing:town-pond:1" || loaded.BagQty(r.CommonFishItem) != 3 || loaded.Fishing.Progress.Pending != nil {
		t.Fatal("old pending did not claim exactly", event, err)
	}
	if event, err := loaded.FishingClaim(pending.CastID); !errors.Is(err, r.ErrFishingStale) || !reflect.DeepEqual(event, r.EconomyEvent{}) {
		t.Fatal("duplicate catch", event, err)
	}
	residentSaveCounter(t, loaded, "produce_market")
	for i, id := range fish {
		ticket := loaded.BeginTownTrade(r.TownSell, id, 1)
		want := []int{6, 10, 20}[i]
		if ticket == nil || ticket.Quote().Unit != want || ticket.Quote().Total != want {
			t.Fatal("market did not use new price", id)
		}
		coins := loaded.Coins
		if !loaded.CommitTownTrade(ticket) || loaded.CommitTownTrade(ticket) || loaded.Coins != coins+want || loaded.ShipQty(id) != 1 {
			t.Fatal("future sale not exactly once", id)
		}
	}
	if loaded.Coins != wallet+36 || !reflect.DeepEqual(loaded.Economy.LatestReceipt, oldReceipt) {
		t.Fatal("current sale rewrote history")
	}
	loaded.Player = r.TownExit().Center()
	if !loaded.TryTravel() {
		t.Fatal("portal")
	}
	loaded.Advance(r.Day)
	newReceipt := &r.ShipmentReceipt{PaidDay: 1, Total: 36, Lines: []r.ShipmentLine{{Item: fish[0], Quantity: 1, UnitPrice: 6}, {Item: fish[1], Quantity: 1, UnitPrice: 10}, {Item: fish[2], Quantity: 1, UnitPrice: 20}}}
	if !reflect.DeepEqual(loaded.Economy.LatestReceipt, newReceipt) || loaded.Economy.LastPayment != 36 || loaded.Coins != wallet+72 || loaded.ShipmentValue() != 0 || oldReceipt.Total != 47 {
		t.Fatal("dawn did not use current prices or historical receipt was edited")
	}
	if err := SaveRiverObserved(path, loaded, &rev2); err != nil {
		t.Fatal(err)
	}
	last, _, err := OpenRiverObserved(path)
	if err != nil || last.Coins != wallet+72 || !reflect.DeepEqual(last.Economy.LatestReceipt, newReceipt) || last.Fishing.Seed != 1234 || last.Fishing.Progress.CastSerial != 1 || last.Fishing.Progress.Pending != nil || last.Economy.TransactionSeq != seq+1 {
		t.Fatal("price rebalance reload", err)
	}
}

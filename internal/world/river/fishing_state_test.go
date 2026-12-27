package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"maps"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func fishingStateSpot(t *testing.T, id string) FishingSpot {
	t.Helper()
	for _, spot := range FishingSpots() {
		if spot.ID == id {
			return spot
		}
	}
	t.Fatal("missing authored spot", id)
	return FishingSpot{}
}

func fishingStateView(t *testing.T, s *State) FishingView {
	t.Helper()
	v, rod, err := s.FishingStatus()
	if err != nil || !rod {
		t.Fatalf("canonical fishing not ready: rod=%t, %v", rod, err)
	}
	return v
}

func fishingStateCatch(t *testing.T, s *State, spot FishingSpot, tick int64) FishingCatch {
	t.Helper()
	in := FishingInput{Facing: spot.Facing, ActionDown: true}
	if err := s.FishingCast(spot.ID, spot.Targets[0], in, FishingEasy, tick, true); err != nil {
		t.Fatal(err)
	}
	wait := fishingStateView(t, s).Deadline
	if err := s.FishingAdvance(tick+1, FishingInput{Facing: spot.Facing}); err != nil {
		t.Fatal(err)
	}
	if err := s.FishingAdvance(wait, in); err != nil {
		t.Fatal(err)
	}
	v := fishingStateView(t, s)
	if v.Pending == nil || v.Phase != FishingPending {
		t.Fatal("catch did not land", v)
	}
	return *v.Pending
}

func fishingStateWithSeed(t *testing.T, spot FishingSpot, minute, phase int, seed uint64) *State {
	t.Helper()
	s := New()
	if spot.Site == FishingTown {
		enterVillage(t, s)
	}
	s.Player = spot.Stance.Center()
	s.Minutes, s.Phase, s.Remaining = minute, phase, weatherDuration[phase]
	// Simulate a previously persisted rod. Actual loading binds this new
	// owner only after complete State validation; never use this in gameplay.
	s.Fishing = &FishingSave{Version: fishingSaveVersion, Seed: seed, Progress: FishingProgress{Rod: true}}
	if err := s.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFishingStateCatalogStableAndExplicitEligibility(t *testing.T) {
	for _, want := range []struct {
		key, name string
		id        FarmItem
		price     int
	}{
		{"common", "Cá thường", 74, 6}, {"river", "Cá sông", 75, 10}, {"rare", "Cá hiếm", 76, 20},
	} {
		item, ok := FishingItemForSpecies(want.key)
		info, valid := FarmItemInfo(item)
		if !ok || !valid || item != want.id || info.Name != want.name || info.BasePrice != want.price || info.Category != CategoryFish || info.IconKey != "fish."+want.key || !info.Sellable || info.Berry || info.Orchard || TownUnitPrice(TownSell, item) != want.price || TownUnitPrice(TownBuy, item) != 0 || residentOrderItemUnlocked(item) {
			t.Fatalf("catalog/consumer mismatch: %+v", info)
		}
	}
	if FarmItemCount != 83 || HoneyItem != 82 || OmeletteItem != 77 || StoneItem != 70 || OreItem != 71 || BerryJamItem != 72 || FruitJuiceItem != 73 || CommonFishItem != 74 || RiverFishItem != 75 || RareFishItem != 76 {
		t.Fatal("durable item IDs shifted")
	}
	if _, ok := FishingItemForSpecies("fixture"); ok {
		t.Fatal("test token registered live")
	}
	cfg := liveFishingConfig()
	if len(cfg.Spots) != 3 || len(cfg.Species) != 3 {
		t.Fatal("unexpected live config size")
	}
	for _, spot := range cfg.Spots {
		if spot.CooldownMinutes != 7 || spot.Facing != FishNorth || len(spot.Targets) != 1 || !validFishingSpot(spot) {
			t.Fatal("unexpected spot", spot)
		}
	}
	weights := map[string]FishingSpecies{}
	for _, fish := range cfg.Species {
		weights[fish.ID] = fish
	}
	for _, tag := range []string{"lake", "pond", "river"} {
		for _, minute := range []int{0, 359, 360, 719, 720, 1319, 1320, 1439} {
			for _, rain := range []bool{false, true} {
				common := weights["common"].weight(tag, minute, rain)
				riverWeight, rare := uint64(0), uint64(0)
				if tag == "river" && minute >= 360 && minute < 1320 {
					riverWeight = 25
					if rain {
						riverWeight += 5
					}
				}
				if minute >= 720 && minute < 1320 {
					rare = 5
					if rain {
						rare += 5
					}
				}
				if common != 70 || weights["river"].weight(tag, minute, rain) != riverWeight || weights["rare"].weight(tag, minute, rain) != rare {
					t.Fatalf("weight %s %d rainy=%t", tag, minute, rain)
				}
			}
		}
	}
	list := FishingSpots()
	list[0].Targets[0] = At(0, 0)
	list[0].ID = "injected"
	if fresh := FishingSpots(); fresh[0].ID != FishingLakePier || fresh[0].Targets[0] != At(93, 145) {
		t.Fatal("caller mutated authored spots")
	}
}

func TestFishingStateMarkedTileNoHiddenCenterRadius(t *testing.T) {
	for _, want := range FishingSpots() {
		t.Run(want.ID, func(t *testing.T) {
			s := New()
			if want.Site == FishingTown {
				enterVillage(t, s)
			}
			legal, legacy, accepted := 0, 0, 0
			for y := range 10 {
				for x := range 20 {
					s.Player = world.Vec{
						X: float64(want.Stance.Col*Tile) + (float64(x)+.5)*Tile/20,
						Y: float64(want.Stance.Row*Tile) + (float64(y)+.5)*Tile/10,
					}
					valid := s.Fits(s.Player) && fishingDryCell(want.Site, want.Stance) && fishingCastClear(s, want, want.Targets[0])
					if valid {
						legal++
						if world.Dist2(s.Player, want.Stance.Center()) <= 7*7 {
							legacy++
						}
					}
					got, ok := s.FishingSpotAt(want.Facing)
					if ok != valid || ok && got.ID != want.ID {
						t.Fatalf("marker and actual clearance disagree at %+v (got %v, expected eligible %t)", s.Player, got, valid)
					}
					if ok {
						accepted++
					}
				}
			}
			if legal == 0 || accepted != legal || legacy >= accepted {
				t.Fatalf("did not recover legitimate off-center stances: legacy=%d new=%d ideal=%d", legacy, accepted, legal)
			}
			t.Logf("200 samples: old accepted=%d, patched=%d, collision/ray-valid=%d", legacy, accepted, legal)
			for _, d := range []Cell{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				s.Player = want.Stance.Add(d.Row, d.Col).Center()
				if _, ok := s.FishingSpotAt(want.Facing); ok {
					t.Fatalf("neighbor, shore or water unexpectedly became a fourth stand: %+v", s.Player)
				}
			}
		})
	}
}

func TestFishingStateNativeThreeSpotsPondIntroSingleAuthority(t *testing.T) {
	s := New()
	if v, rod, err := s.FishingStatus(); err != nil || rod || v.Phase != FishingIdle || s.fishingRuntime.live != nil || s.Fishing != nil {
		t.Fatal("legacy read invented runtime", v, rod, err)
	}
	lake := fishingStateSpot(t, FishingLakePier)
	pond := fishingStateSpot(t, FishingTownPond)
	bridge := fishingStateSpot(t, FishingRiverBridge)
	walkFishingFarmTo(t, s, At(94, 141))
	walkFishingFarmLine(t, s, lake.Stance)
	if spot, ok := s.FishingSpotAt(FishNorth); !ok || spot.ID != lake.ID || s.Fits(spot.Targets[0].Center()) {
		t.Fatal("lake native stance/ray mismatch")
	}
	if _, ok := s.FishingSpotAt(FishSouth); ok {
		t.Fatal("wrong facing")
	}
	in := FishingInput{Facing: FishNorth}
	seeds, writes := 0, 0
	seed := func() (uint64, error) { seeds++; return 1234, nil }
	writer := func(v *State) error { writes++; return v.Validate() }
	if s.FishingCanIntroduce(in) {
		t.Fatal("rod unlocked at lake instead of pond")
	}
	if changed, err := s.FishingIntroduce(true, in, seed, writer); changed || !errors.Is(err, ErrFishingSpot) || seeds != 0 || writes != 0 {
		t.Fatal("wrong location introduced rod", changed, err)
	}
	walkFishingFarmTo(t, s, FarmTownGate())
	if !s.TryTravel() {
		t.Fatal("actual portal")
	}
	walkTownTo(t, s, pond.Stance)
	if spot, ok := s.FishingSpotAt(FishNorth); !ok || spot.ID != pond.ID || s.Fits(pond.Targets[0].Center()) {
		t.Fatal("pond native stance/ray mismatch")
	}
	if !s.FishingCanIntroduce(in) || s.FishingCanIntroduce(FishingInput{Facing: FishEast}) || s.FishingCanIntroduce(FishingInput{Facing: FishNorth, Blocked: true}) {
		t.Fatal("intro context")
	}
	if changed, err := s.FishingIntroduce(false, in, seed, writer); changed || err != nil || seeds != 0 || writes != 0 {
		t.Fatal("unconfirmed intro mutated", changed, err)
	}
	if changed, err := s.FishingIntroduce(true, in, seed, writer); !changed || err != nil || seeds != 1 || writes != 1 || s.Fishing.Seed != 1234 {
		t.Fatal("pond intro", changed, err)
	}
	owner := s.fishingRuntime.live
	if owner == nil || s.FishingCanIntroduce(in) {
		t.Fatal("missing single State binding or intro repeat")
	}
	pending := fishingStateCatch(t, s, pond, 0)
	if pending.Species != "common" || pending.CastID != 1 || s.Economy.TransactionSeq != 0 || s.Fishing.Progress.Pending == nil {
		t.Fatal("pond pending", pending)
	}
	oldPending := cloneFishingSave(s.Fishing)
	// Move away and through the real portal; the canonical pointer stays
	// attached to the same State, despite zone-version transition.
	walkTownTo(t, s, TownExit())
	if !s.TryTravel() || s.InTown() || s.fishingRuntime.live != owner || *fishingStateView(t, s).Pending != pending {
		t.Fatal("pending or owner changed across portal")
	}
	if changed, err := s.FishingCancel(); changed || err != nil {
		t.Fatal("pending discarded", changed, err)
	}
	alias := s
	event, err := alias.FishingClaim(pending.CastID)
	if err != nil || event.Sequence != 1 || event.Transaction.EventKind != EventFishCaught || event.Transaction.SourceID != "fishing:town-pond:1" || s.BagQty(CommonFishItem) != 1 || s.Fishing.Progress.Pending != nil || !s.Fishing.Progress.Discovered["common"] {
		t.Fatal("actual state claim", event, err)
	}
	if event, err := s.FishingClaim(pending.CastID); !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) || s.Economy.TransactionSeq != 1 || s.BagQty(CommonFishItem) != 1 {
		t.Fatal("alias duplicated claim", event, err)
	}
	copyState := *s
	copyState.Fishing = oldPending
	if event, err := copyState.FishingClaim(pending.CastID); !errors.Is(err, ErrFishingOwner) || !reflect.DeepEqual(event, EconomyEvent{}) || s.BagQty(CommonFishItem) != 1 {
		t.Fatal("copied State replayed claim", event, err)
	}
	current := s.Fishing
	s.Fishing = oldPending
	if err := s.Validate(); !errors.Is(err, ErrFishingStale) {
		t.Fatal("same-owner stale save accepted", err)
	}
	if event, err := s.FishingClaim(pending.CastID); !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) {
		t.Fatal("stale overwrite duplicated", event, err)
	}
	s.Fishing = current
	// Verify the two other live stances via actual Move on the mining base.
	walkFishingFarmTo(t, s, At(56, 93))
	walkFishingFarmLine(t, s, At(56, 170))
	walkFishingFarmLine(t, s, bridge.Stance)
	if spot, ok := s.FishingSpotAt(FishNorth); !ok || spot.ID != bridge.ID || s.Fits(bridge.Targets[0].Center()) {
		t.Fatal("river native stance changed")
	}
	p2 := fishingStateCatch(t, s, bridge, 1000)
	if changed, err := s.FishingRelease(p2.CastID, true); !changed || err != nil || s.Economy.TransactionSeq != 1 {
		t.Fatal("release river", changed, err)
	}
	walkFishingFarmTo(t, s, At(94, 141))
	walkFishingFarmLine(t, s, lake.Stance)
	if spot, ok := s.FishingSpotAt(FishNorth); !ok || spot.ID != lake.ID {
		t.Fatal("lake return")
	}
	p3 := fishingStateCatch(t, s, lake, 2000)
	if p3.CastID != 3 || s.fishingRuntime.live != owner || s.Fishing.Progress.CooldownUntil[pond.ID] == 0 || s.Fishing.Progress.CooldownUntil[bridge.ID] == 0 || s.Fishing.Progress.CooldownUntil[lake.ID] == 0 {
		t.Fatal("distinct spot cooldown/owner mismatch", p3)
	}
	before, _ := json.Marshal(s)
	v := fishingStateView(t, s)
	v.Pending.Species = "injected"
	snap, err := s.FishingSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	snap.Seed++
	snap.Progress.Pending.Quantity = 20
	snap.Progress.CooldownUntil[lake.ID] = -1
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("detached read mutated State")
	}
}

func TestFishingStateSameSeedActualHourWeatherAndFrozenResult(t *testing.T) {
	bridge := fishingStateSpot(t, FishingRiverBridge)
	lake := fishingStateSpot(t, FishingLakePier)
	for _, tc := range []struct {
		name          string
		spot          FishingSpot
		minute, phase int
		seed          uint64
		want          string
	}{
		{"river-before-06", bridge, 1440 + 359, 0, 2, "common"},
		{"river-midday-dry", bridge, 1440 + 720, 0, 2, "river"},
		{"river-midday-rain", bridge, 1440 + 720, 3, 2, "common"},
		{"lake-before-noon", lake, 1440 + 719, 0, 5, "common"},
		{"lake-midday-dry", lake, 1440 + 720, 0, 5, "rare"},
		{"lake-midday-rain", lake, 1440 + 720, 3, 5, "common"},
		{"lake-at-22", lake, 1440 + 1320, 0, 5, "common"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fishingStateWithSeed(t, tc.spot, tc.minute, tc.phase, tc.seed)
			p := fishingStateCatch(t, s, tc.spot, 0)
			if p.Species != tc.want {
				t.Fatalf("seed=%d minute=%d rain=%v got %s want %s", tc.seed, tc.minute, s.Rain() > 0, p.Species, tc.want)
			}
		})
	}
	s := fishingStateWithSeed(t, bridge, 1440+720, 0, 2)
	in := FishingInput{Facing: FishNorth, ActionDown: true}
	if err := s.FishingCast(bridge.ID, bridge.Targets[0], in, FishingEasy, 0, true); err != nil {
		t.Fatal(err)
	}
	wait := fishingStateView(t, s).Deadline
	// The accepted dry-noon river roll must not be redrawn when weather or
	// time changes before landing, even though a new cast would differ.
	s.Minutes, s.Phase, s.Remaining = 1440+1320, 3, 50
	if err := s.FishingAdvance(1, FishingInput{Facing: FishNorth}); err != nil {
		t.Fatal(err)
	}
	if err := s.FishingAdvance(wait, in); err != nil || fishingStateView(t, s).Pending.Species != "river" || s.Fishing.Progress.CooldownUntil[bridge.ID] != s.Minutes+7 {
		t.Fatal("accepted roll rerolled after time/weather", err)
	}
}

func TestFishingStateSurfaceResourceRayBlocksCastAndLanding(t *testing.T) {
	bridge := fishingStateSpot(t, FishingRiverBridge)
	s := fishingStateWithSeed(t, bridge, 360, 0, 1234)
	base := surfaceCatalog
	// Fault injection only: reuse a real active node ID/collider enumeration
	// but substitute a ground rectangle on this ray, outside the dry sole.
	// Such wet placement is NOT legal authored mining content and is never
	// written to disk. Production resource JSON and node state are untouched.
	modified := *base
	modified.ground = maps.Clone(base.ground)
	id := base.order[0]
	v := bridge.Targets[0].Center()
	modified.ground[id] = image.Rect(int(v.X)-2, int(v.Y)+2, int(v.X)+3, int(v.Y)+5)
	defer func() { surfaceCatalog = base }()
	surfaceCatalog = &modified
	if !s.Fits(s.Player) || !fishingWater(bridge.Site, bridge.Targets[0]) {
		t.Fatal("injected node touches stance or invalid water")
	}
	in := FishingInput{Facing: FishNorth, ActionDown: true}
	if err := s.FishingCast(bridge.ID, bridge.Targets[0], in, FishingEasy, 0, true); !errors.Is(err, ErrFishingSpot) || s.Fishing.Progress.CastSerial != 0 {
		t.Fatal("active surface node did not block cast", err)
	}
	surfaceCatalog = base
	if err := s.FishingCast(bridge.ID, bridge.Targets[0], in, FishingEasy, 0, true); err != nil {
		t.Fatal(err)
	}
	wait := fishingStateView(t, s).Deadline
	surfaceCatalog = &modified
	if err := s.FishingAdvance(1, FishingInput{Facing: FishNorth}); err != nil {
		t.Fatal(err)
	}
	if err := s.FishingAdvance(wait, in); !errors.Is(err, ErrFishingSpot) || s.Fishing.Progress.CastSerial != 1 || s.Fishing.Progress.Pending != nil || len(s.Fishing.Progress.CooldownUntil) != 0 || s.Economy.TransactionSeq != 0 {
		t.Fatal("newly active surface node did not refuse landing", err)
	}
	// The exact same rectangle is not an active collider once depleted.
	s.ResourceNodeDeltas = append(s.ResourceNodeDeltas, ResourceNodeState{ID: id, Remaining: 0, RespawnDay: 1})
	p := fishingStateCatch(t, s, bridge, wait+1)
	if p.CastID != 2 || p.Quantity != 1 || s.Economy.TransactionSeq != 0 {
		t.Fatal("depleted node still blocks ray or emits grant", p)
	}
}

// Quotes are transient and sealed to a live owner. A displayed old-price
// quote must not sell at either amount until a fresh explicit confirmation.
// Simulate the previously displayed units in this package-only fixture;
// a real old executable cannot serialize a TownTradeTicket into a new save.
func TestFishingPriceRebalanceRejectsOldMarketQuote(t *testing.T) {
	for _, tc := range []struct {
		item         FarmItem
		old, current int
	}{
		{CommonFishItem, 8, 6}, {RiverFishItem, 14, 10}, {RareFishItem, 25, 20},
	} {
		t.Run(tc.item.Name(), func(t *testing.T) {
			s := New()
			s.Economy.Bag[tc.item] = 3
			s.Economy.Shipping[tc.item] = 1
			standAtShop(t, s, TownSell)
			stale := s.BeginTownTrade(TownSell, tc.item, 2)
			if stale == nil {
				t.Fatal("missing market quote")
			}
			q := stale.Quote()
			if q.Unit != tc.current || q.Total != 2*tc.current || TownUnitPrice(TownSell, tc.item) != tc.current {
				t.Fatal("new price not in quote", q)
			}
			// Seal the exact previous unit/total/wallet figure as if this
			// was an old review. Only the price-related fields differ.
			q.Unit, q.Total, q.WalletAfter = tc.old, 2*tc.old, q.WalletBefore+2*tc.old
			stale.intent.quote = q
			before, _ := json.Marshal(s)
			if s.CommitTownTrade(stale) || s.CommitTownTrade(stale) {
				t.Fatal("stale price was accepted")
			}
			after, _ := json.Marshal(s)
			if !bytes.Equal(before, after) {
				t.Fatal("stale market quote changed State")
			}
			fresh := s.BeginTownTrade(TownSell, tc.item, 2)
			if fresh == nil || fresh.Quote().Total != 2*tc.current {
				t.Fatal("missing fresh price quote")
			}
			wallet := s.Coins
			if !s.CommitTownTrade(fresh) || s.CommitTownTrade(fresh) || s.Coins != wallet+2*tc.current || s.BagQty(tc.item) != 1 || s.ShipQty(tc.item) != 1 || s.Economy.TransactionSeq != 0 {
				t.Fatal("fresh market sale not exactly once")
			}
		})
	}
}

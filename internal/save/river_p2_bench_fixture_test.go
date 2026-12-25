package save

import (
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// Baseline witness that a *synthetic* existing Bench stock item crosses the
// real save/travel path and can be placed as a real catalog object. This does
// not exercise the future claim transaction or mark it verified.
func TestRiverP2BenchExistingStockFixture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bench-test.json")
	s := r.New()
	s.Stock[r.Bench] = 1 // synthetic fixture, not a reward
	coins, wood := s.Coins, s.Wood
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town entry")
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err := OpenRiver(path)
	if err != nil || !s.InTown() || s.Stock[r.Bench] != 1 {
		t.Fatal("town save lost existing stock", err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("return to farm")
	}
	var foot r.Cell
	found := false
	for row := 54; row < 76 && !found; row++ {
		for col := 77; col < 117; col++ {
			o := r.Object{Kind: r.Bench, Foot: r.At(row, col)}
			if s.Place(o, -1, false) == "" {
				if why := s.Place(o, -1, true); why != "" {
					t.Fatal(why)
				}
				foot, found = o.Foot, true
				break
			}
		}
	}
	if !found || s.Stock[r.Bench] != 0 || s.Coins != coins || s.Wood != wood || s.Economy.TransactionSeq != 0 {
		t.Fatal("existing stock did not place exactly once")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	i := s.Index(foot)
	if s.InTown() || i < 0 || s.Objects[i].Kind != r.Bench ||
		s.Stock[r.Bench] != 0 || s.Coins != coins || s.Wood != wood || s.Economy.TransactionSeq != 0 {
		t.Fatal("farm save lost actual bench placement or changed ledgers")
	}
}

func TestRiverP2MarketSameSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "market.json")
	s := r.New()
	s.Minutes = 6*r.Day + 540
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 30
	s.Economy.Bag[r.EggItem] = 10
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRiver(path)
	if err != nil || reopened.Economy.PlayerStall != nil || reopened.Economy.ProduceFair != nil {
		t.Fatal("old save initialized market", err)
	}
	s = reopened
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town travel")
	}
	s.Player = r.At(32, 119).Center()
	if ok, err := s.FishingIntroduce(true, r.FishingInput{Facing: r.FishNorth}, func() (uint64, error) { return 1243, nil }, func(state *r.State) error { return SaveRiver(path, state) }); err != nil || !ok {
		t.Fatal("rod intro", ok, err)
	}
	s.Player = r.At(31, 12).Center()
	if !s.EnterTownMarket(r.MarketStallMode) {
		t.Fatal("stall reach", s.NearbyVenue())
	}
	commit := func(x r.MarketRequest) r.EconomyEvent {
		t.Helper()
		q, e := s.PreviewTownMarket(x)
		if e != nil {
			t.Fatal(x, e)
		}
		ev, _, e := s.CommitTownMarket(q)
		if e != nil {
			t.Fatal(x, e)
		}
		return ev
	}
	commit(r.MarketRequest{Action: r.MarketDepositGoods, Item: r.ProduceItem(r.CropWheat), Quantity: 10, Percent: 90})
	commit(r.MarketRequest{Action: r.MarketOpenStall})
	s.Player = r.At(12, 13).Center()
	if !s.EnterTownMarket(r.MarketFairMode) {
		t.Fatal("fair reach", s.NearbyVenue())
	}
	commit(r.MarketRequest{Action: r.MarketReserveEntry, Item: r.ProduceItem(r.CropWheat)})
	commit(r.MarketRequest{Action: r.MarketReserveEntry, Item: r.EggItem})
	commit(r.MarketRequest{Action: r.MarketSpecialOrder})
	s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
	s.Advance(r.MarketEnd - r.MarketStart)
	if f := s.FairMarketView().Instance(7); f.Entries[0].Returned || f.Entries[1].Returned {
		t.Fatal("full bag lost escrow")
	}
	m := s.PlayerMarketView()
	if m.IsOpen || m.Slots[0].Quantity+m.Slots[0].Sold != 10 {
		t.Fatal("stall conservation", m)
	}
	if e := SaveRiver(path, s); e != nil {
		t.Fatal(e)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	if ev := s.DrainMarketClockEvents(); len(ev.Sales)+len(ev.Returns) != 0 {
		t.Fatal("replayed clock records")
	}
	s.Advance(13*r.Day + 540 - s.Minutes) // next fair, preserving prior reservations/reward
	if !s.InTown() || s.NearbyMarket() != r.MarketFairMode {
		t.Fatal("save venue lost")
	}
	oldSeq := s.Economy.TransactionSeq
	coins, wood := s.Coins, s.Wood
	ev := commit(r.MarketRequest{Action: r.MarketClaimReward, Day: 7, Threshold: 4})
	if ev.Sequence != oldSeq+1 || s.Stock[r.Bench] != 1 || s.Coins != coins || s.Wood != wood || !s.FairMarketView().Instance(7).Claimed4 {
		t.Fatal("late actual reward", ev)
	}
	if e := SaveRiver(path, s); e != nil {
		t.Fatal(e)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreviewTownMarket(r.MarketRequest{Action: r.MarketClaimReward, Day: 7, Threshold: 4}); err == nil {
		t.Fatal("replayed reward")
	}
	s.Economy.Bag[r.StoneItem] -= 2 * r.StackLimit
	commit(r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 0})
	commit(r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 1})
	commit(r.MarketRequest{Action: r.MarketClaimReward, Day: 7, Threshold: 2})
	s.Player = r.At(31, 12).Center()
	if !s.EnterTownMarket(r.MarketStallMode) {
		t.Fatal("stall return")
	}
	if s.PlayerMarketView().UnclaimedCoins > 0 {
		commit(r.MarketRequest{Action: r.MarketCollectCoins})
	}
	// Synthetic ore fixture, then an actual forge transaction in the same save.
	s.Economy.Bag[r.StoneItem] -= r.StackLimit
	s.Economy.Bag[r.OreItem] = 4
	s.Player = r.At(34, 40).Center()
	q, err := s.PreviewForgeUpgrade(r.UpgradeAxe)
	if err != nil {
		t.Fatal("forge", err)
	}
	if _, err = s.CommitForgeUpgrade(q); err != nil || s.ToolUpgrades.Axe != 1 {
		t.Fatal("forge purchase", err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("farm return")
	}
	placed := false
	for row := 54; row < 76 && !placed; row++ {
		for col := 77; col < 117; col++ {
			o := r.Object{Kind: r.Bench, Foot: r.At(row, col)}
			if s.Place(o, -1, false) == "" && s.Place(o, -1, true) == "" {
				placed = true
				break
			}
		}
	}
	if !placed || s.Stock[r.Bench] != 0 {
		t.Fatal("earned bench not placeable")
	}
	if e := SaveRiver(path, s); e != nil {
		t.Fatal(e)
	}
	s, err = OpenRiver(path)
	if err != nil || s.InTown() || !s.FairMarketView().Instance(7).Claimed4 || s.Stock[r.Bench] != 0 || s.ToolUpgrades.Axe != 1 {
		t.Fatal("farm roundtrip", err)
	}
	if _, rod, err := s.FishingStatus(); err != nil || !rod || s.Fishing.Seed != 1243 {
		t.Fatal("rod lost", err)
	}
}

package save

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
)

func rtBaselineWrite(t *testing.T, dir, name string, s *r.State, stockSlots int) []byte {
	t.Helper()
	path := filepath.Join(dir, name+".json")
	if err := s.Validate(); err != nil {
		t.Fatal(name, "invalid fixture", err)
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(name, err)
	}
	raw := penSaveFileBytes(t, path)
	if stockSlots > 0 { // genuine legacy wire widths, not user data or production logic.
		var obj map[string]json.RawMessage
		if e := json.Unmarshal(raw, &obj); e != nil {
			t.Fatal(e)
		}
		obj["Stock"], _ = json.Marshal(s.Stock[:stockSlots])
		raw, _ = json.Marshal(obj)
		raw = append(raw, '\n')
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	native, _, e := OpenRiverObserved(path)
	if e != nil {
		t.Fatal(name, "native", e)
	}
	record := &memoryRiverRecord{primary: bytes.Clone(raw)}
	web, _, e := OpenRiverRecord(record)
	if e != nil {
		t.Fatal(name, "record", e)
	}
	if native.Version != s.Version || web.Version != s.Version || !bytes.Equal(penSaveRaw(t, native), penSaveRaw(t, web)) || !bytes.Equal(raw, penSaveFileBytes(t, path)) || !bytes.Equal(record.primary, raw) {
		t.Fatal(name, "native/record drift")
	}
	t.Logf("%s V%d minute=%d bytes=%d SHA256=%x", name, s.Version, s.Minutes, len(raw), sha256.Sum256(raw))
	return raw
}
func rtVenue(t *testing.T, s *r.State, id string) {
	t.Helper()
	if !s.InTown() {
		s.Player = r.FarmTownGate().Center()
		if !s.TryTravel() {
			t.Fatal("town entry")
		}
	}
	for _, f := range rc.Active().Town.Fixtures {
		if f.ID == id && f.Approach != nil {
			s.Player = r.At(f.Approach[0], f.Approach[1]).Center()
			if s.NearbyVenue() != id {
				t.Fatal("venue mismatch", id, s.NearbyVenue())
			}
			return
		}
	}
	t.Fatal("venue absent", id)
}
func rtPlace(t *testing.T, s *r.State, k r.Kind) int {
	t.Helper()
	if why := s.Acquire(k, false); why != "Đã thêm vào kho xây dựng" {
		t.Fatal("acquire", k, why)
	}
	for y := 39; y <= 90; y++ {
		for x := 72; x <= 145; x++ {
			o := r.Object{Kind: k, Foot: r.At(y, x)}
			if s.Place(o, -1, true) == "" {
				i := s.Index(o.Foot)
				s.Player = o.Door().Center()
				return i
			}
		}
	}
	t.Fatal("no safe placement", k)
	return -1
}
func rtMarket(t *testing.T, s *r.State, req r.MarketRequest) {
	t.Helper()
	q, e := s.PreviewTownMarket(req)
	if e != nil {
		t.Fatal("market preview", req, e)
	}
	if _, _, e = s.CommitTownMarket(q); e != nil {
		t.Fatal("market commit", req, e)
	}
}
func rtRich(t *testing.T, dir string) {
	s := r.New()
	s.Coins = 20000
	s.Wood = 200
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() || !s.LeaveInterior() {
		t.Fatal("actual interior")
	}
	gardenTown(t, s)
	s.Player = r.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != r.KitchenChef {
		t.Fatal("actual affinity")
	}
	s.Player = r.At(4, 43).Center()
	gardenDonate(t, s, r.GardenWood, 1)
	// Actual resident order pin, not invented claimed receipt.
	residentSaveCounter(t, s, "seed_shop")
	s.MeetResidentAtCounter()
	if e := s.RefreshResidentOrders(); e != nil {
		t.Fatal(e)
	}
	offers := s.ResidentOffers()
	if len(offers) < 1 || !s.PinResidentOffer(offers[0].ID, true) {
		t.Fatal("resident offer")
	}
	gardenLeave(t, s)
	i := penSaveIndex(t, s, r.Coop)
	s.Player = s.Objects[i].Door().Center()
	if !s.BuyAnimal(i) {
		t.Fatal("actual pen purchase")
	}
	// Real warehouse + silo; deposits funded only by synthetic fixture grants.
	si := rtPlace(t, s, r.Silo)
	if !s.BuyFeed(100) {
		t.Fatal("feed")
	}
	q, e := s.BeginSiloAction(si, r.SiloDeposit, 100)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitSiloAction(q); e != nil {
		t.Fatal(e)
	}
	q, e = s.BeginSiloAction(si, r.SiloToggleAuto, 0)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitSiloAction(q); e != nil {
		t.Fatal(e)
	}
	wi := rtPlace(t, s, r.Shed)
	s.Economy.Bag[r.MilkItem] = 10
	wq, e := s.BeginWarehouseAction(wi, r.WarehouseDeposit, r.MilkItem, 4)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitWarehouseAction(wq); e != nil {
		t.Fatal(e)
	}
	mi := rtPlace(t, s, r.Mill)
	// Establish actual player-tree and hive IDs via validated action tickets.
	residentSaveCounterTown := func() { rtVenue(t, s, "seed-house") }
	residentSaveCounterTown()
	tq, e := s.BeginTreeAction(r.TreeActionRequest{Action: r.TreeBuy, Species: "tree.oak", Quantity: 2})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitTreeAction(tq); e != nil {
		t.Fatal(e)
	}
	gardenLeave(t, s)
	found := false
	for y := 75; y < 94 && !found; y++ {
		for x := 110; x < 145; x++ {
			req := r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak", ToCell: r.At(y, x)}
			if ticket, e := s.BeginTreeAction(req); e == nil {
				if _, e = s.CommitTreeAction(ticket); e != nil {
					t.Fatal(e)
				}
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("tree placement")
	}
	for _, level := range []int{1, 3} {
		hq, e := s.BeginHiveAction(r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.CommitHiveAction(hq); e != nil {
			t.Fatal(e)
		}
		found = false
		for y := 75; y < 94 && !found; y++ {
			for x := 110; x < 145; x++ {
				hq, e := s.BeginHiveAction(r.HiveActionRequest{Action: r.HivePlace, ToCell: r.At(y, x)})
				if e != nil {
					continue
				}
				out, e := s.CommitHiveAction(hq)
				if e != nil {
					t.Fatal(e)
				}
				found = true
				s.Player = out.Hive.Cell.Add(1, 0).Center()
				for j := 1; j < level; j++ {
					uq, e := s.BeginHiveAction(r.HiveActionRequest{Action: r.HiveUpgrade, HiveID: out.Hive.ID, FromCell: out.Hive.Cell})
					if e != nil {
						t.Fatal(e)
					}
					if _, e = s.CommitHiveAction(uq); e != nil {
						t.Fatal(e)
					}
				}
				break
			}
		}
		if !found {
			t.Fatal("hive placement")
		}
	}
	if s.Version != 9 {
		t.Fatal("actual V9", s.Version)
	}
	// Purchase/grants here are QA-only inventory seeding, with real transaction API for each tested action.
	s.Economy.Bag[r.EggItem] = 20
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 30
	s.Economy.Bag[r.FlourItem] = 10
	s.Economy.Bag[r.ProduceItem(r.CropApple)] = 20
	if !s.Ship(r.EggItem, 2) {
		t.Fatal("initial ship")
	}
	s.Advance(r.Day)
	if s.Economy.LatestReceipt == nil {
		t.Fatal("actual receipt")
	}
	// Day 7 at 09:00: live stall/fair with active escrow and pinned resident order.
	s.Advance(6*r.Day + 540 - s.Minutes)
	rtVenue(t, s, r.PlayerStallVenue)
	if !s.EnterTownMarket(r.MarketStallMode) {
		t.Fatal("stall open venue")
	}
	rtMarket(t, s, r.MarketRequest{Action: r.MarketDepositGoods, Slot: 0, Quantity: 10, Item: r.ProduceItem(r.CropWheat), Percent: 100})
	rtMarket(t, s, r.MarketRequest{Action: r.MarketOpenStall})
	rtVenue(t, s, r.ProduceFairVenue)
	if !s.EnterTownMarket(r.MarketFairMode) {
		t.Fatal("fair open venue")
	}
	rtMarket(t, s, r.MarketRequest{Action: r.MarketReserveEntry, Item: r.EggItem})
	rtMarket(t, s, r.MarketRequest{Action: r.MarketReserveEntry, Item: r.FlourItem})
	rtMarket(t, s, r.MarketRequest{Action: r.MarketSpecialOrder})
	rtBaselineWrite(t, dir, "v9-rich-market-open", s, 0)
	gardenLeave(t, s)
	// Keep an old fair escrow and unclaimed sale ledger while bag is full at closing.
	s.Advance(6*r.Day + 1019 - s.Minutes)
	if !s.Economy.PlayerStall.IsOpen || len(s.Economy.PlayerStall.Sales) == 0 || s.Economy.ProduceFair.Instances[7].Score() == 0 {
		t.Fatal("need active stall/fair with historical receipts")
	}
	rtBaselineWrite(t, dir, "v9-rich-market-open-late", s, 0)
	s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
	s.Advance(1)
	s.Economy.Bag = map[r.FarmItem]int{r.EggItem: 4, r.ProduceItem(r.CropApple): 10, r.ProduceItem(r.CropWheat): 10, r.RationItem: 10}
	if !s.Ship(r.EggItem, 3) || !s.CutFodder() {
		t.Fatal("pending ship/forage")
	}
	// Prepare one ready/one pending production job just before the next dawn.
	s.Advance(7*r.Day + 315 - s.Minutes)
	s.Player = s.Objects[mi].Door().Center()
	for range 2 {
		ticket, e := s.PreviewStationStart(mi, 1, r.CropApple, 1)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.CommitStationStart(mi, ticket); e != nil {
			t.Fatal(e)
		}
	}
	s.Advance(44)
	// Controlled codec phase witnesses. At .8 a fresh tree transitions to fruit; reap uses actual gameplay API.
	grows := []float64{0, .799999, .8, .800001, .92, 1, 1}
	idx := 0
	for y := 69; y < 100 && idx < len(grows); y++ {
		for x := 75; x < 145 && idx < len(grows); x++ {
			p := r.At(y, x)
			if !s.CanCultivate(p) {
				continue
			}
			if _, ok := s.Fields[p.ID()]; ok {
				continue
			}
			s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropApple, Moist: float64((idx % 3) * 45), Growth: grows[idx]}
			if idx == 6 {
				if s.Use(r.Reap, p, r.At(-1, 0), 0) != 1 {
					t.Fatal("actual orchard reap")
				}
			}
			idx++
		}
	}
	if idx != len(grows) {
		t.Fatal("oracle plots")
	}
	if s.Economy.LatestReceipt == nil || s.Economy.LastForageDay < 0 || s.ShipQty(r.EggItem) != 3 || s.Economy.PlayerStall == nil || s.Economy.ProduceFair == nil || s.Economy.ResidentOrders == nil || s.Warehouse == nil || s.Silo == nil || s.Forestry == nil || s.Hives == nil || len(s.ProcessingJobs(mi)) != 2 {
		t.Fatal("rich fixture lacks data")
	}
	rtBaselineWrite(t, dir, "v9-rich-before-dawn", s, 0)
	t.Logf("rich BEFORE wallet=%d shipment=%d lastPaid=%d lastForage=%d seq=%d fair=%v stallRevenue=%d silo=%d", s.Coins, s.ShipQty(r.EggItem), s.Economy.LastPaidDay, s.Economy.LastForageDay, s.Economy.TransactionSeq, s.Economy.ProduceFair.Instances, s.Economy.PlayerStall.UnclaimedCoins, s.Silo.Rations)
	s.Advance(1)
	rtBaselineWrite(t, dir, "v9-rich-after-dawn", s, 0)
	t.Logf("rich AFTER wallet=%d shipment=%d lastPaid=%d lastForage=%d seq=%d receipt=%+v", s.Coins, s.ShipQty(r.EggItem), s.Economy.LastPaidDay, s.Economy.LastForageDay, s.Economy.TransactionSeq, s.Economy.LatestReceipt)
}
func TestMaiRealtimeBaselineFixtures(t *testing.T) {
	dir := os.Getenv("MAI_REALTIME_FIXTURES")
	if dir == "" {
		t.Skip("local synthetic fixtures only")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	fx.Activate(t)
	for v := 1; v <= 8; v++ {
		s := hiveLegacyFixture(t, v)
		slots := 26
		if v >= 7 {
			slots = 27
		}
		rtBaselineWrite(t, dir, fmt.Sprintf("legacy-v%d", v), s, slots)
	}
	// Codec witness for the otherwise unrepresentable first care-day -1.
	// Seed/forage entitlement is already consumed, shipment pending, but no dawn reward yet.
	first := r.New()
	first.Minutes = 359
	first.Economy.LastPaidDay = -1
	first.Economy.LastForageDay = -2
	if !first.CutFodder() || first.Economy.LastForageDay != -1 {
		t.Fatal("first-day forage")
	}
	first.Economy.Bag[r.EggItem] = 2
	if !first.Ship(r.EggItem, 2) {
		t.Fatal("first-day shipping")
	}
	rtBaselineWrite(t, dir, "legacy-v1-first-careday-minus1", first, 26)
	v9, _, _ := hiveCodecFixture(t, 8)
	rtBaselineWrite(t, dir, "legacy-v9-codec", v9, 0)
	// Exact old raw V1 economy backup witness; prior backup must not be overwritten by V10.
	raw := penSaveFileBytes(t, filepath.Join(dir, "legacy-v1.json"))
	var obj map[string]json.RawMessage
	if e := json.Unmarshal(raw, &obj); e != nil {
		t.Fatal(e)
	}
	delete(obj, "farmEconomy")
	old, _ := json.Marshal(obj)
	old = append(old, '\n')
	if e := os.WriteFile(filepath.Join(dir, "legacy-v1-pre-farm-economy.json"), old, 0600); e != nil {
		t.Fatal(e)
	}
	oldSlot := filepath.Join(dir, "legacy-v1-pre-farm-economy.json")
	if got, _, e := OpenRiverObserved(oldSlot); e != nil || !got.LegacyEconomyLoaded {
		t.Fatal("pre-economy backup", e)
	}
	t.Logf("legacy V1 pre-economy raw backup SHA256=%x", sha256.Sum256(old))
	rtRich(t, dir)
}

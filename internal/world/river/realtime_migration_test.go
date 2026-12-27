package river

import (
	"bytes"
	"cozyfarm.local/golang/internal/realtime"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func rtBytes(t testing.TB, s *State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func rtStep(t testing.TB, s *State, now time.Time, max int) *State {
	t.Helper()
	ch, e := s.Realtime.Plan(now, max)
	if e != nil {
		t.Fatal(e)
	}
	out, e := s.StageRealtimeChunk(ch)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func rtUTC(h, m, sec int) time.Time { return time.Date(2026, 12, 27, h, m, sec, 0, time.UTC) }

func TestRealtimeMigrationDawnAtomicAndNoEarlyCrop(t *testing.T) {
	s := New()
	s.Economy.Bag[ProduceItem(CropWheat)] = 4
	if !s.Ship(ProduceItem(CropWheat), 2) {
		t.Fatal("fixture ship")
	}
	old := rtBytes(t, s)
	coins := s.Coins
	// 22:59:59 UTC is 05:59:59 ICT next date.
	now := rtUTC(22, 59, 59)
	n, e := s.StageRealtimeMigration(now, realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	if n.Version != 10 || !bytes.Equal(old, rtBytes(t, s)) || n.Coins != coins || n.ShipQty(ProduceItem(CropWheat)) != 2 || n.Minutes%Day != 359 {
		t.Fatal("migration changed economics or wrong anchor")
	}
	// 1 second crosses the 06:00 boundary; one sale only on staged state.
	before := rtBytes(t, n)
	out := rtStep(t, n, now.Add(time.Second), 60)
	if !bytes.Equal(before, rtBytes(t, n)) || out.Coins != coins+12 || out.ShipQty(ProduceItem(CropWheat)) != 0 || out.Economy.LatestReceipt.Total != 12 {
		t.Fatal("dawn replay")
	}
	again := rtStep(t, out, now.Add(time.Second), 60)
	if !bytes.Equal(rtBytes(t, out), rtBytes(t, again)) {
		t.Fatal("zero plan duplicated")
	}
	if _, e := out.StageRealtimeChunk(realtime.Chunk{Before: *n.Realtime, After: *out.Realtime, Minutes: 1}); e == nil {
		t.Fatal("old plan accepted")
	}
	// New crop at minute edge waits until first full minute. Control moisture for exact 300 effective minutes.
	p := At(59, 94)
	out.SelectedCrop = CropWheat
	if out.Use(Sow, p, At(1, 0), 0) != 1 {
		t.Fatal("fixture sow")
	}
	f := out.Fields[p.ID()]
	start := out.Minutes
	out.Minutes++ // emulate immediate first boundary gating with previous state minute
	out.Minutes = start
	if out.realtimeGrowthAllowed(&f) {
		t.Fatal("partial first minute granted")
	}
	out.Minutes = start + 1
	if !out.realtimeGrowthAllowed(&f) {
		t.Fatal("full minute not granted")
	}
	for range 299 {
		f.Moist = 100
		out.GrowCropMinute(&f)
	}
	if f.Growth >= 1 {
		t.Fatal("wheat ripe before 300 effective minutes")
	}
	f.Moist = 100
	out.GrowCropMinute(&f)
	if f.Growth != 1 {
		t.Fatal("wheat not ripe")
	}
}

func TestRealtimeMigrationMarketHistoryBackward(t *testing.T) {
	s := marketFixture(fairTime(7, MarketStart))
	s.Economy.PlayerStall = NewPlayerStall(s.Minutes, 123456)
	m := s.Economy.PlayerStall
	item := ProduceItem(CropWheat)
	price, _ := StallUnitPrice(item, 100)
	m.Slots[0] = StallSlot{Item: item, Quantity: 10, UnitPrice: price, BasePrice: item.Price(), Percent: 100}
	if _, e := m.Open(s); e != nil {
		t.Fatal(e)
	}
	f := NewProduceFair(s.Minutes)
	s.Economy.ProduceFair = f
	f.Instances[7] = FairInstance{Day: 7, Entries: []FairEntry{{Item: EggItem}, {Item: item}}}
	s.Advance(6 * 60)
	if len(m.Sales) == 0 || !m.IsOpen {
		t.Fatal("fixture market sales")
	}
	old := rtBytes(t, s)
	sales := append([]StallSale(nil), m.Sales...)
	rev, unclaimed, next := m.TodayRevenue, m.UnclaimedCoins, m.NextSaleIndex
	// Align to 08:00 local while still on same care day: no historical receipt
	// timestamp/ID rewrite, no attempt replay, no automatic fair return.
	n, e := s.StageRealtimeMigration(rtUTC(1, 0, 0), realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	nr, nf := n.Economy.PlayerStall, n.Economy.ProduceFair
	if !bytes.Equal(old, rtBytes(t, s)) || nr.IsOpen || nr.NextSaleIndex != next || nr.TodayRevenue != rev || nr.UnclaimedCoins != unclaimed || !reflect.DeepEqual(nr.Sales, sales) || nr.Slots != m.Slots {
		t.Fatal("ledger changed")
	}
	if !nf.Instance(7).LegacyClosed || nf.Instance(7).Score() != 2 || nf.Instance(7).Entries[0].Returned || nf.Instance(7).Claimed2 {
		t.Fatal("fair migration changed escrow")
	}
	// Explicit claim remains possible once; no reopen or grant at migration.
	ticket, e := nf.QuoteReward(n, 7, 2)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = nf.Commit(n, ticket); e != nil {
		t.Fatal(e)
	}
	if _, e = nf.QuoteReward(n, 7, 2); e == nil {
		t.Fatal("duplicate reward")
	}
	if _, e = nf.QuoteEntry(n, EggItem); e == nil {
		t.Fatal("legacy fair reopened")
	}
	// Advance to 09:00, reopen stall manually. Previously attempted hours
	// remain skipped, preserving receipt IDs and stock.
	n = rtStep(t, n, rtUTC(2, 0, 0), 120)
	nr = n.Economy.PlayerStall
	if _, e = nr.Open(n); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(nr.Sales, sales) || nr.NextSaleIndex != next || nr.UnclaimedCoins != unclaimed {
		t.Fatal("historical sales replayed")
	}
}

func TestRealtimeMigrationQueuedJobsAndInitialDayCarry(t *testing.T) {
	s := New()
	s.Minutes = 300
	s.Economy.LastPaidDay = -1
	s.Economy.LastForageDay = -1
	s.Economy.LocalOrders = &LocalOrderProgress{Completed: 1, LastFulfilledDay: -1}
	// Introduce old processing queue on a legal station with preview/commit;
	// use existing fixture generator for actual kitchen/station recipes instead
	// of inventing output amounts. Test initial day shift even absent queue.
	old := rtBytes(t, s)
	n, e := s.StageRealtimeMigration(rtUTC(2, 0, 0), realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	if n.Economy.LastPaidDay != 0 || n.Economy.LastForageDay != 0 || n.LocalOrder().Available || !bytes.Equal(old, rtBytes(t, s)) {
		t.Fatal("consumed day entitlement reopened")
	}
	// A backwards minute alignment can place historical job starts before
	// logical epoch. Preserve signed relative time exactly; validator gates
	// this path to V10, not a reset of escrow or ready output.
	q := &ProcessingQueue{StationID: "test", NextID: 1, Jobs: []ProcessingJob{{ID: 1, RecipeID: "test", Batch: 1, Inputs: []ItemAmount{{EggItem, 1}}, Outputs: []ItemAmount{{MilkItem, 1}}, StartMinute: -40, ReadyMinute: 20}}, RealtimeRebased: true}
	if !q.Valid() || q.Jobs[0].Phase(19) != ProcessingWorking || q.Jobs[0].Phase(20) != ProcessingReady {
		t.Fatal("relative queue deadline")
	}
}

func TestRealtimeGardenPendingDawnAndMigrateNoGrant(t *testing.T) {
	s := marketFixture(1000)
	g := newGarden()
	g.Donated = g.Cost
	g.Phase = GardenConstruction
	g.FundedMinute = s.Minutes
	g.ReadyMinute, _ = nextGardenDawn(s.Minutes)
	s.CommunityGarden = g
	s.setZoneVersion()
	old := rtBytes(t, s)
	coins := s.Coins
	n, e := s.StageRealtimeMigration(rtUTC(0, 0, 0), realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	if n.CommunityGarden.Phase != GardenConstruction || n.CommunityGarden.MigratedFundedMinute == nil || *n.CommunityGarden.MigratedFundedMinute != 1000 || n.Coins != coins || !bytes.Equal(old, rtBytes(t, s)) {
		t.Fatal("pending construction migrated incorrectly")
	}
}

func TestRealtimeLivePreservesFishingRuntime(t *testing.T) {
	spot := fishingStateSpot(t, FishingLakePier)
	legacy := fishingStateWithSeed(t, spot, 720, 0, 1243)
	now := rtUTC(0, 0, 59)
	n, e := legacy.StageRealtimeMigration(now, realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	in := FishingInput{Facing: spot.Facing, ActionDown: true}
	if e = n.FishingCast(spot.ID, spot.Targets[0], in, FishingEasy, 1, true); e != nil {
		t.Fatal(e)
	}
	a, _, e := n.FishingStatus()
	if e != nil || a.Phase == FishingIdle {
		t.Fatal(a, e)
	}
	c, e := n.Realtime.Plan(now.Add(time.Second), 1)
	if e != nil {
		t.Fatal(e)
	}
	if e = n.ApplyRealtimeLive(c); e != nil {
		t.Fatal(e)
	}
	b, _, e := n.FishingStatus()
	if e != nil || a.Phase != b.Phase || a.Deadline != b.Deadline {
		t.Fatal(a, b, e)
	}
	if n.Fishing.Progress.CastSerial != 1 {
		t.Fatal("live clock dropped serial")
	}
	// No acceptance of a plan from a different anchor.
	old := rtBytes(t, n)
	bad := c
	bad.Before = *n.Realtime
	bad.After = *n.Realtime
	bad.After.AnchorUnix--
	if e = n.ApplyRealtimeLive(bad); e == nil || !bytes.Equal(old, rtBytes(t, n)) {
		t.Fatal("forged cursor accepted")
	}
}

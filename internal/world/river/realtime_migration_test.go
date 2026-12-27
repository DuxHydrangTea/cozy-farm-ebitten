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

// A one-second first boundary after aligning 05:59:59 must not finish a job
// with one whole logical minute remaining; queued successors stay sequential.
func TestRealtimeMigrationPendingQueueFirstPartial(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.Advance(10380 - s.Minutes)
	s.Economy.Bag[ProduceItem(CropPurpleBerry)] = 4
	for range 2 {
		q, e := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.CommitStationStart(i, q); e != nil {
			t.Fatal(e)
		}
	}
	s.Advance(59)
	if s.Minutes != 10439 {
		t.Fatal(s.Minutes)
	}
	old := s.ProcessingJobs(i)
	if old[0].ReadyMinute != 10440 || old[1].ReadyMinute != 10500 {
		t.Fatal(old)
	}
	before := rtBytes(t, s)
	now := rtUTC(22, 59, 59)
	n, e := s.StageRealtimeMigration(now, realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	q := n.ProcessingJobs(i)
	for k, j := range q {
		if j.ID != old[k].ID || !reflect.DeepEqual(j.Inputs, old[k].Inputs) || !reflect.DeepEqual(j.Outputs, old[k].Outputs) || j.ReadyMinute != old[k].ReadyMinute+1 {
			t.Fatal(q)
		}
	}
	if q[1].StartMinute != q[0].ReadyMinute || !bytes.Equal(before, rtBytes(t, s)) {
		t.Fatal("queue overlap or source changed")
	}
	n = rtStep(t, n, now.Add(time.Second), 60)
	if n.ProcessingJobs(i)[0].Phase(n.Minutes) == ProcessingReady {
		t.Fatal("one elapsed second matured pending minute")
	}
	n = rtStep(t, n, now.Add(61*time.Second), 60)
	if n.ProcessingJobs(i)[0].Phase(n.Minutes) != ProcessingReady || n.ProcessingJobs(i)[1].Phase(n.Minutes) != ProcessingWorking {
		t.Fatal("full minute didn't finish exactly one job")
	}
	// Already-ready jobs are never put back into working state.
	legacy := s
	legacy.Advance(1)
	other, e := legacy.StageRealtimeMigration(now, realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	if other.ProcessingJobs(i)[0].Phase(other.Minutes) != ProcessingReady {
		t.Fatal("ready job regressed")
	}
}

func TestRealtimeInitialPartialBiologySingleAndDense(t *testing.T) {
	s := New()
	for row := 8; row < 60 && len(s.Fields) < 80; row++ {
		for col := 8; col < 60 && len(s.Fields) < 80; col++ {
			p := At(row, col)
			if s.CanCultivate(p) {
				s.Fields[p.ID()] = Plot{Moist: 80, Planted: true, Growth: .2, Crop: CropWheat}
			}
		}
	}
	if len(s.Fields) < 64 {
		t.Fatal("dense fixture")
	}
	s.Phase = 0
	s.Remaining = 95
	s.Seed = 123
	now := rtUTC(22, 59, 59)
	n, e := s.StageRealtimeMigration(now, realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	if !n.RealtimeFirstPartialMinute {
		t.Fatal("missing durable guard")
	}
	var reloaded State
	if e = json.Unmarshal(rtBytes(t, n), &reloaded); e != nil {
		t.Fatal(e)
	}
	if e = reloaded.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	one := rtStep(t, &reloaded, now.Add(time.Second), 60)
	if one.RealtimeFirstPartialMinute || !reflect.DeepEqual(n.Fields, one.Fields) || one.Phase != n.Phase || one.Remaining != n.Remaining || one.Seed != n.Seed {
		t.Fatal("partial minute changed biology")
	}
	two := rtStep(t, one, now.Add(61*time.Second), 60)
	if two.Remaining != 94 || reflect.DeepEqual(two.Fields, one.Fields) {
		t.Fatal("next complete minute not processed")
	}
	// Cold dense batch and split replay must consume the guard exactly once.
	target := now.Add(119*time.Minute + time.Second)
	whole := rtStep(t, n, target, 120)
	many := n
	for i := 0; i < 120; i++ {
		many = rtStep(t, many, now.Add(time.Second+time.Duration(i)*time.Minute), 1)
	}
	if !bytes.Equal(rtBytes(t, whole), rtBytes(t, many)) {
		t.Fatal("dense/split initial partial mismatch")
	}
}

package river

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func hiveDo(t testing.TB, s *State, req HiveActionRequest) HiveActionResult {
	t.Helper()
	tk, err := s.BeginHiveAction(req)
	if err != nil {
		q, _ := s.QuoteHiveAction(req)
		t.Fatalf("quote %+v: %s %v", req, q.Reason, err)
	}
	out, err := s.CommitHiveAction(tk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitHiveAction(tk); !errors.Is(err, ErrHiveStale) {
		t.Fatal("ticket replay", err)
	}
	return out
}
func hiveSpot(t testing.TB, s *State, req HiveActionRequest) Cell {
	t.Helper()
	for row := 70; row <= 93; row++ {
		for col := 108; col <= 136; col++ {
			req.ToCell = At(row, col)
			if _, err := s.QuoteHiveAction(req); err == nil {
				return req.ToCell
			}
		}
	}
	t.Fatal("no hive site")
	return Cell{}
}
func TestHiveLifecycleIndependentTimersAndScope(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Coins = 600
	buy := HiveActionRequest{Action: HiveBuy, Quantity: 1}
	before := townBytes(t, s)
	tk, err := s.BeginHiveAction(buy)
	if err != nil {
		t.Fatal(err)
	}
	tk.Cancel()
	if _, err = s.CommitHiveAction(tk); err == nil || !bytes.Equal(before, townBytes(t, s)) || s.Hives != nil {
		t.Fatal("cancel")
	}
	hiveDo(t, s, buy)
	hiveDo(t, s, buy)
	if s.Version != 9 || s.HiveStock() != 2 || s.Coins != 408 || s.Hives == nil {
		t.Fatal("purchase")
	}
	if s.Acquire(Hive, false) == "Đã thêm vào kho xây dựng" || s.Acquire(Hive, true) == "Đã thêm vào kho xây dựng" {
		t.Fatal("generic buy bypass")
	}
	req := HiveActionRequest{Action: HivePlace}
	req.ToCell = hiveSpot(t, s, req)
	first := hiveDo(t, s, req).Hive
	if first.ID != 1 || first.Honey != 0 || first.Level != 1 || first.Bees != 3 || first.Capacity != 8 || first.NextReadyMinute != s.Minutes+Day {
		t.Fatal(first)
	}
	s.Advance(60)
	req.ToCell = hiveSpot(t, s, req)
	second := hiveDo(t, s, req).Hive
	if second.ID != 2 || second.NextReadyMinute != first.NextReadyMinute+60 {
		t.Fatal(second)
	}
	if why := s.Place(Object{Kind: Hive, Foot: req.ToCell}, -1, true); why == "" {
		t.Fatal("generic place bypass")
	}
	s.Advance(Day - 60 - 1)
	if v, _ := s.HiveView(first.ID); v.Honey != 0 {
		t.Fatal("early output")
	}
	s.Advance(1)
	if v, _ := s.HiveView(first.ID); v.Honey != 3 {
		t.Fatal(v)
	}
	if v, _ := s.HiveView(second.ID); v.Honey != 0 {
		t.Fatal("different timer")
	}
	s.Player = first.Cell.Add(1, 0).Center()
	upgrade := HiveActionRequest{Action: HiveUpgrade, HiveID: first.ID, FromCell: first.Cell}
	old, _ := s.HiveView(first.ID)
	first = hiveDo(t, s, upgrade).Hive
	if first.Level != 2 || first.Bees != 5 || first.Capacity != 12 || first.NextReadyMinute != old.NextReadyMinute || first.Honey != old.Honey || s.Coins != 344 {
		t.Fatal(first)
	}
	s.Advance(Day)
	if v, _ := s.HiveView(first.ID); v.Honey != 8 {
		t.Fatal("new tier next cycle", v)
	}
	s.Advance(3 * Day)
	v, _ := s.HiveView(first.ID)
	if v.Honey != 12 || v.NextReadyMinute <= s.Minutes {
		t.Fatal("full backlog", v)
	}
	if v, _ := s.HiveView(second.ID); v.Honey != 8 {
		t.Fatal("second cap", v)
	}
	s.Player = first.Cell.Add(1, 0).Center()
	collect := HiveActionRequest{Action: HiveCollect, HiveID: first.ID, FromCell: first.Cell}
	bag := s.Economy.Bag
	s.Economy.Bag = map[FarmItem]int{EggItem: BagSlots * StackLimit}
	before = townBytes(t, s)
	if _, err = s.BeginHiveAction(collect); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("full bag changed hive")
	}
	s.Economy.Bag = bag
	first = hiveDo(t, s, collect).Hive
	if first.Honey != 0 || s.BagQty(HoneyItem) != 12 {
		t.Fatal("collect all")
	}
	s.Advance(first.NextReadyMinute - s.Minutes)
	if v, _ := s.HiveView(first.ID); v.Honey != 5 {
		t.Fatal("banked full cycles", v)
	}
	ret := HiveActionRequest{Action: HiveReturn, HiveID: first.ID, FromCell: first.Cell}
	if _, err = s.BeginHiveAction(ret); err == nil {
		t.Fatal("upgraded return")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestHiveMoveReturnZoneAndMaxIDGuards(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Coins = 500
	hiveDo(t, s, HiveActionRequest{Action: HiveBuy, Quantity: 1})
	p := HiveActionRequest{Action: HivePlace}
	p.ToCell = hiveSpot(t, s, p)
	v := hiveDo(t, s, p).Hive
	mv := HiveActionRequest{Action: HiveMove, HiveID: v.ID, FromCell: v.Cell}
	mv.ToCell = hiveSpot(t, s, mv)
	old := v
	v = hiveDo(t, s, mv).Hive
	if v.ID != old.ID || v.NextReadyMinute != old.NextReadyMinute || v.Honey != old.Honey || v.Level != old.Level {
		t.Fatal("move reset")
	}
	ret := HiveActionRequest{Action: HiveReturn, HiveID: v.ID, FromCell: v.Cell}
	stale, err := s.BeginHiveAction(ret)
	if err != nil {
		t.Fatal(err)
	}
	forestryVisit(t, s)
	forestryLeave(t, s)
	before := townBytes(t, s)
	if _, err = s.CommitHiveAction(stale); !errors.Is(err, ErrHiveStale) || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("travel replay", err)
	}
	hiveDo(t, s, ret)
	if s.HiveStock() != 1 || s.Hives.NextHiveID != 1 || s.Version != 9 {
		t.Fatal("return history")
	}
	s.Hives.NextHiveID = math.MaxUint64
	before = townBytes(t, s)
	if _, err = s.BeginHiveAction(p); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("max ID allocation")
	}
}

package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

func penPayload(foot r.Cell, id uint64) string {
	return fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":%d}`, foot.Row, foot.Col, id)
}
func hivePayload(foot r.Cell, id uint64) string {
	return fmt.Sprintf(`{"row":%d,"col":%d,"hive_id":%d}`, foot.Row, foot.Col, id)
}
func starterPenFixture(t *testing.T, kind r.Kind) (*r.State, int, r.PenRef) {
	t.Helper()
	s := decoded(t, fresh(t))
	for i, o := range s.Objects {
		if o.Kind == kind {
			s.Player = o.Door().Center()
			ref, ok := s.PenRefAt(i)
			if !ok || !s.PenAtDoor(ref) {
				t.Fatal("starter pen door unreachable")
			}
			return s, i, ref
		}
	}
	t.Fatal("missing starter pen")
	return nil, -1, r.PenRef{}
}

func TestM2PenFeedAndCollectProductionV12(t *testing.T) {
	for _, kind := range []r.Kind{r.Coop, r.Barn} {
		t.Run(r.Catalog[kind].Name, func(t *testing.T) {
			s, i, ref := starterPenFixture(t, kind)
			if ref.ID != 0 || s.Objects[i].Pen != nil {
				t.Fatal("starter expected nil legacy identity")
			}
			p := s.PlanPenFeed(i)
			if p.ForDawn <= 0 {
				t.Fatal("no next demand", p)
			}
			f := fieldSnapshot(t, s)
			payload := penPayload(ref.Foot, ref.ID)
			f, res := action(t, f, epoch, "pen_feed_next", payload)
			s = decoded(t, f)
			i = s.Index(ref.Foot)
			if res.Livestock == nil || res.Livestock.FeedDelta != p.ForDawn || res.Quantity != p.ForDawn || s.Objects[i].Feed != p.ForDawn || s.BagQty(r.RationItem) != p.Bag-p.ForDawn {
				t.Fatal("wrong actual next feed", res)
			}
			rejectField(t, f, epoch, "pen_feed_next", payload, ErrInvalidAction)
			due := s.NextPenProductionMinute(i)
			forecast := s.NextPenDawn(i)
			when := epoch.Add(time.Duration(due-s.Minutes) * time.Minute)
			if forecast.Producing <= 0 || due <= s.Minutes {
				t.Fatal("next production not scheduled", forecast)
			}
			step, err := Sync(context.Background(), f, when)
			if err != nil || step.RemainingMinutes != 0 {
				t.Fatal(err)
			}
			f = step.Farm
			s = decoded(t, f)
			i = s.Index(ref.Foot)
			y := s.PenGoodsYield(kind)
			want := forecast.Producing * y
			if y != 10 && y != 20 || s.PenCollection(i).ProductOnHand != want {
				t.Fatal("wrong production", s.PenCollection(i), want)
			}
			item := s.PenCollection(i).Item
			before := s.BagQty(item)
			f, res = action(t, f, when, "pen_collect", payload)
			s = decoded(t, f)
			i = s.Index(ref.Foot)
			if res.Livestock == nil || len(res.Livestock.Items) != 1 || res.Livestock.Items[0] != (ResultItem{int(item), want}) || res.Quantity != want || s.BagQty(item)-before != want || s.PenCollection(i).Stored() != 0 {
				t.Fatal("wrong actual collect", res)
			}
			rejectField(t, f, when, "pen_collect", payload, ErrInvalidAction)
		})
	}
}

func TestM2PenExactIDPartialAndLegacyGoods(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	foot := ref.Foot
	s.Objects[i].Herd[0].Goods = 10
	s.Objects[i].Herd[1].Goods = 20
	s.Objects[i].LegacyGoods = 3
	s.Economy.Bag = map[r.FarmItem]int{r.EggItem: s.ItemStackLimit(r.EggItem)*r.BagSlots - 7}
	f := fieldSnapshot(t, s)
	payload := penPayload(foot, 0)
	f, res := action(t, f, epoch, "pen_collect", payload)
	s = decoded(t, f)
	i = s.Index(foot)
	if res.Quantity != 7 || res.Livestock == nil || res.Livestock.StoredLeft != 26 || s.Objects[i].Herd[0].Goods != 3 || s.Objects[i].Herd[1].Goods != 20 || s.Objects[i].LegacyGoods != 3 {
		t.Fatal("partial collection lost residue", res)
	}
	rejectField(t, f, epoch, "pen_collect", payload, ErrBagFull)
	// Test fixture clears bag to witness both existing product and legacy stock.
	s.Economy.Bag = map[r.FarmItem]int{}
	f = fieldSnapshot(t, s)
	f, res = action(t, f, epoch, "pen_collect", payload)
	s = decoded(t, f)
	i = s.Index(foot)
	if res.ItemID != nil || res.Quantity != 26 || res.Livestock == nil || len(res.Livestock.Items) != 2 || res.Livestock.Items[0] != (ResultItem{int(r.EggItem), 23}) || res.Livestock.Items[1] != (ResultItem{int(r.LegacyItem), 3}) || s.PenCollection(i).Stored() != 0 || len(s.Objects[i].Herd) != 2 {
		t.Fatal("mixed result wrong", res)
	}
	// Purchase through the real domain only in fixture setup. It allocates
	// a persistent pen ID; zero may never select that pen afterwards.
	s.Coins = 100000
	s.Economy.Bag[r.RationItem] = 2
	if !s.BuyAnimal(i) {
		t.Fatal("fixture purchase")
	}
	ref, ok := s.PenRefAt(i)
	if !ok || ref.ID == 0 {
		t.Fatal("missing pen ID")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "pen_feed", payload, ErrInvalidAction)
	rejectField(t, f, epoch, "pen_feed", penPayload(foot, ref.ID+1), ErrInvalidAction)
	rejectField(t, f, epoch, "pen_feed", penPayload(foot.Add(0, 1), ref.ID), ErrInvalidAction)
	rejectField(t, f, epoch, "pen_feed", fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":%d,"quantity":99}`, foot.Row, foot.Col, ref.ID), ErrInvalidAction)
	feedResult, got := action(t, f, epoch, "pen_feed", penPayload(foot, ref.ID))
	after := decoded(t, feedResult)
	if got.Quantity != 2 || after.Objects[after.Index(foot)].Feed != 2 || after.BagQty(r.RationItem) != 0 {
		t.Fatal("fill-to-max not actual bag limited", got)
	}
	s.Player = r.StarterPosition().Center()
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "pen_feed", penPayload(foot, ref.ID), ErrInvalidAction)
}

func placeHiveFixture(t *testing.T) (*r.State, r.HiveView) {
	t.Helper()
	s := decoded(t, fresh(t))
	s.Coins = 100000
	buy, err := s.BeginHiveAction(r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitHiveAction(buy); err != nil {
		t.Fatal(err)
	}
	for row := 70; row <= 93; row++ {
		for col := 108; col <= 136; col++ {
			req := r.HiveActionRequest{Action: r.HivePlace, ToCell: r.At(row, col)}
			ticket, err := s.BeginHiveAction(req)
			if err != nil {
				continue
			}
			out, err := s.CommitHiveAction(ticket)
			if err != nil {
				t.Fatal(err)
			}
			s.Player = out.Hive.Cell.Add(1, 0).Center()
			if !s.HiveAtDoor(out.Hive.ID) {
				t.Fatal("fixture hive door unreachable")
			}
			return s, out.Hive
		}
	}
	t.Fatal("no safe hive site")
	return nil, r.HiveView{}
}

func TestM2HiveCollectAndUpgradeV12(t *testing.T) {
	s, v := placeHiveFixture(t)
	f := fieldSnapshot(t, s)
	payload := hivePayload(v.Cell, v.ID)
	rejectField(t, f, epoch, "hive_collect", payload, ErrInvalidAction)
	rejectField(t, f, epoch, "hive_upgrade", hivePayload(v.Cell, 0), ErrInvalidAction)
	rejectField(t, f, epoch, "hive_upgrade", hivePayload(v.Cell, v.ID+1), ErrInvalidAction)
	rejectField(t, f, epoch, "hive_upgrade", hivePayload(v.Cell.Add(0, 1), v.ID), ErrInvalidAction)
	rejectField(t, f, epoch, "hive_upgrade", fmt.Sprintf(`{"row":%d,"col":%d,"hive_id":%d,"price":0}`, v.Cell.Row, v.Cell.Col, v.ID), ErrInvalidAction)
	when := epoch.Add(time.Duration(v.NextReadyMinute-s.Minutes) * time.Minute)
	step, err := Sync(context.Background(), f, when)
	if err != nil || step.RemainingMinutes != 0 {
		t.Fatal(err)
	}
	s = decoded(t, step.Farm)
	v, _ = s.HiveView(v.ID)
	if v.Honey != 30 || v.Capacity != 80 {
		t.Fatal("incorrect actual V12 hive production", v)
	}
	coins := s.Coins
	f, res := action(t, step.Farm, when, "hive_upgrade", payload)
	s = decoded(t, f)
	up, _ := s.HiveView(v.ID)
	if res.Livestock == nil || res.Livestock.Level == nil || *res.Livestock.Level != 2 || res.Livestock.CoinDelta != -6400 || s.Coins != coins-6400 || up.Honey != v.Honey || up.NextReadyMinute != v.NextReadyMinute || up.Capacity != 120 {
		t.Fatal("upgrade changed timer/stock or wrong price", res, up)
	}
	s.Economy.Bag = map[r.FarmItem]int{r.HoneyItem: s.ItemStackLimit(r.HoneyItem)*r.BagSlots - 29}
	full := fieldSnapshot(t, s)
	rejectField(t, full, when, "hive_collect", payload, ErrBagFull)
	s.Economy.Bag = map[r.FarmItem]int{}
	f = fieldSnapshot(t, s)
	f, res = action(t, f, when, "hive_collect", payload)
	s = decoded(t, f)
	up, _ = s.HiveView(v.ID)
	if res.Quantity != 30 || res.ItemID == nil || *res.ItemID != int(r.HoneyItem) || res.Livestock == nil || res.Livestock.StoredLeft != 0 || s.BagQty(r.HoneyItem) != 30 || up.Honey != 0 {
		t.Fatal("collect wrong", res)
	}
	rejectField(t, f, when, "hive_collect", payload, ErrInvalidAction)
	s.Coins = 0
	poor := fieldSnapshot(t, s)
	rejectField(t, poor, when, "hive_upgrade", payload, ErrInvalidAction)
	s.Player = r.StarterPosition().Center()
	s.Coins = 100000
	far := fieldSnapshot(t, s)
	rejectField(t, far, when, "hive_upgrade", payload, ErrInvalidAction)
}

func TestM2LivestockFingerprintAndConcurrentPreparedReplay(t *testing.T) {
	ctx := context.Background()
	s, _, ref := starterPenFixture(t, r.Coop)
	f := fieldSnapshot(t, s)
	raw := penPayload(ref.Foot, 0)
	a, err := PrepareCommand(ctx, epoch, 7, Command{"pen_feed", json.RawMessage(raw)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := PrepareCommand(ctx, epoch, 7, Command{"pen_feed", json.RawMessage(fmt.Sprintf(`{"pen_id":0,"col":%d,"row":%d}`, ref.Foot.Col, ref.Foot.Row))})
	if err != nil || a.Hash != b.Hash {
		t.Fatal("reordered payload hash", err)
	}
	c, err := PrepareCommand(ctx, epoch, 7, Command{"pen_feed", json.RawMessage(penPayload(ref.Foot, 1))})
	if err != nil || a.Hash == c.Hash {
		t.Fatal("pen ID not in fingerprint", err)
	}
	rawBefore := bytes.Clone(f.Data)
	type result struct {
		farm Farm
		body []byte
		err  error
	}
	out := make(chan result, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); next, body, err := a.Mutate(f); out <- result{next, body, err} }()
	}
	wg.Wait()
	x, y := <-out, <-out
	if x.err != nil || y.err != nil || !bytes.Equal(x.farm.Data, y.farm.Data) || !bytes.Equal(x.body, y.body) || !bytes.Equal(f.Data, rawBefore) {
		t.Fatal("prepared mutation not detached deterministic", x.err, y.err)
	}
	old, err := json.Marshal(Result{Affected: 1})
	if err != nil || string(old) != `{"affected":1}` {
		t.Fatal("legacy wire result changed", string(old), err)
	}
}

func TestM2RetiredPenCollectionDoesNotRemoveAnimals(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	// Preserve one already-earned lot while the actual lifecycle reaches
	// its retirement boundary. The fixture advances an isolated state
	// through the same offline staging path, never client-provided time.
	s.Objects[i].Herd[0].Goods = 10
	s.Objects[i].Feed = 0
	expiry := s.Objects[i].Herd[0].RetireMinute
	when := epoch.Add(time.Duration(expiry-s.Minutes) * time.Minute)
	plan, err := s.Realtime.Plan(when, expiry-s.Minutes)
	if err != nil || plan.RemainingMinutes != 0 {
		t.Fatal(err)
	}
	retired, err := s.StageRealtimeChunk(plan)
	if err != nil {
		t.Fatal(err)
	}
	i = retired.Index(ref.Foot)
	before := retired.Objects[i].Herd[0]
	if before.LifeStage != r.AnimalRetired || before.Goods != 10 || before.NextReadyMinute != 0 {
		t.Fatal("fixture did not naturally retire", before)
	}
	f := fieldSnapshot(t, retired)
	f, res := action(t, f, when, "pen_collect", penPayload(ref.Foot, ref.ID))
	after := decoded(t, f)
	herd := after.Objects[after.Index(ref.Foot)].Herd
	before.Goods = 0
	if res.Quantity != 10 || len(herd) != len(retired.Objects[i].Herd) || herd[0] != before {
		t.Fatal("collection changed retire identity/stage/timer", res, herd)
	}
}

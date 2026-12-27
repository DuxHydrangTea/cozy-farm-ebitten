package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestM2PenBuyExactLegacyAndCapacity(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	s.Coins = 100000
	original := slices.Clone(s.Objects[i].Herd)
	f := fieldSnapshot(t, s)
	target := penPayload(ref.Foot, 0)
	price := s.PenAnimalPrice(r.Coop)
	if price != 3600 {
		t.Fatal(price)
	}
	f, res := action(t, f, epoch, "pen_buy", target)
	s = decoded(t, f)
	i = s.Index(ref.Foot)
	o := s.Objects[i]
	if res.Pen == nil || res.Pen.PenID == 0 || res.Pen.CoinsDelta != -price || res.Pen.Herd != len(original)+1 || !slices.Equal(o.Herd[:len(original)], original) || o.Herd[len(original)].LifeStage != r.AnimalJuvenile || res.Pen.AnimalID != s.NextAnimal {
		t.Fatal("purchase incorrect", res)
	}
	rejectField(t, f, epoch, "pen_buy", target, ErrInvalidAction)
	id := res.Pen.PenID
	target = penPayload(ref.Foot, id)
	rejectField(t, f, epoch, "pen_buy", penPayload(ref.Foot, id+1), ErrInvalidAction)
	rejectField(t, f, epoch, "pen_buy", fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":%d,"price":0}`, ref.Foot.Row, ref.Foot.Col, id), ErrInvalidAction)
	for len(s.Objects[i].Herd) < res.Pen.Capacity {
		f, res = action(t, f, epoch, "pen_buy", target)
		s = decoded(t, f)
		i = s.Index(ref.Foot)
	}
	rejectField(t, f, epoch, "pen_buy", target, ErrInvalidAction)
	rejectField(t, f, epoch, "pen_upgrade", target, ErrInvalidAction) // standard cannot upgrade
	s.Player = r.StarterPosition().Center()
	rejectField(t, fieldSnapshot(t, s), epoch, "pen_buy", target, ErrInvalidAction)
}
func TestM2PenConvertPreservesHerdAndRequiresConfirmation(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	// Prepare the known legal conversion region from the shipped registry.
	// Remove seeded noninteractive clutter from this synthetic test state only.
	objects := s.Objects[:0]
	for _, o := range s.Objects {
		if !o.Kind.Interactive() && o.Foot.Row >= 51 && o.Foot.Row <= 73 && o.Foot.Col >= 94 && o.Foot.Col <= 116 {
			continue
		}
		objects = append(objects, o)
	}
	s.Objects = objects
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	i = s.Index(ref.Foot)
	s.Objects[i].Feed = 6
	s.Objects[i].Herd[0].Goods = 10
	ref, _ = s.PenRefAt(i)
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 5
	// Choose a real door approach on which conversion is legal (the preview
	// may relocate the pen and add rails while preserving the player's exit).
	door := s.Objects[i].Door()
	found := false
	for _, p := range []r.Cell{door, door.Add(1, 0), door.Add(0, -1), door.Add(0, 1)} {
		s.Player = p.Center()
		if !s.Fits(s.Player) || !s.PenAtDoor(ref) {
			continue
		}
		if _, reason := s.PreviewPenConversion(ref); reason == r.PenReady {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no genuine conversion stance")
	}
	old := s.Objects[i]
	herd := slices.Clone(old.Herd)
	plan, reason := s.PreviewPenConversion(ref)
	if reason != r.PenReady {
		t.Fatal(reason)
	}
	f := fieldSnapshot(t, s)
	payload := protocol.PenConvertPayload{Row: old.Foot.Row, Col: old.Foot.Col, PenID: ref.ID}
	rejectField(t, f, epoch, "pen_convert", buildJSON(t, payload), ErrInvalidAction)
	payload.Confirm = true
	f, res := action(t, f, epoch, "pen_convert", buildJSON(t, payload))
	s = decoded(t, f)
	n := s.Objects[s.Index(plan.ProposedFoot)]
	if res.Pen == nil || res.Pen.PenID == 0 || res.Pen.Mode != int(r.PenCustom) || res.Pen.FenceDelta != -plan.RequiredFence || res.Pen.GateDelta != -plan.RequiredGate || n.Feed != old.Feed || !slices.Equal(n.Herd, herd) || res.Pen.Stored != 10 || res.Pen.CoinsDelta != 0 {
		t.Fatal("conversion lost payload or cost", res)
	}
	rejectField(t, f, epoch, "pen_convert", buildJSON(t, payload), ErrInvalidAction)
}

func TestM2PenUpgradeRealCustomTierAndNoHerdLoss(t *testing.T) {
	s := decoded(t, fresh(t))
	// Same validated closed pasture rectangle from the M2 building regression.
	objs := s.Objects[:0]
	for _, o := range s.Objects {
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			continue
		}
		objs = append(objs, o)
	}
	s.Objects = objs
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Stock[r.Coop] = 1
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 10
	foot, gate := r.At(76, 122), r.At(87, 122)
	o, ok := s.NewCustomPenObject(r.Coop, foot)
	if !ok || s.Place(o, -1, true) != "" {
		t.Fatal("custom coop")
	}
	if why := s.Place(r.Object{Kind: r.Gate, Foot: gate}, -1, true); why != "" {
		t.Fatal(why)
	}
	for row := 72; row <= 87; row++ {
		for col := 112; col <= 132; col++ {
			p := r.At(row, col)
			if (row == 72 || row == 87 || col == 112 || col == 132) && p != gate {
				if why := s.Place(r.Object{Kind: r.Fence, Foot: p}, -1, true); why != "" {
					t.Fatal(p, why)
				}
			}
		}
	}
	i := s.Index(foot)
	s.Player = s.Objects[i].Door().Center()
	ref, ok := s.PenRefAt(i)
	if !ok || !s.PenAtDoor(ref) {
		t.Fatal("custom pen entrance")
	}
	s.Coins = 100000
	s.Wood = 1000
	s.Economy.Bag[r.StoneItem] = 1000
	f := fieldSnapshot(t, s)
	payload := penPayload(foot, ref.ID)
	f, res := action(t, f, epoch, "pen_buy", payload)
	s = decoded(t, f)
	i = s.Index(foot)
	herd := slices.Clone(s.Objects[i].Herd)
	for level := 2; level <= 3; level++ {
		cost, ok := s.PenUpgradePrice(r.Coop, level)
		if !ok {
			t.Fatal("cost")
		}
		f, res = action(t, f, epoch, "pen_upgrade", payload)
		s = decoded(t, f)
		i = s.Index(foot)
		if res.Pen.Level != level || res.Pen.Capacity != 4*level || res.Pen.CoinsDelta != -cost.Coins || res.Pen.WoodDelta != -cost.Wood || res.Pen.StoneDelta != -cost.Stone || !slices.Equal(s.Objects[i].Herd, herd) {
			t.Fatal("upgrade", res)
		}
	}
	rejectField(t, f, epoch, "pen_upgrade", payload, ErrInvalidAction)
}
func TestM2PenRetireActualExpiryAndGoodsGuard(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	s.Objects[i].Feed = 6
	for j := range s.Objects[i].Herd {
		s.Objects[i].Herd[j].Goods = s.PenGoodsCapacity(r.Coop)
	}
	id := s.Objects[i].Herd[0].ID
	f := fieldSnapshot(t, s)
	payload := protocol.PenRetirePayload{Row: ref.Foot.Row, Col: ref.Foot.Col, PenID: ref.ID, AnimalID: id, Confirm: true}
	rejectField(t, f, epoch, "pen_retire", buildJSON(t, payload), ErrInvalidAction)
	// Real authoritative clock settlement all the way through expiration
	// in bounded chunks, not a client-supplied stage/timer.
	when := epoch.Add(time.Duration(s.Objects[i].Herd[0].RetireMinute-s.Minutes) * time.Minute)
	for {
		step, err := Sync(context.Background(), f, when)
		if err != nil {
			t.Fatal(err)
		}
		f = step.Farm
		if step.RemainingMinutes == 0 {
			break
		}
	}
	s = decoded(t, f)
	i = s.Index(ref.Foot)
	if s.Objects[i].Herd[0].LifeStage != r.AnimalRetired || s.Objects[i].Herd[0].Goods <= 0 {
		t.Fatal("actual expiry", s.Objects[i].Herd[0])
	}
	rejectField(t, f, when, "pen_retire", buildJSON(t, payload), ErrInvalidAction)
	f, _ = action(t, f, when, "pen_collect", penPayload(ref.Foot, ref.ID))
	s = decoded(t, f)
	i = s.Index(ref.Foot)
	feed, coins := s.Objects[i].Feed, s.Coins
	payload.Confirm = false
	rejectField(t, f, when, "pen_retire", buildJSON(t, payload), ErrInvalidAction)
	payload.Confirm = true
	beforeHerd := len(s.Objects[i].Herd)
	f, res := action(t, f, when, "pen_retire", buildJSON(t, payload))
	s = decoded(t, f)
	i = s.Index(ref.Foot)
	if res.Pen.AnimalID != id || res.Pen.Herd != beforeHerd-1 || s.Objects[i].Feed != feed || s.Coins != coins || res.Pen.CoinsDelta != 0 {
		t.Fatal("retirement", res)
	}
	for _, a := range s.Objects[i].Herd {
		if a.ID == id {
			t.Fatal("retired animal remains")
		}
	}
	rejectField(t, f, when, "pen_retire", buildJSON(t, payload), ErrInvalidAction)
}

func findHiveBuildSpot(t *testing.T, s *r.State, req r.HiveActionRequest, avoid r.Cell) r.Cell {
	t.Helper()
	center := r.Locate(s.Player)
	for row := center.Row - 4; row <= center.Row+4; row++ {
		for col := center.Col - 4; col <= center.Col+4; col++ {
			p := r.At(row, col)
			if p == avoid || !treeReach(s, p) {
				continue
			}
			req.ToCell = p
			if _, err := s.QuoteHiveAction(req); err == nil {
				return p
			}
		}
	}
	t.Fatal("no legal in-reach hive site")
	return r.Cell{}
}
func TestM2HiveBuyPlaceMoveReturnAndProtectedPayload(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	if s.HiveBuildCost() != 9600 {
		t.Fatal("V12 hive price")
	}
	rejectField(t, f, epoch, "hive_buy", `{"price":0}`, ErrInvalidAction)
	f, res := action(t, f, epoch, "hive_buy", `{}`)
	s = decoded(t, f)
	if res.Hive == nil || res.Hive.StockDelta != 1 || res.Hive.CoinDelta != -9600 || s.Coins != 400 || s.HiveStock() != 1 {
		t.Fatal("buy", res)
	}
	rejectField(t, f, epoch, "hive_buy", `{}`, ErrInvalidAction)
	s.Player = r.At(75, 100).Center()
	if !s.Fits(s.Player) {
		t.Fatal("stance")
	}
	p := findHiveBuildSpot(t, s, r.HiveActionRequest{Action: r.HivePlace}, r.Cell{})
	f = fieldSnapshot(t, s)
	f, res = action(t, f, epoch, "hive_place", fieldInput(p))
	s = decoded(t, f)
	id := res.Hive.HiveID
	v, ok := s.HiveView(id)
	if !ok || v.Level != 1 || v.Honey != 0 || v.Capacity != 80 || s.HiveStock() != 0 || res.Hive.StockDelta != -1 {
		t.Fatal("place", res)
	}
	q := findHiveBuildSpot(t, s, r.HiveActionRequest{Action: r.HiveMove, HiveID: id, FromCell: p}, p)
	move := protocol.HiveMovePayload{HiveID: id, From: protocol.TilePayload{Row: p.Row, Col: p.Col}, To: protocol.TilePayload{Row: q.Row, Col: q.Col}}
	bad := move
	bad.HiveID++
	rejectField(t, f, epoch, "hive_move", buildJSON(t, bad), ErrInvalidAction)
	f, res = action(t, f, epoch, "hive_move", buildJSON(t, move))
	s = decoded(t, f)
	old := v
	old.Cell = q
	v, ok = s.HiveView(id)
	if !ok || v != old || res.Hive.StockDelta != 0 {
		t.Fatal("move lost timer/payload", res)
	}
	rejectField(t, f, epoch, "hive_move", buildJSON(t, move), ErrInvalidAction)
	ret := protocol.HiveReturnPayload{Row: q.Row, Col: q.Col, HiveID: id}
	rejectField(t, f, epoch, "hive_return", buildJSON(t, ret), ErrInvalidAction)
	ret.Confirm = true
	idx := s.Index(q)
	s.Objects[idx].Hive.Honey = 30
	busy := fieldSnapshot(t, s)
	rejectField(t, busy, epoch, "hive_return", buildJSON(t, ret), ErrInvalidAction)
	// Nonempty hives are movable without clearing actual honey/time.
	rdest := findHiveBuildSpot(t, s, r.HiveActionRequest{Action: r.HiveMove, HiveID: id, FromCell: q}, q)
	moved, _ := action(t, busy, epoch, "hive_move", buildJSON(t, protocol.HiveMovePayload{HiveID: id, From: protocol.TilePayload{Row: q.Row, Col: q.Col}, To: protocol.TilePayload{Row: rdest.Row, Col: rdest.Col}}))
	vv, _ := decoded(t, moved).HiveView(id)
	if vv.Honey != 30 || vv.NextReadyMinute != v.NextReadyMinute {
		t.Fatal("busy move lost honey")
	}
	s.Objects[idx].Hive.Honey = 0
	s.Objects[idx].Hive.Level = 2
	rejectField(t, fieldSnapshot(t, s), epoch, "hive_return", buildJSON(t, ret), ErrInvalidAction)
	s.Objects[idx].Hive.Level = 1
	f = fieldSnapshot(t, s)
	f, res = action(t, f, epoch, "hive_return", buildJSON(t, ret))
	s = decoded(t, f)
	if _, ok := s.HiveView(id); ok || s.HiveStock() != 1 || s.Hives.NextHiveID != id || res.Hive.StockDelta != 1 || res.Hive.CoinDelta != 0 {
		t.Fatal("return", res)
	}
	rejectField(t, f, epoch, "hive_return", buildJSON(t, ret), ErrInvalidAction)
}

func TestM2PenHiveHashRetryAndWrongZone(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	s.Coins = 100000
	f := fieldSnapshot(t, s)
	cmd := Command{Type: "pen_buy", Payload: json.RawMessage(penPayload(ref.Foot, ref.ID))}
	p, err := PrepareCommand(context.Background(), epoch, 7, cmd)
	if err != nil {
		t.Fatal(err)
	}
	old := bytes.Clone(f.Data)
	type result struct {
		f    Farm
		body []byte
		err  error
	}
	ch := make(chan result, 3)
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() { defer wg.Done(); n, b, e := p.Mutate(f); ch <- result{n, b, e} }()
	}
	wg.Wait()
	close(ch)
	var first result
	for v := range ch {
		if v.err != nil {
			t.Fatal(v.err)
		}
		if first.f.Data == nil {
			first = v
		} else if !bytes.Equal(first.f.Data, v.f.Data) || !bytes.Equal(first.body, v.body) {
			t.Fatal("retry nondeterministic")
		}
	}
	if !bytes.Equal(old, f.Data) || len(decoded(t, first.f).Objects[i].Herd) != len(s.Objects[i].Herd)+1 {
		t.Fatal("input or candidate corrupt")
	}
	// Confirm new optional result fields don't affect old receipt JSON.
	b, _ := json.Marshal(Result{Affected: 1, Quantity: 2, Livestock: &LivestockResult{StoredLeft: 7}})
	if string(b) != `{"affected":1,"quantity":2,"livestock":{"stored_left":7}}` {
		t.Fatal(string(b))
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town transition")
	}
	town := fieldSnapshot(t, s)
	rejectField(t, town, epoch, "pen_buy", penPayload(ref.Foot, ref.ID), ErrInvalidAction)
	rejectField(t, town, epoch, "hive_buy", `{}`, ErrInvalidAction)
	rejectField(t, town, epoch, "hive_place", fieldInput(r.At(75, 100)), ErrInvalidAction)
	// In particular, invalid requested actor data never reaches the domain.
	for _, v := range []struct{ kind, raw string }{
		{"pen_retire", fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":0,"animal_id":0,"confirm":true}`, ref.Foot.Row, ref.Foot.Col)},
		{"pen_convert", fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":0,"confirm":true,"fence_stock":999}`, ref.Foot.Row, ref.Foot.Col)},
		{"hive_move", `{"hive_id":1,"from":{"row":75,"col":100},"to":{"row":75,"col":101},"honey":999}`},
		{"hive_return", `{"row":75,"col":100,"hive_id":1}`},
	} {
		rejectField(t, f, epoch, v.kind, v.raw, ErrInvalidAction)
	}
}

func TestM2HivePortableStockCap(t *testing.T) {
	s := decoded(t, fresh(t))
	s.Hives = &r.HiveState{}
	s.Stock[r.Hive] = r.MaxHiveStock - 1
	s.Coins = 100000
	f := fieldSnapshot(t, s)
	f, res := action(t, f, epoch, "hive_buy", `{}`)
	if decoded(t, f).HiveStock() != r.MaxHiveStock || res.Hive.StockDelta != 1 || res.Hive.CoinDelta != -9600 {
		t.Fatal("cap edge wrong", res)
	}
	rejectField(t, f, epoch, "hive_buy", `{}`, ErrInvalidAction)
}

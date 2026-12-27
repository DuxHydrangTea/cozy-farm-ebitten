package clientreceipt

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type receiptFixture struct {
	t  *testing.T
	f  domain.Farm
	at time.Time
}

func newReceiptFixture(t *testing.T) *receiptFixture {
	t.Helper()
	at := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	f, e := domain.NewFarm(context.Background(), at)
	if e != nil {
		t.Fatal(e)
	}
	return &receiptFixture{t, f, at}
}
func (f *receiptFixture) state() *r.State {
	f.t.Helper()
	s, e := domain.Decode(f.f)
	if e != nil {
		f.t.Fatal(e)
	}
	return s
}
func (f *receiptFixture) snapshot(s *r.State) {
	f.t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		f.t.Fatal(e)
	}
	f.f.Data = b
}
func (f *receiptFixture) run(k protocol.CommandType, p any) domain.Result {
	f.t.Helper()
	b, e := json.Marshal(p)
	if e != nil {
		f.t.Fatal(e)
	}
	next, v, e := domain.Execute(context.Background(), f.f, f.at, domain.Command{Type: string(k), Payload: b})
	if e != nil {
		f.t.Fatalf("%s: %v", k, e)
	}
	raw, e := json.Marshal(v)
	if e != nil {
		f.t.Fatal(e)
	}
	if _, e = Validate(k, b, raw); e != nil {
		f.t.Fatalf("actual %s rejected: %s (%v)", k, raw, e)
	}
	f.f = next
	return v
}
func (f *receiptFixture) place(k r.Kind) protocol.BuildingRef {
	f.t.Helper()
	s := f.state()
	s.Coins = 100000
	s.Acquire(k, false)
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: k, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" {
				continue
			}
			if s.Place(o, -1, true) != "" {
				f.t.Fatal("place preview differed")
			}
			s.Player = o.Door().Center()
			f.snapshot(s)
			actual := s.Objects[s.Index(o.Foot)]
			return protocol.BuildingRef{Kind: uint8(k), Row: o.Foot.Row, Col: o.Foot.Col, ObjectID: actual.WarehouseID}
		}
	}
	f.t.Fatal("no valid service fixture")
	return protocol.BuildingRef{}
}
func TestActualServiceReceipts(t *testing.T) {
	f := newReceiptFixture(t)
	ref := f.place(r.Silo)
	s := f.state()
	s.Economy.Bag[r.RationItem] = 12
	f.snapshot(s)
	f.run(protocol.CommandSiloDeposit, protocol.SiloTransferPayload{Target: ref, Quantity: 5})
	f.run(protocol.CommandSiloWithdraw, protocol.SiloTransferPayload{Target: ref, Quantity: 3})
	f.run(protocol.CommandSiloToggleAuto, protocol.SiloTogglePayload{Target: ref})
	f = newReceiptFixture(t)
	ref = f.place(r.Glass)
	s = f.state()
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 100
	f.snapshot(s)
	f.run(protocol.CommandGreenhouseSeed, protocol.GreenhouseSeedPayload{Target: ref, CropID: uint8(r.CropWheat)})
	f = newReceiptFixture(t)
	ref = f.place(r.Mill)
	s = f.state()
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 320
	f.snapshot(s)
	start := protocol.StationStartPayload{Target: ref, CropID: uint8(r.CropPurpleBerry), RecipeKind: 0, Batches: 2}
	v := f.run(protocol.CommandStationStart, start)
	rawPayload, _ := json.Marshal(start)
	reject := func(v domain.Result) {
		t.Helper()
		raw, _ := json.Marshal(v)
		if _, e := Validate(protocol.CommandStationStart, rawPayload, raw); e == nil {
			t.Fatalf("false pending success accepted: %s", raw)
		}
	}
	fake := v
	output := int(r.BerryJamItem)
	fake.ItemID = &output
	fake.Quantity = 2
	reject(fake)
	fake = v
	job := *v.Service.Job
	projection := *v.Service
	projection.Job = &job
	fake.Service = &projection
	job.PendingOutputs = nil
	reject(fake)
	job.PendingOutputs = []domain.ResultItem{{ItemID: output, Quantity: 999}}
	reject(fake)

	due := v.Service.Job.ReadyMinute
	f.at = f.at.Add(time.Duration(due-s.Minutes) * time.Minute)
	step, e := domain.Sync(context.Background(), f.f, f.at)
	if e != nil || step.RemainingMinutes != 0 {
		t.Fatal(e, step.RemainingMinutes)
	}
	f.f = step.Farm
	collect := protocol.StationCollectPayload{Target: *v.Service.Ref, JobID: v.Service.Job.ID}
	got := f.run(protocol.CommandStationCollect, collect)
	rawPayload, _ = json.Marshal(collect)
	// Actual committed collection receipt passed Validate above. Corrupt only
	// the elapsed duration, keeping the job ID, recipe, quantity, bag and ref
	// exactly the same. Both subtly longer and shorter jobs must be rejected.
	for _, delta := range []int{-1, 1} {
		fake := got
		job := *got.Service.Job
		projection := *got.Service
		projection.Job = &job
		fake.Service = &projection
		job.ReadyMinute += delta
		raw, _ := json.Marshal(fake)
		if _, e := Validate(protocol.CommandStationCollect, rawPayload, raw); e == nil {
			t.Fatalf("collected receipt accepted impossible recipe duration: %s", raw)
		}
	}
	got.Service.Job.PendingOutputs = []domain.ResultItem{{ItemID: output, Quantity: 2}}
	raw, _ := json.Marshal(got)
	if _, e := Validate(protocol.CommandStationCollect, rawPayload, raw); e == nil {
		t.Fatal("collected receipt with pending outputs accepted")
	}
	f.run(protocol.CommandWateringUpgrade, protocol.WateringUpgradePayload{})
}
func TestActualBuildTreeHiveReceipts(t *testing.T) {
	f := newReceiptFixture(t)
	f.run(protocol.CommandBuildAcquire, protocol.BuildAcquirePayload{Kind: uint8(r.Shed)})
	s := f.state()
	s.Coins = 100000
	f.snapshot(s)
	spot := func(k r.Kind, moving int, avoid r.Cell) r.Cell {
		s := f.state()
		center := r.Locate(s.Player)
		for row := center.Row - 4; row <= center.Row+4; row++ {
			for col := center.Col - 4; col <= center.Col+4; col++ {
				q := r.At(row, col)
				o := r.Object{Kind: k, Foot: q}
				dx, dy := o.Anchor().X-s.Player.X, o.Anchor().Y-s.Player.Y
				if q != avoid && dx*dx+dy*dy <= 4096 && s.Place(o, moving, false) == "" {
					return q
				}
			}
		}
		t.Fatal("missing legal place")
		return r.Cell{}
	}
	p := spot(r.Shed, -1, r.Cell{})
	v := f.run(protocol.CommandBuildPlace, protocol.BuildPlacePayload{Kind: uint8(r.Shed), Row: p.Row, Col: p.Col})
	s = f.state()
	q := spot(r.Shed, s.Index(p), p)
	v = f.run(protocol.CommandBuildMove, protocol.BuildMovePayload{From: *v.Building.Ref, To: protocol.BuildingDestination{Row: q.Row, Col: q.Col}})
	f.run(protocol.CommandBuildReclaim, protocol.BuildReclaimPayload{Target: *v.Building.Ref, Confirm: true})
	s = f.state()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town")
	}
	for _, fix := range c.Active().Town.Fixtures {
		if fix.Service == "seed_shop" {
			s.Player = r.At(fix.Approach[0], fix.Approach[1]).Center()
			break
		}
	}
	f.snapshot(s)
	f.run(protocol.CommandTreeBuy, protocol.TreeBuyPayload{Species: "tree.oak", Quantity: 2})
	s = f.state()
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("exit")
	}
	s.Player = r.At(75, 100).Center()
	f.snapshot(s)
	treeSpot := func(req r.TreeActionRequest, avoid r.Cell) r.Cell {
		s := f.state()
		center := r.Locate(s.Player)
		for row := center.Row - 4; row <= center.Row+4; row++ {
			for col := center.Col - 4; col <= center.Col+4; col++ {
				q := r.At(row, col)
				dx, dy := q.Center().X-s.Player.X, q.Center().Y-s.Player.Y
				if q == avoid || dx*dx+dy*dy > 4096 {
					continue
				}
				req.ToCell = q
				if quote, e := s.QuoteTreeAction(req); e == nil && quote.Ready {
					return q
				}
			}
		}
		t.Fatal("tree spot")
		return r.Cell{}
	}
	p = treeSpot(r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak"}, r.Cell{})
	v = f.run(protocol.CommandTreePlace, protocol.TreePlacePayload{Species: "tree.oak", Row: p.Row, Col: p.Col})
	id := v.Tree.TreeID
	q = treeSpot(r.TreeActionRequest{Action: r.TreeMove, TreeID: id, FromCell: p}, p)
	f.run(protocol.CommandTreeMove, protocol.TreeMovePayload{TreeID: id, From: protocol.TilePayload{Row: p.Row, Col: p.Col}, To: protocol.TilePayload{Row: q.Row, Col: q.Col}})
	f.run(protocol.CommandTreeReturn, protocol.TreeReturnPayload{TreeID: id, Row: q.Row, Col: q.Col})
	f.run(protocol.CommandHiveBuy, protocol.HiveBuyPayload{})
	hiveSpot := func(req r.HiveActionRequest, avoid r.Cell) r.Cell {
		s := f.state()
		center := r.Locate(s.Player)
		for row := center.Row - 4; row <= center.Row+4; row++ {
			for col := center.Col - 4; col <= center.Col+4; col++ {
				q := r.At(row, col)
				dx, dy := q.Center().X-s.Player.X, q.Center().Y-s.Player.Y
				if q == avoid || dx*dx+dy*dy > 4096 {
					continue
				}
				req.ToCell = q
				if quote, e := s.QuoteHiveAction(req); e == nil && quote.Ready {
					return q
				}
			}
		}
		t.Fatal("hive spot")
		return r.Cell{}
	}
	p = hiveSpot(r.HiveActionRequest{Action: r.HivePlace}, r.Cell{})
	v = f.run(protocol.CommandHivePlace, protocol.TilePayload{Row: p.Row, Col: p.Col})
	id = v.Hive.HiveID
	q = hiveSpot(r.HiveActionRequest{Action: r.HiveMove, HiveID: id, FromCell: p}, p)
	f.run(protocol.CommandHiveMove, protocol.HiveMovePayload{HiveID: id, From: protocol.TilePayload{Row: p.Row, Col: p.Col}, To: protocol.TilePayload{Row: q.Row, Col: q.Col}})
	f.run(protocol.CommandHiveReturn, protocol.HiveReturnPayload{HiveID: id, Row: q.Row, Col: q.Col, Confirm: true})
}
func TestActualPenBuyRetireReceipts(t *testing.T) {
	f := newReceiptFixture(t)
	s := f.state()
	for _, o := range s.Objects {
		if o.Kind == r.Coop {
			s.Player = o.Door().Center()
			s.Coins = 100000
			f.snapshot(s)
			v := f.run(protocol.CommandPenBuy, protocol.PenTargetPayload{PenID: 0, Row: o.Foot.Row, Col: o.Foot.Col})
			s = f.state()
			i := s.Index(o.Foot)
			old := s.Objects[i].Herd[0]
			f.at = f.at.Add(time.Duration(old.RetireMinute-s.Minutes) * time.Minute)
			for {
				step, e := domain.Sync(context.Background(), f.f, f.at)
				if e != nil {
					t.Fatal(e)
				}
				f.f = step.Farm
				if step.RemainingMinutes == 0 {
					break
				}
			}
			f.run(protocol.CommandPenRetire, protocol.PenRetirePayload{PenID: v.Pen.PenID, AnimalID: old.ID, Row: o.Foot.Row, Col: o.Foot.Col, Confirm: true})
			return
		}
	}
	t.Fatal("no coop")
}

func TestImpossibleAuthoredReceipts(t *testing.T) {
	cases := []struct {
		k      protocol.CommandType
		p, raw string
	}{
		{protocol.CommandHarvest, `{"row":1,"col":2}`, `{"affected":1,"item_id":32,"quantity":1}`},
		{protocol.CommandHarvest, `{"row":1,"col":2}`, `{"affected":1,"item_id":32,"quantity":999}`},
		{protocol.CommandFarmProcess, `{"recipe_id":1,"batches":2}`, `{"affected":2,"item_id":67,"quantity":99,"inventory":{"bag":[{"item_id":32,"delta":-1},{"item_id":67,"delta":99}]}}`},
		{protocol.CommandStallMaterialSell, `{"row":1,"col":2,"quantity":2}`, `{"affected":1,"quantity":2,"inventory":{"wood_delta":-2,"coin_delta":401}}`},
		{protocol.CommandLegacyBatchStart, `{"kind":6,"row":1,"col":2}`, `{"affected":1,"inventory":{"wood_delta":-1,"due_minute":400}}`},
		{protocol.CommandLegacyBatchSell, `{"kind":6,"row":1,"col":2}`, `{"affected":1,"quantity":3,"inventory":{"legacy_goods_delta":-3,"coin_delta":999}}`},
		{protocol.CommandHiveUpgrade, `{"row":1,"col":2,"hive_id":1}`, `{"affected":1,"livestock":{"level":2,"coin_delta":-1,"stored_left":0}}`},
		{protocol.CommandBuildAcquire, `{"kind":1,"craft":false}`, `{"affected":1,"building":{"kind":1,"stock_delta":1,"coin_delta":-1,"wood_delta":0}}`},
		{protocol.CommandTreeBuy, `{"species":"tree.oak","quantity":2}`, `{"affected":2,"tree":{"species":"tree.oak","row":0,"col":0,"stock_delta":2,"coin_delta":-1}}`},
		{protocol.CommandHiveBuy, `{}`, `{"affected":1,"hive":{"row":0,"col":0,"level":0,"honey":0,"capacity":0,"next_ready_minute":0,"stock_delta":1,"coin_delta":-1}}`},
		{protocol.CommandWateringUpgrade, `{}`, `{"affected":1,"service":{"coin_delta":-2500,"level":1,"water":20,"water_capacity":20}}`},
	}
	for _, c := range cases {
		if _, e := Validate(c.k, json.RawMessage(c.p), json.RawMessage(c.raw)); e == nil {
			t.Fatalf("impossible %s: %s", c.k, c.raw)
		}
	}
	if legacyRulePlan().Cost != 2 || legacyRulePlan().Value != 400 {
		t.Fatal("wrong authored legacy rule projection", legacyRulePlan())
	}
}

func TestActualPenConvertUpgrade(t *testing.T) {
	f := newReceiptFixture(t)
	s := f.state()
	var ref r.PenRef
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			ref, _ = s.PenRefAt(i)
			break
		}
	}
	objs := s.Objects[:0]
	for _, o := range s.Objects {
		if !o.Kind.Interactive() && o.Foot.Row >= 51 && o.Foot.Row <= 73 && o.Foot.Col >= 94 && o.Foot.Col <= 116 {
			continue
		}
		objs = append(objs, o)
	}
	s.Objects = objs
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
	i := s.Index(ref.Foot)
	ref, _ = s.PenRefAt(i)
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 5
	door := s.Objects[i].Door()
	found := false
	for _, p := range []r.Cell{door, door.Add(1, 0), door.Add(0, -1), door.Add(0, 1)} {
		s.Player = p.Center()
		if s.Fits(s.Player) && s.PenAtDoor(ref) {
			if _, why := s.PreviewPenConversion(ref); why == r.PenReady {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("conversion fixture")
	}
	f.snapshot(s)
	f.run(protocol.CommandPenConvert, protocol.PenConvertPayload{Row: ref.Foot.Row, Col: ref.Foot.Col, PenID: ref.ID, Confirm: true})

	f = newReceiptFixture(t)
	s = f.state()
	objs = s.Objects[:0]
	for _, o := range s.Objects {
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			continue
		}
		objs = append(objs, o)
	}
	s.Objects = objs
	if e := s.Validate(); e != nil {
		t.Fatal(e)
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
	i = s.Index(foot)
	s.Player = s.Objects[i].Door().Center()
	ref, ok = s.PenRefAt(i)
	if !ok || !s.PenAtDoor(ref) {
		t.Fatal("custom pen entrance")
	}
	s.Coins = 100000
	s.Wood = 1000
	s.Economy.Bag[r.StoneItem] = 1000
	f.snapshot(s)
	for level := 2; level <= 3; level++ {
		f.run(protocol.CommandPenUpgrade, protocol.PenTargetPayload{Row: foot.Row, Col: foot.Col, PenID: ref.ID})
	}
}

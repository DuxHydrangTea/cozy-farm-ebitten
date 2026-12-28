package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"sync"
	"testing"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func buildJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func realBuildSpot(t *testing.T, s *r.State, kind r.Kind, custom bool, moving int, avoid r.Cell) r.Cell {
	t.Helper()
	center := r.Locate(s.Player)
	for row := center.Row - 4; row <= center.Row+4; row++ {
		for col := center.Col - 4; col <= center.Col+4; col++ {
			cell := r.At(row, col)
			if cell == avoid {
				continue
			}
			o := r.Object{Kind: kind, Foot: cell}
			if custom && moving < 0 {
				var ok bool
				o, ok = s.NewCustomPenObject(kind, cell)
				if !ok {
					continue
				}
			}
			if withinBuildReach(s, o) && s.Place(o, moving, false) == "" {
				return cell
			}
		}
	}
	t.Fatalf("no real placement witness kind=%d", kind)
	return r.Cell{}
}
func TestM2BuildingAcquirePlaceMoveReturn(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	before := s.Stock[r.Shed]
	f, res := action(t, f, epoch, "build_acquire", `{"kind":1,"craft":false}`)
	s = decoded(t, f)
	if res.Building == nil || res.Building.StockDelta != 1 || res.Building.CoinDelta != -7200 || res.Building.WoodDelta != 0 || s.Stock[r.Shed] != before+1 || s.Coins != 2800 || s.Warehouse == nil {
		t.Fatal("V12 warehouse buy", res, s.Coins)
	}
	// Holding construction stock is not yet a capacity increase.
	warehouseCap := s.WarehouseCapacity()
	p := realBuildSpot(t, s, r.Shed, false, -1, r.Cell{})
	place := protocol.BuildPlacePayload{Kind: uint8(r.Shed), Row: p.Row, Col: p.Col, SubRow: 0, SubCol: 0, CustomPen: false}
	f, res = action(t, f, epoch, "build_place", buildJSON(t, place))
	s = decoded(t, f)
	if res.Building == nil || res.Building.Ref == nil || res.Building.Ref.ObjectID == 0 || res.Building.StockDelta != -1 || s.WarehouseCapacity() <= warehouseCap || s.Coins != 2800 {
		t.Fatal("warehouse placement", res)
	}
	ref := *res.Building.Ref
	i := s.Index(p)
	original := s.Objects[i]
	q := realBuildSpot(t, s, r.Shed, false, i, p)
	move := protocol.BuildMovePayload{From: ref, To: protocol.BuildingDestination{Row: q.Row, Col: q.Col, SubRow: 0, SubCol: 0}}
	wrong := move
	wrong.From.ObjectID++
	rejectField(t, f, epoch, "build_move", buildJSON(t, wrong), ErrInvalidAction)
	f, res = action(t, f, epoch, "build_move", buildJSON(t, move))
	s = decoded(t, f)
	moved := s.Objects[s.Index(q)]
	original.Foot = q
	if !reflect.DeepEqual(moved, original) || res.Building.Ref.ObjectID != ref.ObjectID || res.Building.StockDelta != 0 {
		t.Fatal("move altered durable payload/stock", res)
	}
	rejectField(t, f, epoch, "build_move", buildJSON(t, move), ErrInvalidAction)
	afterRef := *res.Building.Ref
	rejectField(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: afterRef, Confirm: false}), ErrInvalidAction)
	// Shared warehouse cannot be returned if its own legacy wood is nonempty.
	s.Objects[s.Index(q)].Stored = 1
	busy := fieldSnapshot(t, s)
	rejectField(t, busy, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: afterRef, Confirm: true}), ErrInvalidAction)
	s.Objects[s.Index(q)].Stored = 0
	f = fieldSnapshot(t, s)
	f, res = action(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: afterRef, Confirm: true}))
	s = decoded(t, f)
	if s.Index(q) >= 0 || s.Stock[r.Shed] != 1 || s.Coins != 2800 || s.WarehouseCapacity() != warehouseCap || res.Building.StockDelta != 1 {
		t.Fatal("warehouse return", res)
	}
}
func TestM2BuildingCraftAndProtectedTargets(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	kind := r.Fence
	cost := s.BuildCost(kind, true)
	before := s.Wood
	f, res := action(t, f, epoch, "build_acquire", buildJSON(t, protocol.BuildAcquirePayload{Kind: uint8(kind), Craft: true}))
	s = decoded(t, f)
	if res.Building.WoodDelta != -cost || res.Building.CoinDelta != 0 || s.Wood != before-cost {
		t.Fatal("craft re-priced materials", res)
	}
	for _, kind := range []r.Kind{r.Path, r.Hive, r.Oak, r.House, r.Well, r.Lamp} {
		rejectField(t, f, epoch, "build_acquire", buildJSON(t, protocol.BuildAcquirePayload{Kind: uint8(kind), Craft: false}), ErrInvalidAction)
	}
	rejectField(t, f, epoch, "build_acquire", `{"kind":9,"craft":false,"price":0}`, ErrInvalidAction)
	rejectField(t, f, epoch, "build_place", `{"kind":9,"row":59,"col":94,"sub_row":0,"sub_col":0,"custom_pen":false,"confirm_reduced_capacity":false,"herd":[1]}`, ErrInvalidAction)
	rejectField(t, f, epoch, "build_place", buildJSON(t, protocol.BuildPlacePayload{Kind: 9, Row: 0, Col: 0}), ErrInvalidAction)
	rejectField(t, f, epoch, "build_place", buildJSON(t, protocol.BuildPlacePayload{Kind: 9, Row: 59, Col: 94}), ErrInvalidAction) // cultivated field
	for _, o := range s.Objects {
		if o.Kind == r.House || o.Kind == r.Well || o.Kind == r.Shed {
			s.Player = o.Door().Center()
			if !s.Fits(s.Player) {
				continue
			}
			target := buildingRef(o)
			test := fieldSnapshot(t, s)
			rejectField(t, test, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: target, Confirm: true}), ErrInvalidAction)
		}
	}
	s = decoded(t, f)
	s.Stock[r.Fence] = math.MaxInt32
	full := fieldSnapshot(t, s)
	rejectField(t, full, epoch, "build_acquire", buildJSON(t, protocol.BuildAcquirePayload{Kind: uint8(r.Fence), Craft: false}), ErrInvalidAction)
}
func TestM2CustomPenAndActiveStationPreserved(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	// Synthetic server-owned boost to isolate real placement of an empty pen,
	// then real production queue actions; no client-facing grant.
	s.Stock[r.Coop] = 1
	s.Stock[r.Mill] = 1
	s.Player = r.At(75, 100).Center()
	if !s.Fits(s.Player) {
		t.Fatal("fixture standing cell")
	}
	f = fieldSnapshot(t, s)
	p := realBuildSpot(t, s, r.Coop, true, -1, r.Cell{})
	f, res := action(t, f, epoch, "build_place", buildJSON(t, protocol.BuildPlacePayload{Kind: uint8(r.Coop), Row: p.Row, Col: p.Col, CustomPen: true}))
	s = decoded(t, f)
	pen := s.Objects[s.Index(p)]
	if pen.Pen == nil || pen.Pen.ID == 0 || !pen.IsCustomPen() || res.Building.Ref.ObjectID != pen.Pen.ID {
		t.Fatal("custom pen missing stable identity", res)
	}
	f, res = action(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: *res.Building.Ref, Confirm: true}))
	s = decoded(t, f)
	if s.Stock[r.Coop] != 1 || res.Building.StockDelta != 1 || s.NextPenID != pen.Pen.ID {
		t.Fatal("retired pen ID rewound")
	}
	p = realBuildSpot(t, s, r.Mill, false, -1, r.Cell{})
	f, _ = action(t, f, epoch, "build_place", buildJSON(t, protocol.BuildPlacePayload{Kind: uint8(r.Mill), Row: p.Row, Col: p.Col}))
	s = decoded(t, f)
	i := s.Index(p)
	s.Player = s.Objects[i].Door().Center()
	if !s.Fits(s.Player) {
		t.Fatal("station door blocked")
	}
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 1000
	// Existing timer domain generates the exact job identity/escrow.
	ticket, err := s.PreviewStationStart(i, 0, r.CropPurpleBerry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationStart(i, ticket); err != nil {
		t.Fatal(err)
	}
	o := s.Objects[i]
	if o.Processing == nil || len(o.Processing.Jobs) != 1 {
		t.Fatal("station queue missing")
	}
	ref := buildingRef(o)
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: true}), ErrInvalidAction)
	q := realBuildSpot(t, s, r.Mill, false, i, p)
	move := protocol.BuildMovePayload{From: ref, To: protocol.BuildingDestination{Row: q.Row, Col: q.Col}}
	stale := move
	stale.From.StationID = ""
	rejectField(t, f, epoch, "build_move", buildJSON(t, stale), ErrInvalidAction)
	f, res = action(t, f, epoch, "build_move", buildJSON(t, move))
	s = decoded(t, f)
	o.Foot = q
	if !reflect.DeepEqual(o, s.Objects[s.Index(q)]) || res.Building.Ref.StationID != ref.StationID {
		t.Fatal("active station move lost job", res)
	}
}
func treeSpot(t *testing.T, s *r.State, req r.TreeActionRequest, avoid r.Cell) r.Cell {
	t.Helper()
	center := r.Locate(s.Player)
	for row := center.Row - 4; row <= center.Row+4; row++ {
		for col := center.Col - 4; col <= center.Col+4; col++ {
			cell := r.At(row, col)
			if cell == avoid || !treeReach(s, cell) {
				continue
			}
			req.ToCell = cell
			if _, err := s.QuoteTreeAction(req); err == nil {
				return cell
			}
		}
	}
	t.Fatal("no legal in-reach tree site")
	return r.Cell{}
}
func TestM2TreeBuyPlaceMoveReturnAndCap(t *testing.T) {
	f := fresh(t)
	rejectField(t, f, epoch, "tree_buy", `{"species":"tree.oak","quantity":1}`, ErrInvalidAction)
	s := decoded(t, f)
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town travel")
	}
	for _, fix := range c.Active().Town.Fixtures {
		if fix.Service == "seed_shop" {
			s.Player = r.At(fix.Approach[0], fix.Approach[1]).Center()
			break
		}
	}
	if s.NearbyTownService() != "seed_shop" {
		t.Fatal("wrong seed venue")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "tree_buy", `{"species":"tree.oak","quantity":10000}`, ErrInvalidAction)
	rejectField(t, f, epoch, "tree_buy", `{"species":"tree.oak","quantity":1,"price":0}`, ErrInvalidAction)
	f, res := action(t, f, epoch, "tree_buy", `{"species":"tree.oak","quantity":2}`)
	s = decoded(t, f)
	if res.Affected != 2 || res.Tree.StockDelta != 2 || res.Tree.CoinDelta != -600 || s.TreeStock("tree.oak") != 2 {
		t.Fatal("V12 tree price", res)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("leave town")
	}
	s.Player = r.At(75, 100).Center()
	if !s.Fits(s.Player) {
		t.Fatal("fixture stand")
	}
	p := treeSpot(t, s, r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak"}, r.Cell{})
	f = fieldSnapshot(t, s)
	f, res = action(t, f, epoch, "tree_place", buildJSON(t, protocol.TreePlacePayload{Species: "tree.oak", Row: p.Row, Col: p.Col}))
	s = decoded(t, f)
	id := res.Tree.TreeID
	v, ok := s.TreeView(id)
	if !ok || v.Cell != p || v.Stage != r.TreeYoung || s.TreeStock("tree.oak") != 1 || v.MatureMinute <= v.PlantedMinute {
		t.Fatal("tree placement", res)
	}
	q := treeSpot(t, s, r.TreeActionRequest{Action: r.TreeMove, TreeID: id, FromCell: p}, p)
	move := protocol.TreeMovePayload{TreeID: id, From: protocol.TilePayload{Row: p.Row, Col: p.Col}, To: protocol.TilePayload{Row: q.Row, Col: q.Col}}
	stale := move
	stale.TreeID++
	rejectField(t, f, epoch, "tree_move", buildJSON(t, stale), ErrInvalidAction)
	f, res = action(t, f, epoch, "tree_move", buildJSON(t, move))
	s = decoded(t, f)
	next, _ := s.TreeView(id)
	if next.Cell != q || next.MatureMinute != v.MatureMinute || next.PlantedMinute != v.PlantedMinute || res.Tree.StockDelta != 0 {
		t.Fatal("tree timer/stock changed", res)
	}
	rejectField(t, f, epoch, "tree_move", buildJSON(t, move), ErrInvalidAction)
	req := protocol.TreeReturnPayload{TreeID: id, Row: q.Row, Col: q.Col}
	f, res = action(t, f, epoch, "tree_return", buildJSON(t, req))
	s = decoded(t, f)
	if _, ok := s.TreeView(id); ok || s.TreeStock("tree.oak") != 2 || res.Tree.StockDelta != 1 || res.Tree.CoinDelta != 0 || s.Forestry.NextTreeID != id {
		t.Fatal("tree return", res)
	}
	rejectField(t, f, epoch, "tree_return", buildJSON(t, req), ErrInvalidAction)
}
func TestM2BuildingCanonicalAndLegacyReceipt(t *testing.T) {
	ctx := context.Background()
	f := fresh(t)
	raw := Command{Type: "build_acquire", Payload: json.RawMessage(`{"kind":9,"craft":false}`)}
	p, err := PrepareCommand(ctx, epoch, 7, raw)
	if err != nil {
		t.Fatal(err)
	}
	alt, err := PrepareCommand(ctx, epoch, 7, Command{Type: "build_acquire", Payload: json.RawMessage(`{"craft":false,"kind":9}`)})
	if err != nil || alt.Hash != p.Hash {
		t.Fatal("canonical mismatch", err)
	}
	other, err := PrepareCommand(ctx, epoch, 7, Command{Type: "build_acquire", Payload: json.RawMessage(`{"craft":true,"kind":9}`)})
	if err != nil || other.Hash == p.Hash {
		t.Fatal("intent missing from hash", err)
	}
	before := bytes.Clone(f.Data)
	type outcome struct {
		farm Farm
		res  []byte
		err  error
	}
	ch := make(chan outcome, 3)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); n, r, e := p.Mutate(f); ch <- outcome{n, r, e} }()
	}
	wg.Wait()
	close(ch)
	var first outcome
	for v := range ch {
		if v.err != nil {
			t.Fatal(v.err)
		}
		if first.farm.Data == nil {
			first = v
		} else if !bytes.Equal(first.farm.Data, v.farm.Data) || !bytes.Equal(first.res, v.res) {
			t.Fatal("retry changed receipt")
		}
	}
	if !bytes.Equal(before, f.Data) {
		t.Fatal("repository input changed")
	}
	old, _ := json.Marshal(Result{Affected: 1})
	if string(old) != "{\"affected\":1}" {
		t.Fatalf("M1 receipt changed %s", old)
	}
	// Nested strict decoder rejects missing/null count, forged IDs or fields.
	for _, raw := range []string{
		`{"confirm_reduced_capacity":false,"from":{"kind":9,"row":59,"col":94,"sub_row":0,"sub_col":0,"object_id":0,"station_id":""},"to":{"row":59,"col":95,"sub_row":0,"sub_col":0,"stock":999}}`,
		`{"confirm_reduced_capacity":false,"from":{"kind":9,"row":59,"col":94,"sub_row":0,"sub_col":0,"object_id":0},"to":{"row":59,"col":95,"sub_row":0,"sub_col":0}}`,
		`{"confirm_reduced_capacity":false,"from":null,"to":{"row":59,"col":95,"sub_row":0,"sub_col":0}}`,
	} {
		rejectField(t, f, epoch, "build_move", raw, ErrInvalidAction)
	}
}

func TestM2LegacyPathAndDecorExactRef(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	p := r.At(55, 92)
	s.Player = r.At(56, 92).Center()
	s.Objects = append(s.Objects, r.Object{Kind: r.Path, Foot: p})
	s.Stock[r.Path] = 17
	f = fieldSnapshot(t, s)
	ref := buildingRef(s.Objects[len(s.Objects)-1])
	rejectField(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: false}), ErrInvalidAction)
	rejectField(t, f, epoch, "build_move", buildJSON(t, protocol.BuildMovePayload{From: ref, To: protocol.BuildingDestination{Row: 56, Col: 94}}), ErrInvalidAction)
	f, res := action(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: true}))
	s = decoded(t, f)
	if s.Index(p) >= 0 || s.Stock[r.Path] != 17 || !res.Building.RetiredPath || res.Building.StockDelta != 0 {
		t.Fatal("legacy path retirement", res)
	}
	rejectField(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: true}), ErrInvalidAction)
	// Offset is part of the identity. Place actual existing decor stock using
	// a valid quarter-tile position, then deny an altered source offset.
	found := false
	for row := 53; row <= 57 && !found; row++ {
		for col := 90; col <= 94; col++ {
			o := r.Object{Kind: r.Bloom, Foot: r.At(row, col), SubRow: 1, SubCol: 1}
			if withinBuildReach(s, o) && s.Place(o, -1, false) == "" {
				p = o.Foot
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal offset placement")
	}
	f, res = action(t, f, epoch, "build_place", buildJSON(t, protocol.BuildPlacePayload{Kind: uint8(r.Bloom), Row: p.Row, Col: p.Col, SubRow: 1, SubCol: 1}))
	ref = *res.Building.Ref
	bad := ref
	bad.SubCol = 2
	rejectField(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: bad, Confirm: true}), ErrInvalidAction)
	f, res = action(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: false}))
	if res.Building.StockDelta != 1 || decoded(t, f).Index(p) >= 0 {
		t.Fatal("decor return", res)
	}
}

func TestM2TreeCapAndWrongZoneBuilding(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town travel")
	}
	for _, fix := range c.Active().Town.Fixtures {
		if fix.Service == "seed_shop" {
			s.Player = r.At(fix.Approach[0], fix.Approach[1]).Center()
			break
		}
	}
	// Synthetic bounded cap fixture: actual next purchase must use the
	// server-owned state, not a caller-selected price or stock count.
	s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": r.MaxTreeStock - 1}}
	f = fieldSnapshot(t, s)
	f, res := action(t, f, epoch, "tree_buy", `{"species":"tree.oak","quantity":1}`)
	s = decoded(t, f)
	if s.TreeStock("tree.oak") != r.MaxTreeStock || res.Tree.CoinDelta != -300 {
		t.Fatal("tree cap or exact price", res)
	}
	rejectField(t, f, epoch, "tree_buy", `{"species":"tree.oak","quantity":1}`, ErrInvalidAction)
	rejectField(t, f, epoch, "build_acquire", `{"kind":9,"craft":false}`, ErrInvalidAction)
	rejectField(t, f, epoch, "build_place", buildJSON(t, protocol.BuildPlacePayload{Kind: uint8(r.Fence), Row: 59, Col: 94}), ErrInvalidAction)
	rejectField(t, f, epoch, "tree_place", `{"species":"tree.oak","row":59,"col":94}`, ErrInvalidAction)
}

func TestM2CapacityReductionRequiresExplicitConfirmation(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	// Same shipped rectangle as River's own custom-pasture fixture; remove
	// incidental seeded noninteractive scenery only in this synthetic setup.
	objects := s.Objects[:0]
	for _, o := range s.Objects {
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			continue
		}
		objects = append(objects, o)
	}
	s.Objects = objects
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Stock[r.Barn] = 1
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 10
	foot := r.At(76, 122)
	barn, ok := s.NewCustomPenObject(r.Barn, foot)
	if !ok || s.Place(barn, -1, true) != "" {
		t.Fatal("custom barn fixture")
	}
	gate := r.At(87, 122)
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
	status, ok := s.PenStatusAt(i)
	if !ok || status.Capacity == 0 {
		t.Fatal("closed yard fixture", status)
	}
	if !s.BuyAnimal(i) {
		t.Fatal("cannot populate pen fixture")
	}
	herd := append([]r.Animal(nil), s.Objects[i].Herd...)
	gap := r.At(72, 118)
	s.Player = r.At(71, 118).Center()
	if !s.Fits(s.Player) {
		t.Fatal("unsafe test stance")
	}
	ref := buildingRef(s.Objects[s.Index(gap)])
	if !penCapacityReduced(s.PreviewPenReclaim(gap)) {
		t.Fatal("not actual reduction")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: false}), ErrInvalidAction)
	returned, res := action(t, f, epoch, "build_reclaim", buildJSON(t, protocol.BuildReclaimPayload{Target: ref, Confirm: true}))
	after := decoded(t, returned)
	reduced, _ := after.PenStatusAt(after.Index(foot))
	if reduced.Capacity >= status.Capacity || !reflect.DeepEqual(after.Objects[after.Index(foot)].Herd, herd) || res.Building.StockDelta != 1 {
		t.Fatal("reclaim reduction lost herd", res)
	}
	// Moving the same existing boundary post out of the fence also needs
	// confirmation. Search a real legal target where preview reduces capacity.
	s = decoded(t, f)
	moving := s.Index(gap)
	o := s.Objects[moving]
	center := r.Locate(s.Player)
	var dest r.Cell
	found := false
	for row := center.Row - 4; row <= center.Row+4 && !found; row++ {
		for col := center.Col - 4; col <= center.Col+4; col++ {
			next := o
			next.Foot = r.At(row, col)
			if next.Foot == gap || !withinBuildReach(s, next) {
				continue
			}
			preview := s.PreviewPenPlacement(next, moving)
			if preview.Reason == "" && penCapacityReduced(preview) {
				dest = next.Foot
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal capacity-reducing move")
	}
	move := protocol.BuildMovePayload{From: ref, To: protocol.BuildingDestination{Row: dest.Row, Col: dest.Col}}
	rejectField(t, f, epoch, "build_move", buildJSON(t, move), ErrInvalidAction)
	move.ConfirmReducedCapacity = true
	moved, _ := action(t, f, epoch, "build_move", buildJSON(t, move))
	after = decoded(t, moved)
	reduced, _ = after.PenStatusAt(after.Index(foot))
	if reduced.Capacity >= status.Capacity || !reflect.DeepEqual(after.Objects[after.Index(foot)].Herd, herd) {
		t.Fatal("confirmed move lost herd")
	}
}

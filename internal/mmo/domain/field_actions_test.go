package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func fieldInput(p r.Cell) string { return fmt.Sprintf(`{"row":%d,"col":%d}`, p.Row, p.Col) }
func patternInput(p r.Cell, c int) string {
	return fmt.Sprintf(`{"row":%d,"col":%d,"charge":%d}`, p.Row, p.Col, c)
}
func fieldSnapshot(t *testing.T, s *r.State) Farm {
	t.Helper()
	f, err := encode(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func rejectField(t *testing.T, f Farm, when time.Time, kind, raw string, want error) {
	t.Helper()
	original := bytes.Clone(f.Data)
	next, res, err := Execute(context.Background(), f, when, Command{Type: kind, Payload: json.RawMessage(raw)})
	if !errors.Is(err, want) || next.Data != nil || res.Affected != 0 || !bytes.Equal(original, f.Data) {
		t.Fatalf("rejection %s %s: %v %+v, changed=%v", kind, raw, err, res, !bytes.Equal(original, f.Data))
	}
}
func TestM2FieldHoeAndPatternOwnedTier(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	// Find an actual nearby legal two-cell upgraded footprint against the
	// starter state, not a mock of CanCultivate.
	s.ToolUpgrades.Hoe = 1
	var q r.Cell
	found := false
	for row := 55; row < 64 && !found; row++ {
		for col := 89; col < 98; col++ {
			p, dir, ok := fieldAim(s, protocol.TilePayload{Row: row, Col: col}, 64)
			if !ok {
				continue
			}
			tt := s.EquippedHoeTargets(p, dir)
			if len(tt) == 2 && tt[0].Status == r.Ready && tt[1].Status == r.Ready {
				q = p
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no genuine two-tile hoe fixture")
	}
	f = fieldSnapshot(t, s)
	next, res := action(t, f, epoch, "hoe", fieldInput(q))
	if res.Affected != 2 || len(decoded(t, next).Fields) != len(s.Fields)+2 {
		t.Fatal("upgraded hoe", res)
	}
	rejectField(t, next, epoch, "hoe", fieldInput(q), ErrInvalidAction)
	rejectField(t, f, epoch, "hoe", `{"row":59,"col":94,"tier":1}`, ErrInvalidAction)
	rejectField(t, f, epoch, "hoe", `{"row":0,"col":0}`, ErrInvalidAction)

	// V12 charge is owned by server. Use three prepared starter plots at
	// charge 1, with only two water units remaining; exact partial success.
	f = fresh(t)
	s = decoded(t, f)
	s.Level = 1
	s.Can = 2
	var anchor, dir r.Cell
	found = false
	for row := 55; row < 64 && !found; row++ {
		for col := 89; col < 98; col++ {
			q, d, ok := fieldAim(s, protocol.TilePayload{Row: row, Col: col}, 64)
			if !ok {
				continue
			}
			targets := s.Targets(r.Pour, q, d, 1)
			legal := len(targets) == 3
			for _, target := range targets {
				legal = legal && s.CanCultivate(target.Cell)
			}
			if legal {
				anchor, dir = q, d
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal three-tile pattern")
	}
	for _, target := range s.Targets(r.Pour, anchor, dir, 1) {
		s.Fields[target.ID()] = r.Plot{}
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "water_pattern", patternInput(anchor, 2), ErrInvalidAction)
	rejectField(t, f, epoch, "water_pattern", patternInput(anchor, -1), ErrInvalidAction)
	rejectField(t, f, epoch, "water_pattern", patternInput(anchor, 256), ErrInvalidAction)
	rejectField(t, f, epoch, "water_pattern", `{"row":60,"col":94,"charge":1,"direction":"left"}`, ErrInvalidAction)
	next, res = action(t, f, epoch, "water_pattern", patternInput(anchor, 1))
	after := decoded(t, next)
	if res.Affected != 2 || after.Can != 0 {
		t.Fatal("partial water", res, after.Can)
	}
	wet := 0
	for _, target := range s.Targets(r.Pour, anchor, dir, 1) {
		if after.Fields[target.ID()].Moist == 100 {
			wet++
		}
	}
	if wet != 2 {
		t.Fatal("wrong water footprint", wet)
	}
	rejectField(t, next, epoch, "water_pattern", patternInput(anchor, 1), ErrInvalidAction)
}
func TestM2FieldClearAnnualOrchardAndNoFallback(t *testing.T) {
	f := fresh(t)
	q := r.At(59, 94)
	planted, _ := action(t, f, epoch, "sow", fmt.Sprintf(`{"row":%d,"col":%d,"crop_id":0}`, q.Row, q.Col))
	before := decoded(t, planted)
	clear, res := action(t, planted, epoch, "clear", fieldInput(q))
	after := decoded(t, clear)
	plot, ok := after.Fields[q.ID()]
	if !ok || plot.Planted || plot.Bare || plot.Moist != before.Fields[q.ID()].Moist || res.Affected != 1 || after.BagQty(r.SeedItem(r.CropWheat)) != before.BagQty(r.SeedItem(r.CropWheat)) {
		t.Fatal("uproot altered soil/refunded seed", plot, res)
	}
	watered, _ := action(t, planted, epoch, "water", fieldInput(q))
	grown, err := Sync(context.Background(), watered, epoch.Add(301*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if decoded(t, grown.Farm).Fields[q.ID()].Growth < 1 {
		t.Fatal("fixture not ripe")
	}
	rejectField(t, grown.Farm, epoch.Add(301*time.Minute), "clear", fieldInput(q), ErrInvalidAction)

	s := decoded(t, f)
	s.Fields[q.ID()] = r.Plot{Planted: true, Crop: r.CropApple, Growth: 0.5, Moist: 50}
	orchard := fieldSnapshot(t, s)
	removed, res := action(t, orchard, epoch, "clear", fieldInput(q))
	if _, ok := decoded(t, removed).Fields[q.ID()]; ok || res.Affected != 1 {
		t.Fatal("orchard clear differs from base")
	}
	// A building must never be reclaimed by clear, even from its actual door.
	s = decoded(t, f)
	for _, o := range s.Objects {
		if o.Kind == r.Shed {
			s.Player = o.Door().Center()
			building := fieldSnapshot(t, s)
			rejectField(t, building, epoch, "clear", fieldInput(o.Foot), ErrInvalidAction)
			break
		}
	}
}
func TestM2RefillExactWellAndWater(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	s.Can = 1
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			rejectField(t, fieldSnapshot(t, s), epoch, "refill", fieldInput(o.Door()), ErrInvalidAction)
			s.Player = o.Door().Center()
			if !s.Fits(s.Player) {
				t.Fatal("well door invalid")
			}
			near := fieldSnapshot(t, s)
			next, res := action(t, near, epoch, "refill", fieldInput(o.Door()))
			if decoded(t, next).Can != s.Capacity() || res.Quantity != s.Capacity()-1 || !next.LastSimulatedAt.Equal(epoch) {
				t.Fatal("refill wrong", res)
			}
			rejectField(t, next, epoch, "refill", fieldInput(o.Door()), ErrInvalidAction)
			// Verify no house fallback/time advance.
			for _, h := range s.Objects {
				if h.Kind == r.House {
					rejectField(t, near, epoch, "refill", fieldInput(h.Door()), ErrInvalidAction)
				}
			}
			break
		}
	}
	s = decoded(t, f)
	s.Can = 2
	found := false
	for row := 1; row < r.Rows-1 && !found; row++ {
		for col := 1; col < r.Cols-1; col++ {
			q := r.At(row, col)
			if r.Land(q) != r.Water {
				continue
			}
			for _, d := range []r.Cell{r.At(0, -1), r.At(0, 1), r.At(-1, 0), r.At(1, 0)} {
				pos := q.Add(d.Row, d.Col).Center()
				if !s.Fits(pos) {
					continue
				}
				s.Player = pos
				if !s.CanRefillAt(q) || s.Validate() != nil {
					continue
				}
				near := fieldSnapshot(t, s)
				next, res := action(t, near, epoch, "refill", fieldInput(q))
				if decoded(t, next).Can != s.Capacity() || res.Quantity != s.Capacity()-2 {
					t.Fatal("water refill", res)
				}
				found = true
				break
			}
			if found {
				break
			}
		}
	}
	if !found {
		t.Fatal("no real water reach fixture")
	}
}
func TestM2SurfaceAuthoritativeDropAndFullBag(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	var node r.SurfaceResource
	found := false
	for n := range s.SurfaceResources {
		rejectField(t, f, epoch, "strike_surface", fieldInput(n.Anchor), ErrInvalidAction)
		for _, d := range []r.Cell{r.At(1, 0), r.At(-1, 0), r.At(0, 1), r.At(0, -1)} {
			pos := n.Anchor.Add(d.Row, d.Col).Center()
			if !s.Fits(pos) {
				continue
			}
			s.Player = pos
			if s.SurfaceTarget(n) == r.Ready && s.Validate() == nil {
				node = n
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no reachable surface fixture")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "clear", fieldInput(node.Anchor), ErrInvalidAction)
	rejectField(t, f, epoch, "strike_surface", fmt.Sprintf(`{"row":%d,"col":%d,"quantity":99}`, node.Anchor.Row, node.Anchor.Col), ErrInvalidAction)
	for left := node.Hits; left > 1; left-- {
		var res Result
		f, res = action(t, f, epoch, "strike_surface", fieldInput(node.Anchor))
		s = decoded(t, f)
		current, ok := s.SurfaceResourceAt(node.Anchor)
		if !ok || current.Remaining != left-1 || res.Quantity != 0 || res.ItemID != nil {
			t.Fatal("wrong damage")
		}
	}
	s = decoded(t, f)
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * s.ItemStackLimit(r.RationItem)}
	full := fieldSnapshot(t, s)
	rejectField(t, full, epoch, "strike_surface", fieldInput(node.Anchor), ErrBagFull)
	s.Economy.Bag[r.RationItem] -= s.ItemStackLimit(r.RationItem)
	room := fieldSnapshot(t, s)
	final, res := action(t, room, epoch, "strike_surface", fieldInput(node.Anchor))
	got := decoded(t, final)
	if res.ItemID == nil || *res.ItemID != int(node.Item) || res.Quantity != node.Quantity || got.BagQty(node.Item) != node.Quantity {
		t.Fatal("wrong V12 resource yield", res)
	}
	if _, ok := got.SurfaceResourceAt(node.Anchor); ok {
		t.Fatal("not depleted")
	}
	rejectField(t, final, epoch, "strike_surface", fieldInput(node.Anchor), ErrInvalidAction)
}
func TestM2FieldCanonicalAndConcurrentRetry(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	s.Can = 0
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			s.Player = o.Door().Center()
			break
		}
	}
	f = fieldSnapshot(t, s)
	q := r.Locate(s.Player)
	c := Command{"refill", json.RawMessage(fieldInput(q))}
	p, err := PrepareCommand(context.Background(), epoch, 7, c)
	if err != nil {
		t.Fatal(err)
	}
	reordered := Command{"refill", json.RawMessage(fmt.Sprintf(`{"col":%d,"row":%d}`, q.Col, q.Row))}
	again, err := PrepareCommand(context.Background(), epoch, 7, reordered)
	if err != nil || p.Hash != again.Hash {
		t.Fatal("canonical request changed")
	}
	other, err := PrepareCommand(context.Background(), epoch, 8, c)
	if err != nil || other.Hash == p.Hash {
		t.Fatal("revision omitted from hash")
	}
	// Concurrent storage callbacks all receive the original repository input.
	// They must return identical fresh candidates; storage owns single CAS/replay.
	before := bytes.Clone(f.Data)
	type outcome struct {
		f        Farm
		response []byte
		err      error
	}
	ch := make(chan outcome, 4)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); next, resp, err := p.Mutate(f); ch <- outcome{next, resp, err} }()
	}
	wg.Wait()
	close(ch)
	var first outcome
	for v := range ch {
		if v.err != nil {
			t.Fatal(v.err)
		}
		if first.f.Data == nil {
			first = v
		} else if !bytes.Equal(first.f.Data, v.f.Data) || !bytes.Equal(first.response, v.response) {
			t.Fatal("retry nondeterminism")
		}
	}
	if !bytes.Equal(before, f.Data) {
		t.Fatal("mutated repository input")
	}
	if decoded(t, first.f).Can != s.Capacity() {
		t.Fatal("refill missing")
	}
}

func TestM2FieldTreeHitAndWrongZone(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	found := false
	var root r.Cell
	for _, o := range s.Objects {
		if !o.IsTree() || o.PlantedTree != nil {
			continue
		}
		for _, d := range []r.Cell{r.At(1, 0), r.At(-1, 0), r.At(0, 1), r.At(0, -1)} {
			p := o.Foot.Add(d.Row, d.Col)
			if !s.Fits(p.Center()) {
				continue
			}
			s.Player = p.Center()
			q, dir, ok := fieldAim(s, protocol.TilePayload{Row: o.Foot.Row, Col: o.Foot.Col}, 64)
			if !ok || s.Validate() != nil {
				continue
			}
			tgs := s.Targets(r.Clear, q, dir, 0)
			if len(tgs) == 1 && tgs[0].Status == r.Ready {
				root = q
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no real tree target")
	}
	f = fieldSnapshot(t, s)
	wood, drops := s.Wood, len(s.WoodDrops)
	for n := 0; n < 10; n++ {
		var res Result
		f, res = action(t, f, epoch, "clear", fieldInput(root))
		s = decoded(t, f)
		if res.Affected != 1 || res.ItemID != nil || res.Quantity != 0 || s.Wood != wood {
			t.Fatal("tree direct material credit", res)
		}
		if s.Index(root) < 0 {
			if len(s.WoodDrops) <= drops {
				t.Fatal("missing actual wood drops")
			}
			ids := map[uint64]bool{}
			for _, d := range s.WoodDrops {
				if ids[d.ID] {
					t.Fatal("duplicate drop")
				}
				ids[d.ID] = true
			}
			rejectField(t, f, epoch, "clear", fieldInput(root), ErrInvalidAction)
			break
		}
		if n == 9 {
			t.Fatal("tree never fell")
		}
	}
	s = decoded(t, f)
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("real town travel failed")
	}
	town := fieldSnapshot(t, s)
	for _, kind := range []string{"hoe", "clear", "refill", "strike_surface"} {
		rejectField(t, town, epoch, kind, fieldInput(r.At(59, 94)), ErrInvalidAction)
	}
	rejectField(t, town, epoch, "water_pattern", patternInput(r.At(59, 94), 1), ErrInvalidAction)
}

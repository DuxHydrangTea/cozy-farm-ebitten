package river

import (
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"image"
	"reflect"
	"testing"
)

func TestGroundedBuildingSidesAndIntactReservations(t *testing.T) {
	for _, cas := range []struct {
		kind Kind
		foot image.Rectangle
	}{
		{House, image.Rect(-32, -40, 32, 6)}, {Shed, image.Rect(-32, -40, 32, 7)},
		{Stall, image.Rect(-21, -24, 21, 7)},
	} {
		t.Run(Catalog[cas.kind].Name, func(t *testing.T) {
			s := new(State)
			o := Object{Kind: cas.kind, Foot: At(56, 122)}
			s.Objects = []Object{o}
			s.mark(0)
			p := o.Anchor()
			n := 0
			s.CollisionRects(0, func(q image.Rectangle) bool {
				n++
				if q.Sub(image.Pt(int(p.X), int(p.Y))) != cas.foot {
					t.Fatal(q)
				}
				return true
			})
			if n != 1 || s.Index(o.Foot.Add(0, -2)) != 0 || s.Index(o.Foot.Add(0, 2)) != 0 || !s.Walkable(o.Door()) || s.CanCultivate(o.Foot) {
				t.Fatal("changed land reservation/door")
			}
			s.Player = p.Add(world.Vec{X: -50})
			for range 60 {
				s.Move(1, 0)
			}
			if got := int(s.Player.X - p.X); got != cas.foot.Min.X-4 {
				t.Fatal("west wall", got)
			}
			s.Player = p.Add(world.Vec{X: 50})
			for range 60 {
				s.Move(-1, 0)
			}
			if got := int(s.Player.X - p.X); got != cas.foot.Max.X+3 {
				t.Fatal("east wall", got)
			}
			s.Player = o.Door().Center()
			for range 24 {
				s.Move(0, -1)
			}
			if got := int(s.Player.Y - p.Y); got != cas.foot.Max.Y+2 || s.Nearby(o.Door()) != 0 {
				t.Fatal("door is not reachable at grounded wall", got)
			}
		})
	}
}

func TestOpenHingeOrientationsAndSeams(t *testing.T) {
	// Every 4-neighbor topology, including junctions, chooses a single
	// physical post and always leaves the actual center footbox open.
	for mask := 0; mask < 16; mask++ {
		s := new(State)
		p := At(58, 122)
		s.Objects = append(s.Objects, Object{Kind: Gate, Foot: p})
		s.mark(0)
		for n, d := range [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
			if mask&(1<<n) != 0 {
				s.Objects = append(s.Objects, Object{Kind: Fence, Foot: p.Add(d.Row, d.Col)})
				s.mark(len(s.Objects) - 1)
			}
		}
		c := p.Center()
		g := s.GateGroundAt(p)
		if !s.Walkable(p) || !g.Ground.In(image.Rect(-8, -8, 8, 8)) {
			t.Fatal(mask, g)
		}
		var axis world.Vec
		if g.DrawShift.X != 0 {
			axis.Y = 1
		} else {
			axis.X = 1
		}
		// Exclude crossings with actual fence on one or both sides of a T/X
		// junction; still test the gate cell itself from edge to edge.
		for _, sgn := range []float64{-1, 1} {
			lo, hi := -4., 4.
			if axis.Y != 0 && mask&5 == 0 || axis.X != 0 && mask&10 == 0 {
				lo, hi = -16, 16
			}
			s.Player = c.Add(axis.Scale(lo * sgn))
			for steps := 0; steps < int(hi-lo); steps++ {
				s.Move(axis.X*sgn, axis.Y*sgn)
			}
			if s.Player != c.Add(axis.Scale(hi*sgn)) {
				t.Fatal("center blocked", mask, sgn, s.Player, g)
			}
		}
		xy := world.Vec{X: float64(g.Ground.Min.X+g.Ground.Max.X) / 2, Y: float64(g.Ground.Min.Y+g.Ground.Max.Y) / 2}
		if s.Fits(c.Add(xy)) {
			t.Fatal("post not solid", mask, g)
		}
		if mask == 0 {
			s.Player = c.Add(world.Vec{X: -16})
			s.Move(32, 0)
			if s.Player.X != c.X+16 {
				t.Fatal("unjoined gate must leave both centerlines open")
			}
			s.Player = c.Add(world.Vec{X: 6, Y: -16})
			s.Move(0, 32)
			if s.Player.Y != c.Y-16 {
				t.Fatal("swept through hinge")
			}
			continue
		}
		// A supported end physically meets the rail in the neighboring cell.
		for _, offset := range []float64{-.1, 0, .1} {
			var v world.Vec
			switch g.Tile {
			case 1:
				v = world.Vec{X: 8 + offset, Y: 3}
			case 3:
				v = world.Vec{X: -8 + offset, Y: 3}
			case 8:
				v = world.Vec{Y: -8 + offset}
			case 0:
				v = world.Vec{Y: 8 + offset}
			default:
				t.Fatal(g)
			}
			if s.Fits(c.Add(v)) {
				t.Fatal("rail seam at", v, mask)
			}
		}
	}
}

func TestHingeReorientationAndStockRollback(t *testing.T) {
	s := New()
	p := At(67, 96)
	c := p.Center()
	place := func(k Kind, q Cell) {
		s.Stock[k]++
		if msg := s.Place(Object{Kind: k, Foot: q}, -1, true); msg != "" {
			t.Fatal(k, q, msg)
		}
	}
	s.Stock[Gate]++
	s.Player = c.Add(world.Vec{X: 6, Y: 3})
	stock := s.Stock
	epoch := s.structureEpoch
	for _, commit := range []bool{false, true} {
		if why := s.Place(Object{Kind: Gate, Foot: p}, -1, commit); why == "" || s.Stock != stock || s.structureEpoch != epoch || s.Index(p) >= 0 {
			t.Fatal("gate placed over feet", why)
		}
	}
	s.Player = StarterPosition().Center()
	place(Gate, p)
	s.Player = c.Add(world.Vec{Y: -4})
	s.Stock[Fence]++
	stock = s.Stock
	epoch = s.structureEpoch
	if !s.Fits(s.Player) || s.Place(Object{Kind: Fence, Foot: p.Add(-1, 0)}, -1, true) == "" || s.Stock != stock || s.Index(p.Add(-1, 0)) >= 0 || s.structureEpoch != epoch {
		t.Fatal("new fence rotated hinge into player")
	}
	s.Player = StarterPosition().Center()
	place(Fence, p.Add(0, 1))
	place(Fence, p.Add(-1, 0))
	s.Player = c.Add(world.Vec{Y: -4})
	epoch = s.structureEpoch
	stock = s.Stock
	for _, commit := range []bool{false, true} {
		if why := s.Place(Object{Kind: Fence, Foot: p.Add(2, 2)}, s.Index(p.Add(0, 1)), commit); why == "" {
			t.Fatal("move rotated hinge into player")
		}
	}
	if got := s.ReclaimBuilt(p.Add(0, 1), false); got != ReclaimBlockedHinge || s.structureEpoch != epoch || s.Stock != stock || s.Index(p.Add(0, 1)) < 0 || !s.Fits(s.Player) {
		t.Fatal("removal trapped feet/changed stock", got)
	}
	s.Player = StarterPosition().Center()
	if s.ReclaimBuilt(p.Add(0, 1), false) != ReclaimReturned || s.Stock[Fence] != stock[Fence]+1 || s.GateGroundAt(p).Tile != 8 {
		t.Fatal("safe removal refused")
	}
}

func TestOldPassableGateUnderFeetReload(t *testing.T) {
	s := New()
	p := At(67, 96)
	s.Stock[Gate]++
	if msg := s.Place(Object{Kind: Gate, Foot: p}, -1, true); msg != "" {
		t.Fatal(msg)
	}
	near := p.Center().Add(world.Vec{X: 6, Y: 3})
	s.Player = near
	// Prior normal release could stand here. A running session may not save
	// an invalid current position; only the legacy decode may repair it.
	if s.Fits(near) || !s.legacyPositionWasFree() || s.Validate() == nil {
		t.Fatal("wrong previous/current eligibility")
	}
	data, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	var restored State
	if e = json.Unmarshal(data, &restored); e != nil {
		t.Fatal(e)
	}
	if e = restored.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	after := restored.Player
	if after == near || !restored.Fits(after) || world.Dist2(after, near) > 16*16 || !reflect.DeepEqual(s.Objects, restored.Objects) || s.Stock != restored.Stock || s.Coins != restored.Coins {
		t.Fatal("legacy relocation changed farm")
	}
	if e = restored.ValidateLoaded(); e != nil || restored.Player != after {
		t.Fatal("non-idempotent recovery", e)
	}
	if len(restored.VisitorRoute()) < 2 || restored.Routes() != "" {
		t.Fatal("legacy routes inaccessible")
	}
}

func TestLastColumnGateLegacySole(t *testing.T) {
	s := New()
	s.Stock[Gate]++
	var target Cell
	found := false
	for row := 10; row < Rows-3; row++ {
		p := At(row, Cols-1)
		v := p.Center().Add(world.Vec{X: 4, Y: 3})
		if Land(p) >= Water || s.Index(p) >= 0 || !s.Fits(v) {
			continue
		}
		if why := s.Place(Object{Kind: Gate, Foot: p}, -1, true); why == "" {
			target = p
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no legal right-edge fixture")
	}
	s.Player = target.Center().Add(world.Vec{X: 4, Y: 3})
	if s.Player.X != Cols*Tile-4 || s.Fits(s.Player) || !s.legacyPositionWasFree() {
		t.Fatal("legitimate historical sole not recognized")
	}
	before := s.Player
	if e := s.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	if s.Player == before || !s.Fits(s.Player) {
		t.Fatal("right-edge legacy feet not recovered")
	}
	s.Player = world.Vec{X: Cols*Tile + 1, Y: before.Y}
	bad := s.Player
	if s.ValidateLoaded() == nil || s.Player != bad {
		t.Fatal("truly out-of-world coordinates were silently repaired")
	}
}

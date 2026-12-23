package river

import (
	"encoding/json"
	"image"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestPenGateCrossingAndHouseBase(t *testing.T) {
	for _, k := range []Kind{Barn, Coop} {
		s := New()
		i := -1
		for j, o := range s.Objects {
			if o.Kind == k {
				i = j
				break
			}
		}
		o := s.Objects[i]
		herd := append([]Animal(nil), o.Herd...)
		front := o.Foot.Center()
		s.Player = o.Door().Center()
		if s.Nearby(o.Foot) != i {
			t.Fatal("pen menu unavailable outside", k)
		}
		for range 40 {
			s.Move(0, -1)
		}
		if s.Player.Y != front.Y-24 || !s.Fits(s.Player) {
			t.Fatal("visual gate stopped movement", k, s.Player)
		}
		for range 40 {
			s.Move(0, 1)
		}
		if s.Player != o.Door().Center() {
			t.Fatal("could not leave", k)
		}
		s.Player = front.Add(world.Vec{X: -16, Y: 16})
		s.Move(0, -32)
		if s.Player.Y != front.Y+16 {
			t.Fatal("swept through rail", k)
		}
		s.Player = front.Add(world.Vec{Y: -24})
		for range 100 {
			s.Move(0, -1)
		}
		if s.Player.Y > front.Y-49 || s.Player.Y < front.Y-60 {
			t.Fatal("shelter footprint", k, s.Player.Y-front.Y)
		}
		if !reflect.DeepEqual(herd, o.Herd) || s.CanCultivate(o.Foot) || s.Index(o.Foot) != i {
			t.Fatal("pen reservation or stock changed", k)
		}
	}
}

func TestOffsetPropFeetAndLegacyLoad(t *testing.T) {
	s := New()
	p := At(56, 94)
	s.Stock[Lamp]++
	if why := s.Place(Object{Kind: Lamp, Foot: p, SubRow: 2, SubCol: 3}, -1, true); why != "" {
		t.Fatal(why)
	}
	orig := p.Center()
	lamp := s.Objects[s.Index(p)]
	shift := lamp.Anchor()
	if !s.Fits(orig) || s.Fits(shift) || s.Index(p) < 0 || s.Index(p.Add(0, 1)) >= 0 {
		t.Fatal("sprite offset or reserved tile diverged")
	}
	s.Player = shift.Add(world.Vec{X: 1, Y: 4})
	before := s.Player
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var saved State
	if err = json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if !s.legacyPositionWasFree() {
		t.Fatal("fixture was not legal before")
	}
	if err = saved.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	if !saved.Fits(saved.Player) || saved.Player == before || world.Dist2(saved.Player, before) > 32*32 || !reflect.DeepEqual(saved.Objects, s.Objects) || saved.Coins != s.Coins || saved.Stock != s.Stock {
		t.Fatal("unexpected legacy repair")
	}
	stable := saved.Player
	if err = saved.ValidateLoaded(); err != nil || saved.Player != stable {
		t.Fatal("reload shifted twice", err)
	}
	// Newly placed/moved objects may not trap the current player even if their
	// reserved grid cell is clear. A failed preview must restore the old object.
	s.Player = orig
	if msg := s.Place(Object{Kind: Lamp, Foot: p}, s.Index(p), false); msg == "" || s.Objects[s.Index(p)].Anchor() != shift {
		t.Fatal("offset transition trapped player or changed preview")
	}
}

func TestLegacyLampBesideHousePreservesDoor(t *testing.T) {
	s := New()
	door := s.Objects[0].Door()
	p := door.Add(0, -1)
	if s.Index(p) >= 0 || s.Index(door) >= 0 {
		t.Fatal("starter door setup changed")
	}
	s.Objects = append(s.Objects, Object{Kind: Lamp, Foot: p, SubCol: 3})
	s.mark(len(s.Objects) - 1)
	if s.Fits(door.Center()) {
		t.Fatal("offset no longer blocks literal center")
	}
	data, _ := json.Marshal(s)
	var old State
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatal(err)
	}
	if err := old.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	q := old.doorApproach(door)
	if Locate(q) != door || !old.Fits(q) || old.Objects[len(old.Objects)-1].SubCol != 3 {
		t.Fatal("changed legacy lamp or inaccessible door")
	}
	route := old.VisitorRoute()
	if len(route) < 2 {
		t.Fatal("visitor lost house route")
	}
	old.Player = q
	if old.Nearby(door) != 0 {
		t.Fatal("cannot interact")
	}
	if err := old.Validate(); err != nil {
		t.Fatal("cannot re-save old layout", err)
	}
}

func TestNarrowRailAndFreeCorner(t *testing.T) {
	s := New()
	p := At(56, 94)
	if msg := s.Place(Object{Kind: Fence, Foot: p}, -1, true); msg != "" {
		t.Fatal(msg)
	}
	c := p.Center()
	if s.Fits(c) {
		t.Fatal("thin post inside feet was missed")
	}
	s.Player = c.Add(world.Vec{X: -16, Y: -7.5})
	s.Move(32, 0)
	if s.Player.X != c.X+16 {
		t.Fatal("empty corner of cell still blocks")
	}
	s.Player = c.Add(world.Vec{X: -16, Y: 0})
	s.Move(32, 0)
	if s.Player.X != c.X-16 {
		t.Fatal("tunnelled through isolated post")
	}
	// Diagonal input slides along its free axis, without tunneling across the post.
	s.Player = c.Add(world.Vec{X: -8, Y: -2})
	s.Move(3, 3)
	if s.Player.X != c.X-8 || s.Player.Y != c.Y+1 {
		t.Fatal("corner failed axis slide", s.Player)
	}
}

func TestIndexedContactMatchesAllShapes(t *testing.T) {
	s := New()
	// Include a max-offset bench and a shifted lamp; each can extend beyond
	// the cell on which an old build would have blocked the player.
	for n, k := range []Kind{Bench, Lamp, Planter, Hay, Sign, Barrel, Scarecrow} {
		p := At(56, 126+n*3)
		s.Stock[k]++
		if why := s.Place(Object{Kind: k, Foot: p, SubCol: 3, SubRow: 3}, -1, true); why != "" {
			t.Fatal(k, why)
		}
	}
	var shapes []image.Rectangle
	for i := range s.Objects {
		s.CollisionRects(i, func(q image.Rectangle) bool { shapes = append(shapes, q); return true })
	}
	for row := 45; row < 68; row++ {
		for col := 76; col < 150; col++ {
			for _, delta := range []world.Vec{{}, {X: -7, Y: 7}, {X: 3.5, Y: -3.5}} {
				v := At(row, col).Center().Add(delta)
				want := true
				for _, p := range PlayerContactPoints(v) {
					c := Locate(p)
					land := Land(c)
					want = want && c.Valid() && land != Water && land != Falls
				}
				for _, b := range shapes {
					if v.X-5 < float64(b.Max.X) && v.X+5 >= float64(b.Min.X) && v.Y-5 < float64(b.Max.Y) && v.Y+5 >= float64(b.Min.Y) {
						want = false
						break
					}
				}
				if s.Fits(v) != want {
					t.Fatalf("broad phase mismatch at %v", v)
				}
			}
		}
	}
}

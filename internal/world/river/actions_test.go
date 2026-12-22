package river

import (
	"math"
	"testing"
)

func TestGateDetour(t *testing.T) {
	s := New()
	// Leave just the south approach to the door open.
	for _, c := range []int{91, 93} {
		if msg := s.Place(Object{Kind: Fence, Foot: At(50, c)}, -1, true); msg != "" {
			t.Fatal(msg)
		}
	}
	pos := At(51, 92)
	if s.Place(Object{Kind: Fence, Foot: pos}, -1, true) == "" || s.Index(pos) != -1 {
		t.Fatal("sealed in")
	}
	s.Stock[Gate] = 1
	if msg := s.Place(Object{Kind: Gate, Foot: pos}, -1, true); msg != "" {
		t.Fatal(msg)
	}
	for _, p := range s.VisitorRoute() {
		if !s.Walkable(p) {
			t.Fatal(p)
		}
	}
}
func TestMovingAndWaking(t *testing.T) {
	s := New()
	o := s.Objects[0]
	o.Foot = At(48, 94)
	if s.Place(o, 0, false) != "" || s.Objects[0].Foot == o.Foot {
		t.Fatal("preview mutated state")
	}
	if msg := s.Place(o, 0, true); msg != "" {
		t.Fatal(msg)
	}
	s.Player = o.Door().Center()
	s.Minutes = Day + 120
	s.Interact(o.Foot)
	if s.Minutes != Day+360 || Locate(s.Player) != o.Door() {
		t.Fatal(s.Minutes, s.Player)
	}
	s.Objects[1].Stored = 17
	if msg := s.Place(Object{Kind: Shed, Foot: At(51, 101)}, 1, true); msg != "" || s.Objects[1].Stored != 17 {
		t.Fatal(msg)
	}
}
func TestUnlockAndReturn(t *testing.T) {
	s := New()
	for i := 0; i < 4; i++ {
		p := At(59, 94+i)
		s.Fields[p.ID()] = Plot{Moist: 100, Growth: 1, Planted: true}
		s.Use(Reap, p, At(1, 0), 0)
	}
	if s.Stock[Lamp] != 1 {
		t.Fatal(s.Stock)
	}
	o := Object{Kind: Lamp, Foot: At(52, 94), SubCol: 2, SubRow: 1}
	if msg := s.Place(o, -1, true); msg != "" {
		t.Fatal(msg)
	}
	if !s.Remove(s.Index(o.Foot)) || s.Stock[Lamp] != 1 {
		t.Fatal("refund")
	}
	s.Acquire(Lamp, true)
	s.Acquire(Lamp, false)
	if s.Stock[Lamp] != 3 {
		t.Fatal("blueprint")
	}
}
func TestDayWeather(t *testing.T) {
	s := New()
	s.Minutes = Day - 1
	s.Phase = 3
	s.Remaining = 40
	s.Advance(1)
	if s.Minutes != Day || s.Fields[At(59, 94).ID()].Moist <= 80 {
		t.Fatal("midnight rain")
	}
	for range 4000 {
		prev := s.Rain()
		s.Advance(1)
		if math.Abs(prev-s.Rain()) > .04 {
			t.Fatal(prev, s.Rain())
		}
	}
	for _, p := range []Cell{{0, 0}, {127, 199}, {127, 0}, {0, 199}} {
		if Locate(p.Center()) != p || From(p.ID()) != p {
			t.Fatal(p)
		}
	}
}
func TestReclaimBeyondYard(t *testing.T) {
	s := New()
	dir := At(1, 0)
	for i := 0; i < 700; i++ {
		p := At(15+i/70, 10+i%70)
		s.Use(Clear, p, dir, 0)
		if s.Use(Hoe, p, dir, 0) != 1 || s.Use(Hoe, p, dir, 0) != 1 || s.Use(Sow, p, dir, 0) != 1 {
			t.Fatal(p)
		}
	}
	if len(s.Fields) != 715 {
		t.Fatal(len(s.Fields))
	}
}

func TestTwoHoePasses(t *testing.T) {
	s := New()
	p, d := At(59, 94), At(1, 0)
	s.Use(Clear, p, d, 0)
	water := s.Can
	if s.Use(Hoe, p, d, 0) != 1 || !s.Fields[p.ID()].Bare || s.Use(Sow, p, d, 0) != 0 || s.Use(Pour, p, d, 0) != 0 || s.Can != water {
		t.Fatal("first pass must only uncover soil")
	}
	if s.Use(Hoe, p, d, 0) != 1 || s.Fields[p.ID()].Bare || s.Use(Hoe, p, d, 0) != 0 || s.Use(Pour, p, d, 0) != 1 || s.Fields[p.ID()].Moist != 100 || s.Use(Sow, p, d, 0) != 1 {
		t.Fatal("second pass must enable watering and planting")
	}
}

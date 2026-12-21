package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverActions(t *testing.T) {
	s := r.New()
	g := riverGame{s: s, dir: r.At(1, 0), moving: -1, tool: r.Pour}
	s.Player = r.At(58, 95).Center()
	s.Level = 2
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	step(riverInput{use: true, down: true})
	for range 50 {
		step(riverInput{down: true})
	}
	if g.charge() != 2 {
		t.Fatal(g.charge())
	}
	step(riverInput{cancel: true, down: true})
	step(riverInput{})
	if s.Can != 20 || g.held != 0 {
		t.Fatal("cancel")
	}
	step(riverInput{use: true, down: true})
	step(riverInput{})
	if s.Can != 19 {
		t.Fatal("tap")
	}
	s.Player = s.Objects[0].Door().Center()
	g.dir = r.At(-1, 0)
	step(riverInput{build: true})
	step(riverInput{move: true})
	if g.moving != 0 {
		t.Fatal("pick up house")
	}
	old := s.Objects[0].Foot
	step(riverInput{dx: 1})
	step(riverInput{cancel: true})
	if g.moving != -1 || s.Objects[0].Foot != old {
		t.Fatal("cancel relocation")
	}
	for _, p := range []r.Cell{r.At(0, 0), r.At(0, 199), r.At(127, 0), r.At(127, 199)} {
		s.Player = p.Center()
		x, y := g.origin()
		if x < 0 || x > 2560 || y < 0 || y > 1688 {
			t.Fatal(x, y)
		}
	}
}

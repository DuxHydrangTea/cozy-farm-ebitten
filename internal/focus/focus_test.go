package focus

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func TestWorkingFieldTieAndExactIdentity(t *testing.T) {
	g := farm.New()
	a, b := g.PlotPos(0), g.PlotPos(1)
	g.Player = a.Add(b).Scale(.5)
	g.Inv[farm.WheatSeed] = 6
	l := Candidates(&g)
	if l.Count < 2 || l.Items[0].Target != (farm.Target{Kind: "plot", Index: 0}) || l.Items[1].Target != (farm.Target{Kind: "plot", Index: 1}) {
		t.Fatal(l.Count, l.Items[:l.Count])
	}
	var s Selector
	if !s.Cycle(&g, 1) || s.Last.Index != 0 || !s.Cycle(&g, 1) || s.Last.Index != 1 {
		t.Fatal(s)
	}
	a1, ok := s.Chosen(&g)
	if !ok || a1.Point != b || g.Inv[farm.WheatSeed] != 6 || g.Plots[1].Crop != 0 {
		t.Fatal("listing/cycling mutated field")
	}
	g.Player = world.GateFarm
	if _, ok := s.Chosen(&g); ok {
		t.Fatal("stale selection recovered as nearest")
	}
}
func TestTownStrictNPCAndClosedLandmarkRadii(t *testing.T) {
	g := farm.New()
	g.Area = farm.Town
	g.Player = world.GateTown.Add(world.Vec{X: 85})
	l := Candidates(&g)
	if l.Count < 1 || l.Items[0].Target.Kind != "gate" {
		t.Fatal(l.Count)
	}
	g.Player.X += .001
	if l := Candidates(&g); l.Count > 0 && l.Items[0].Target.Kind == "gate" {
		t.Fatal("outside gate")
	}
	p := town.Positions(g.Day, g.Clock)[0]
	near := func(x float64) bool {
		g.Player = p.Add(world.Vec{X: x})
		l := Candidates(&g)
		for _, e := range l.Items[:l.Count] {
			if e.Target == (farm.Target{Kind: "npc", Index: 0}) {
				return true
			}
		}
		return false
	}
	if !near(75.99) || near(76) {
		t.Fatal("NPC talk reach must be strictly less than 76")
	}
	g.Player = world.FestivalPos
	var s Selector
	if !s.Cycle(&g, -1) {
		t.Fatal("no bulletin")
	}
	g.Area = farm.Farm
	if _, ok := s.Chosen(&g); ok {
		t.Fatal("cross area stale")
	}
}
func TestNoCandidateAndConflictingCommands(t *testing.T) {
	g := farm.New()
	g.Player = world.Vec{X: math.NaN(), Y: 300}
	var s Selector
	if s.Cycle(&g, 1) || s.Active {
		t.Fatal("NaN candidate")
	}
	if Key(false, false, false, true, true, true) != Nothing || Key(false, true, false, false, false, true) != Next || Key(false, true, true, false, false, true) != Previous || Key(true, true, true, true, true, true) != Close {
		t.Fatal("edge precedence")
	}
}

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverPenWidthKeepsLegalCenterAndOccupancy(t *testing.T) {
	for _, k := range []r.Kind{r.Barn, r.Coop} {
		s, i, _ := customRenderPenFixture(t, k)
		g := &riverGame{s: s}
		st, ok := s.PenRenderStatusAt(i)
		if !ok || st.Reason != r.PenReady {
			t.Fatal("fixture invalid")
		}
		full, _ := s.PenStatusAt(i)
		inside := map[r.Cell]bool{}
		for _, c := range full.Region {
			inside[c] = true
		}
		before, _ := json.Marshal(s)
		p := g.makePenPathPlan(s.Objects[i], i, st)
		for _, c := range st.ServiceLane {
			if g.customPenPathCell(st, i, c) && !p.cells[c] {
				t.Fatal("original center lost", c)
			}
		}
		for _, c := range p.order {
			if (!inside[c] && !p.gateGround[c]) || r.Land(c) != r.Grass {
				t.Fatal("visual path crossed pen region/terrain", c)
			}
			if _, field := s.Fields[c.ID()]; field {
				t.Fatal("visual path painted a crop plot", c)
			}
			if j := s.Index(c); j >= 0 && !p.gateGround[c] && (j == i || !penPathCosmeticKind(s.Objects[j].Kind)) {
				t.Fatal("visual path painted a building, rail or non-cosmetic object", c)
			}
		}

		after, _ := json.Marshal(s)
		if !bytes.Equal(before, after) {
			t.Fatal("visual plan changed state")
		}
	}
}

func TestRiverPenWidthCacheSessionAndFieldInvalidation(t *testing.T) {
	s, i, _ := customRenderPenFixture(t, r.Barn)
	g := &riverGame{s: s}
	plans := g.penPathPlans(g.customPenRenderStatus())
	ref := g.penPathCache.revision
	if len(plans) == 0 || g.penPathCache.owner != s {
		t.Fatal("cache not built")
	}
	for c := range plans[i].wide {
		if plans[i].narrow(c) {
			t.Fatal("bad width projection")
		}
	}
	if got := g.penPathPlans(g.customPenRenderStatus()); len(got) != len(plans) || g.penPathCache.revision != ref {
		t.Fatal("unchanged layout rebuilt")
	}
	// This is the actual simulation hook invoked on changes in field
	// occupancy and pen-level changes; structure moves also invalidate ref.
	s.InvalidatePenLayout()
	g.penPathPlans(g.customPenRenderStatus())
	if g.penPathCache.revision == ref {
		t.Fatal("field/layout revision failed to invalidate width plan")
	}
	g.s = r.New()
	g.penPathPlans(g.customPenRenderStatus())
	if g.penPathCache.owner != g.s {
		t.Fatal("profile switch retained old width plan")
	}
}

func TestRiverPenWidthCosmeticWhitelist(t *testing.T) {
	for k := r.Kind(0); k < r.Count; k++ {
		want := k == r.Bloom || k == r.Lamp || k == r.Bench || k == r.Hay || k == r.Barrel || k == r.Planter
		if penPathCosmeticKind(k) != want {
			t.Fatal("unapproved object kind in path ground whitelist", k)
		}
	}
}

func TestRiverPenWidthTrueGatePorts(t *testing.T) {
	for _, kind := range []r.Kind{r.Barn, r.Coop} {
		s, i, _ := customRenderPenFixture(t, kind)
		g := &riverGame{s: s}
		st, _ := s.PenRenderStatusAt(i)
		full, _ := s.PenStatusAt(i)
		before, _ := json.Marshal(s)
		p := g.makePenPathPlan(s.Objects[i], i, st)
		for _, gate := range full.Gates {
			if !p.gateGround[gate] {
				continue
			}
			idx := s.Index(gate)
			if idx < 0 || s.Objects[idx].Kind != r.Gate || !p.wide[gate] {
				t.Fatal("not actual native gate", gate)
			}
			neighbors := 0
			for _, dirs := range penWidthDirs {
				for _, d := range dirs {
					q := gate.Add(d.Row, d.Col)
					if !p.gateGround[q] {
						continue
					}
					j := s.Index(q)
					if j < 0 || s.Objects[j].Kind != r.Fence || !p.wide[q] {
						t.Fatal("unexpected gate neighbor", q)
					}
					neighbors++
				}
			}
			if neighbors != 2 {
				t.Fatal("gate must have exactly two rail flanks", gate, neighbors)
			}
		}
		if len(p.gateGround) != 3 {
			t.Fatal("fixture should have one exact three-cell gate ground strip", p.gateGround)
		}
		after, _ := json.Marshal(s)
		if !bytes.Equal(before, after) {
			t.Fatal("ground changed actual gate/state")
		}
	}
	s := r.New()
	g := &riverGame{s: s}
	for i, o := range s.Objects {
		if o.IsCustomPen() || !o.Kind.Pen() {
			continue
		}
		p := g.makePenPathPlan(o, i, r.PenRenderStatus{})
		if len(p.gateGround) > 2 {
			t.Fatal("too many Standard rail flanks", o.Foot)
		}
		for _, c := range p.order {
			if !r.PenRailPresent(o, c) {
				continue
			}
			if !p.gateGround[c] || c.Row != o.Foot.Row || (c.Col != o.Foot.Col-1 && c.Col != o.Foot.Col+1) || !p.wide[o.Foot] || !p.wide[c] {
				t.Fatal("painted unrelated Standard rail", c)
			}
		}
	}
}

func TestRiverPenWidthStandardReadOnlyRevision(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	before, _ := json.Marshal(s)
	key := s.PenVisualRevision()
	for range 3 {
		plans := g.penPathPlans(nil)
		if len(plans) == 0 {
			t.Fatal("no Standard plan")
		}
		_ = g.penRoadJoins(nil, plans)
		if s.PenVisualRevision() != key {
			t.Fatal("Standard visual planning initialized transaction session")
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("Standard visual planning mutated save")
	}
}

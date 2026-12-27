package river

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func TestBuildingClearanceProtectsPreparedSoilOnSidesAndCorners(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cell    Cell
		wet     float64
		growth  float64
		planted bool
	}{
		{"dry empty", At(58, 86), 0, 0, false},
		{"watered empty", At(58, 86), 100, 0, false},
		{"unripe diagonal", At(58, 88), 60, .4, true},
		{"ripe diagonal", At(58, 88), 62, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.Coins += WarehouseBuildPrice
			if got := s.Acquire(Shed, false); s.Stock[Shed] != 1 {
				t.Fatal("warehouse setup failed", got)
			}
			o := Object{Kind: Shed, Foot: At(57, 85)}
			d := At(-1, 0)
			p := tc.cell
			if reason := s.Place(o, -1, false); reason != "" || o.Covers(p) || s.Use(Hoe, p, d, 0) != 1 {
				t.Fatalf("expected an otherwise legal building and tilled nonoverlap: %q", reason)
			}
			if tc.planted && s.Use(Sow, p, d, 0) != 1 {
				t.Fatal("could not plant legal pre-existing plot")
			}
			f := s.Fields[p.ID()]
			f.Moist, f.Growth = tc.wet, tc.growth
			s.Fields[p.ID()] = f
			grid, stock, objects, fields, coins, wood, water := s.grid, s.Stock, slices.Clone(s.Objects), maps.Clone(s.Fields), s.Coins, s.Wood, s.Can
			for _, commit := range []bool{false, true} {
				if got := s.Place(o, -1, commit); got != PreparedPlotClearance {
					t.Fatalf("commit=%v did not refuse newly inaccessible soil: %q", commit, got)
				}
				if s.grid != grid || s.Stock != stock || !reflect.DeepEqual(s.Objects, objects) || !maps.Equal(s.Fields, fields) ||
					s.Coins != coins || s.Wood != wood || s.Can != water || !s.CanCultivate(p) || s.Routes() != "" {
					t.Fatal("preview/commit changed the existing fields, grid, stock, materials or access")
				}
			}
		})
	}
}

func TestBuildingClearanceLeavesBareGroundAndNoninteractiveNeighbors(t *testing.T) {
	p, d := At(58, 86), At(-1, 0)
	s := New()
	s.Coins += WarehouseBuildPrice
	if got := s.Acquire(Shed, false); s.Stock[Shed] != 1 {
		t.Fatal("warehouse setup failed", got)
	}
	s.Fields[p.ID()] = Plot{Bare: true}
	o := Object{Kind: Shed, Foot: At(57, 85)}
	if why := s.Place(o, -1, false); why != "" {
		t.Fatal("bare neighbor blocked a preview", why)
	}
	if why := s.Place(o, -1, true); why != "" || s.Fields[p.ID()] != (Plot{Bare: true}) {
		t.Fatal("bare neighbor blocked or was changed by a placement", why)
	}
	if s.CanCultivate(p) || s.Routes() != "" {
		t.Fatal("construction should still reserve bare ground beside it, without changing routes")
	}
	for _, k := range []Kind{Fence, Bloom} {
		s = New()
		s.Stock[k] = 1
		if s.Use(Hoe, p, d, 0) != 1 {
			t.Fatal("could not till neighbor")
		}
		if why := s.Place(Object{Kind: k, Foot: p.Add(-1, 0)}, -1, true); why != "" || !s.CanCultivate(p) ||
			s.Targets(Sow, p, d, 0)[0].Status != Ready || s.Routes() != "" {
			t.Fatalf("noninteractive type %v wrongly reserved its next cell or broke routes: %q", k, why)
		}
	}
}

func TestMovingBuildingPreservesNewSoilAndRecoversOldBlockedPair(t *testing.T) {
	s := New()
	p, d := At(58, 86), At(-1, 0)
	origin := At(51, 100)
	i := s.Index(origin)
	if i < 0 || s.Objects[i].Kind != Shed || s.Use(Hoe, p, d, 0) != 1 {
		t.Fatal("missing real movable starter Shed or tilled cell")
	}
	s.Objects[i].Stored = 23
	move := Object{Kind: Shed, Foot: At(57, 85)}
	snapshot, grid, stock := s.Objects[i], s.grid, s.Stock
	for _, commit := range []bool{false, true} {
		if got := s.Place(move, i, commit); got != PreparedPlotClearance || !reflect.DeepEqual(s.Objects[i], snapshot) || s.grid != grid ||
			s.Stock != stock || !s.CanCultivate(p) {
			t.Fatalf("moving onto a new cultivation buffer did not preserve original shed and soil: %q", got)
		}
	}
	// This is valid pre-policy data: place the shed with no new tilled cell,
	// then restore the blocked legacy field and keep it harvestable.
	delete(s.Fields, p.ID())
	if got := s.Place(move, i, true); got != "" {
		t.Fatal("without a prepared neighbor, move must be legal", got)
	}
	old := Plot{Moist: 48, Planted: true, Crop: CropTomato, Growth: 1}
	s.Fields[p.ID()] = old
	if s.CanCultivate(p) || s.Validate() != nil {
		t.Fatal("expected historically valid adjacent farm")
	}
	if got := s.Place(move, i, false); got != "" {
		t.Fatal("same already-blocked pair wrongly rejected", got)
	}
	shift := Object{Kind: Shed, Foot: At(57, 86)}
	if got := s.Place(shift, i, true); got != "" || s.CanCultivate(p) || s.Fields[p.ID()] != old || s.Objects[i].Stored != 23 {
		t.Fatalf("sliding an old blocker without newly blocking the same field must be allowed: %q", got)
	}
	safe := Object{Kind: Shed, Foot: At(57, 90)}
	if got := s.Place(safe, i, false); got != "" {
		t.Fatal("preview should allow a recovery move", got)
	}
	if got := s.Place(safe, i, true); got != "" || !s.CanCultivate(p) || s.Fields[p.ID()] != old || s.Objects[i].Stored != 23 ||
		s.Stock != stock || s.Routes() != "" {
		t.Fatalf("safe relocation did not recover a legacy plot, stored cargo or routes: %q", got)
	}
}

func TestBuildingClearanceBoundsAndNoHeapWork(t *testing.T) {
	for corner, want := range map[Cell][]Cell{
		At(0, 0):           {At(0, 0), At(0, 1), At(1, 0), At(1, 1)},
		At(Rows-1, Cols-1): {At(Rows-2, Cols-2), At(Rows-2, Cols-1), At(Rows-1, Cols-2), At(Rows-1, Cols-1)},
	} {
		var got []Cell
		for p := range corner.cultivationNeighborhood {
			got = append(got, p)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("corner wrapped across map: %v", got)
		}
	}
	s := New()
	blocked := Object{Kind: Shed, Foot: At(57, 85)}
	safe := Object{Kind: Shed, Foot: At(57, 90)}
	s.Fields[At(58, 86).ID()] = Plot{Moist: 1}
	if a := testing.AllocsPerRun(64, func() {
		if !s.blocksPreparedPlot(blocked) || s.blocksPreparedPlot(safe) {
			panic("incorrect test fixture")
		}
	}); a != 0 {
		t.Fatalf("small clearance query allocates %.1f times per run", a)
	}
}

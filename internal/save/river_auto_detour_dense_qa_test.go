package save

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Opt-in: use an explicitly supplied, disposable dense farm QA fixture.
// No artist assets or save data are committed, and the supplied source is
// never written. Discover the actual longest fence from the loaded state.
func TestRiverAutoDetourDenseQAFixture(t *testing.T) {
	source := os.Getenv("COZY_QA_DETOUR_SAVE")
	if source == "" {
		t.Skip("opt-in dense farm QA witness")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "river.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	fences := map[r.Cell]bool{}
	for _, o := range s.Objects {
		if o.Kind == r.Fence {
			fences[o.Foot] = true
		}
	}
	n := 0
	var start, axis r.Cell
	for c := range fences {
		for _, d := range []r.Cell{{Row: 1}, {Col: 1}} {
			if fences[c.Add(-d.Row, -d.Col)] {
				continue
			}
			k := 0
			for fences[c.Add(k*d.Row, k*d.Col)] {
				k++
			}
			// Tie-break by cell ID for deterministic logs.
			if k > n || k == n && c.ID() < start.ID() {
				n, start, axis = k, c, d
			}
		}
	}
	if n < 8 {
		t.Fatal("dense fixture lacks long rail run", n)
	}
	mid := start.Add((n/2)*axis.Row, (n/2)*axis.Col).Center()
	// Approach the longest fence perpendicular to its axis.
	forward := world.Vec{X: float64(axis.Row), Y: float64(axis.Col)}
	p := world.Vec{}
	found := false
	for _, side := range []float64{1, -1} {
		dir := forward.Scale(side)
		for d := 0.; d <= 18; d += .25 {
			q := mid.Add(dir.Scale(-d))
			if s.Fits(q) && !s.Fits(q.Add(dir.Scale(.35))) {
				p = q
				forward = dir
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no valid approach to actual long fence", start, n)
	}
	s.Player = p
	var a r.DetourAssist
	var v world.Vec
	for i := 0; i < 180; i++ {
		old := s.Player
		var helped bool
		v, helped = s.MoveWithDetour(v, forward, false, false, true, &a)
		if helped || !s.Fits(s.Player) || math.Sqrt(world.Dist2(old, s.Player)) > 1.75+1e-8 {
			t.Fatal("long rail incorrectly caused detour or intersection", i, s.Player, helped)
		}
	}
	if world.Dist2(s.Player, p) > 1 {
		t.Fatal("repeated hold drifted along long rail", s.Player, p)
	}
	t.Logf("dense fixture: %d fields, %d objects; long fence %d cells, held 180 ticks without auto drift", len(s.Fields), len(s.Objects), n)

	// Use an actual rail endpoint or neighbouring prop to witness release
	// during an assist, then save/reopen at exactly that legal position.
	witness := false
	for _, end := range []r.Cell{start, start.Add((n-1)*axis.Row, (n-1)*axis.Col)} {
		center := end.Center()
		for y := -20; y <= 20 && !witness; y++ {
			for x := -20; x <= 20 && !witness; x++ {
				for _, frac := range []float64{.25, .75} {
					q := center.Add(world.Vec{X: float64(x) + frac, Y: float64(y) + frac})
					if !s.Fits(q) {
						continue
					}
					for _, dir := range []world.Vec{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
						if s.Fits(q.Add(dir.Scale(.35))) {
							continue
						}
						s.Player = q
						a.Reset()
						v, helped := s.MoveWithDetour(world.Vec{}, dir, false, false, true, &a)
						if !helped || s.Routes() != "" {
							continue
						}
						before := s.Player
						_, helped = s.MoveWithDetour(v, world.Vec{}, false, false, true, &a)
						if helped || a.Active() || s.Player != before {
							t.Fatal("release continued a dense-fixture assist")
						}
						if err = SaveRiverObserved(path, s, &rev); err != nil {
							t.Fatal(err)
						}
						loaded, _, err := OpenRiverObserved(path)
						if err != nil || loaded.Player != before || len(loaded.Objects) != len(s.Objects) || len(loaded.Fields) != len(s.Fields) || loaded.Coins != s.Coins || loaded.Version != s.Version {
							t.Fatal("dense fixture round trip mismatch", err)
						}
						var fresh r.DetourAssist
						loaded.MoveWithDetour(world.Vec{}, world.Vec{}, false, false, true, &fresh)
						if fresh.Active() || loaded.Player != before {
							t.Fatal("reload resumed detour")
						}
						t.Logf("released on real dense rail/prop edge %v; F5/reload kept %v", q, before)
						witness = true
						break
					}
					if witness {
						break
					}
				}
			}
		}
		if witness {
			break
		}
	}
	if !witness {
		t.Fatal("no dense fixture edge with safe saved witness")
	}
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatal("input fixture modified", err)
	}
}

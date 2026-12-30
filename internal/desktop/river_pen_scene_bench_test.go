package desktop

import (
	"os"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// CPU-only seam, no GPU/present. Supply the same authorized detached QA
// fixture to both versions; by default use a legal synthetic 12-animal pen.
func BenchmarkRiverPenSceneCache(b *testing.B) {
	var a, z *r.State
	if path := os.Getenv("COZY_QA_RENDER_FIXTURE"); path != "" {
		var err error
		a, err = save.OpenRiver(path)
		if err != nil {
			b.Fatal(err)
		}
		z, err = save.OpenRiver(path)
		if err != nil {
			b.Fatal(err)
		}
	} else {
		a, _, _ = customRenderPenFixture(b, r.Barn)
		z, _, _ = customRenderPenFixture(b, r.Barn)
	}
	for _, name := range []string{"baseline-warm", "candidate-warm", "baseline-snapshot", "candidate-snapshot"} {
		b.Run(name, func(b *testing.B) {
			g := &riverGame{s: a}
			_, want, _ := g.penSceneGeometry()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if name == "baseline-snapshot" || name == "candidate-snapshot" {
					next := z
					if g.s == z {
						next = a
					}
					if name == "baseline-snapshot" {
						g.penPathCache = riverPenPathCache{}
					} else {
						g.rebindPenSceneSnapshot(next, true)
					}
					g.s = next
				}
				if name == "baseline-warm" || name == "baseline-snapshot" {
					st := g.customPenRenderStatus()
					p := g.penPathPlans(st)
					_ = g.penRoadJoins(st, p)
				} else {
					_, _, _ = g.penSceneGeometry()
				}
			}
			b.StopTimer()
			if !reflect.DeepEqual(g.penPathCache.plans, want) {
				b.Fatal("geometry changed")
			}
		})
	}
}

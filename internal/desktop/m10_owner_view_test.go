package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestM10OwnerStartAndAdjacentTransferHaveFixedOrdinaryWorld(t *testing.T) {
	var before farm.State
	var lens world.Camera
	for _, n := range []string{"transplant-before", "transplant-after", "farm-start"} {
		s, m, e := ownerScene(n)
		if e != nil {
			t.Fatal(e)
		}
		g := Game{state: s, opt: Options{Demo: true}, w: m.Width, h: m.Height, vi: true}
		g.camera = world.Camera{Target: world.Vec{X: m.CameraX, Y: m.CameraY}, Offset: world.Vec{X: float64(m.Width) / 2, Y: float64(m.Height) / 2}, Zoom: m.Zoom}
		if e = g.prepareOwnerReview(&m); e != nil {
			t.Fatal(e)
		}
		if g.menu != playing || g.opt.Save != nil || g.opt.SavePhoto != nil {
			t.Fatal("not a private ordinary sandbox", n)
		}
		switch n {
		case "transplant-before":
			before, lens = g.state, g.camera
		case "transplant-after":
			want := before
			want.Plots[1], want.Plots[2] = want.Plots[2], want.Plots[1]
			if !saveEquivalentReview(want, g.state) || lens != g.camera {
				t.Fatal("unmatched source/destination frame", lens, g.camera)
			}
		case "farm-start":
			if s != farm.New() || g.state != s || g.w != 960 || g.h != 600 || g.vi {
				t.Fatal("not ordinary English startup", s.Player, g.state.Player)
			}
			c := g.fit(true, s.Player.X, s.Player.Y)
			if g.camera != c {
				t.Fatal("not normal boot camera")
			}
		}
	}
}
func saveEquivalentReview(a, b farm.State) bool { return a == b }

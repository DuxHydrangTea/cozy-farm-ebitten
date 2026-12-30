//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Actual renderer gate: transfer warm geometry to an independent, identical
// custom-pen snapshot, then use the fresh legacy callback renderer as oracle.
// The asset root must be explicitly provided by the operator.
func TestPenSceneCacheNativeSnapshotParity(t *testing.T) {
	s, i, _ := customRenderPenFixture(t, r.Barn)
	next, _, _ := customRenderPenFixture(t, r.Barn)
	g := customPenNativeGame(t, s)
	runCustomPenNative(t, g, func() error {
		_, first, _ := g.penSceneGeometry()
		next.Coins += 73
		g.rebindPenSceneSnapshot(next, true)
		g.s = next
		if reflect.ValueOf(g.penPathCache.plans).UnsafePointer() != reflect.ValueOf(first).UnsafePointer() {
			return fmt.Errorf("geometry rebuilt on same-layout snapshot")
		}
		canvas := e.NewImage(1280, 720)
		defer canvas.Deallocate()
		a, b := make([]byte, 1280*720*4), make([]byte, 1280*720*4)
		foot := next.Objects[i].Foot
		for _, minute := range []int{720, 22 * 60} {
			next.Minutes = minute
			for _, offset := range []r.Cell{r.At(0, 0), r.At(7, -4)} {
				p := foot.Add(offset.Row, offset.Col).Center()
				cam := riverCamera{x: 2 * (int(p.X) - 320), y: 2 * (int(p.Y) - 180), px: framePlayer(next.Player.X), py: framePlayer(next.Player.Y)}
				before, _ := json.Marshal(next)
				render := func(legacy bool, pixels []byte) riverTileSourceTrace {
					canvas.Clear()
					g.view.Clear()
					g.foreground.Clear()
					g.playerLayer.Clear()
					g.wind.begin(g.frame, next.Rain())
					trace := g.drawFarmSceneCropQueue(canvas, cam, 640, 360, 2, false, legacy)
					canvas.ReadPixels(pixels)
					return trace
				}
				cached := render(false, a)
				g.penPathCache = riverPenPathCache{} // force independent cold legacy oracle
				cold := render(true, b)
				after, _ := json.Marshal(next)
				if !bytes.Equal(a, b) || !reflect.DeepEqual(cached, cold) || !bytes.Equal(before, after) {
					return fmt.Errorf("pixel/trace/state parity minute=%d offset=%v", minute, offset)
				}
				if len(g.farmDepthScratch) != 0 || cap(g.farmDepthScratch) > riverFarmDepthScratchMax {
					return fmt.Errorf("scratch not retired")
				}
				for _, z := range g.farmDepthScratch[:cap(g.farmDepthScratch)] {
					if z.draw != nil || z.object != 0 || z.foot != 0 || z.alpha != 0 {
						return fmt.Errorf("scratch retained draw/data")
					}
				}
			}
		}
		t.Log("4 exact native RGBA comparisons: custom pen, day/night, rebind/cold, typed object vs legacy")
		return nil
	})
}

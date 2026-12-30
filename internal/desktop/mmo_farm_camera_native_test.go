//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOFarmCameraHUDInsetsAndCellProjection(t *testing.T) {
	for _, q := range []r.Cell{r.At(0, 0), r.At(0, r.Cols-1), r.At(r.Rows-1, 0), r.At(r.Rows-1, r.Cols-1)} {
		t.Run(qName(q), func(t *testing.T) {
			cam := mmoFarmCameraPixels(q.Center(), q.Center())
			wantX, wantY := 0, -mmoFarmHUDHeight
			if q.Col != 0 {
				wantX = r.Cols*r.Tile*2 - 1280
			}
			if q.Row != 0 {
				wantY = r.Rows*r.Tile*2 - mmoFarmWorldBottom
			}
			if cam.x != wantX || cam.y != wantY {
				t.Fatalf("camera %+v want %d,%d", cam, wantX, wantY)
			}
			// Every one of the actual cell's 32x32 rendered pixels is
			// clickable, and exact adjacent boundary pixels floor correctly.
			sx, sy := q.Col*32-cam.x, q.Row*32-cam.y
			for y := sy; y < sy+32; y++ {
				for x := sx; x < sx+32; x++ {
					if !mmoFarmViewportContains(x, y) || r.Locate(cam.worldAt(x, y)) != q {
						t.Fatalf("pixel %d,%d", x, y)
					}
				}
			}
			if r.Locate(cam.worldAt(sx-1, sy-1)) != q.Add(-1, -1) {
				t.Fatal("tile boundary")
			}
		})
	}
	// Negative origin and odd pixel translations must floor rather than
	// truncate a negative world coordinate back into the first tile.
	for _, y := range []int{-86, -85, -61, -17, -1, 0, 1, 63, 3470} {
		cam := riverCamera{x: 17, y: y}
		for row := 0; row < r.Rows; row++ {
			q := r.At(row, 23)
			sx, sy := q.Col*32+16-cam.x, q.Row*32+16-cam.y
			if r.Locate(cam.worldAt(sx, sy)) != q {
				t.Fatalf("odd %d %+v", y, q)
			}
		}
	}
	if r.Locate((riverCamera{y: -86}).worldAt(0, 85)).Valid() {
		t.Fatal("above-world click became row 0")
	}
	if mmoFarmViewportContains(0, 85) || mmoFarmViewportContains(0, 626) || mmoFarmViewportContains(1280, 86) {
		t.Fatal("HUD leak")
	}
}

func qName(q r.Cell) string {
	switch {
	case q.Row == 0 && q.Col == 0:
		return "top-left"
	case q.Row == 0:
		return "top-right"
	case q.Col == 0:
		return "bottom-left"
	default:
		return "bottom-right"
	}
}

func TestMMOFarmCameraElapsedFollowRateAndReset(t *testing.T) {
	s := mmoFarmCameraScope{session: 1}
	start := time.Unix(1700000000, 0)
	startPos := world.Vec{X: 1200, Y: 900}
	lags := []float64{}
	for _, hz := range []int{30, 60, 144} {
		var c mmoFarmCameraRuntime
		c.present(s, startPos, 0, start, true, false)
		var maxStep float64
		for i := 1; i <= hz*2; i++ {
			pos := startPos.Add(world.Vec{X: 105 * float64(i) / float64(hz)})
			prev := c.drawn
			now := start.Add(time.Duration(i) * time.Second / time.Duration(hz))
			got := c.present(s, pos, i, now, true, false)
			if got.x < prev.x || got.x > mmoFarmCameraPixels(pos, pos).x {
				t.Fatal("camera overshoot or reverse")
			}
			maxStep = max(maxStep, float64(got.x-prev.x))
			// Additional Draw on same Update never advances center again.
			follow := c.follow
			c.present(s, pos.Add(world.Vec{X: .2}), i, now.Add(time.Microsecond), true, false)
			if c.follow != follow {
				t.Fatal("double advance")
			}
		}
		lag := startPos.X + 210 - c.follow.center.X
		lags = append(lags, lag)
		t.Logf("%d Hz lag %.3f world px, max camera step %.0f display px", hz, lag, maxStep)
		// Reversed direction eventually follows without crossing the new target.
		for i := 1; i <= hz; i++ {
			pos := startPos.Add(world.Vec{X: 210 - 105*float64(i)/float64(hz)})
			lo := min(c.follow.center.X, c.follow.goal.X, pos.X)
			hi := max(c.follow.center.X, c.follow.goal.X, pos.X)
			c.present(s, pos, 2*hz+i, start.Add(2*time.Second+time.Duration(i)*time.Second/time.Duration(hz)), true, false)
			if c.follow.center.X < lo-1e-8 || c.follow.center.X > hi+1e-8 {
				t.Fatal("reverse overshot filter hull")
			}
		}
	}
	if math.Abs(lags[0]-lags[2]) > 5 {
		t.Fatalf("rate dependent lag %v", lags)
	}
	var c mmoFarmCameraRuntime
	c.present(s, startPos, 1, start, true, false)
	next := startPos.Add(world.Vec{X: 20})
	c.present(s, next, 2, start.Add(10*time.Second), true, false)
	if c.follow.center == next {
		t.Fatal("unbounded pause catch-up")
	}
	c.present(s, next, 3, start.Add(10*time.Second+time.Millisecond), false, false)
	if c.follow.center != next {
		t.Fatal("focus loss did not reset")
	}
	next.X += 2
	c.present(s, next, 4, start.Add(10*time.Second+2*time.Millisecond), true, false)
	if c.follow.center != next {
		t.Fatal("focus regain did not reset")
	}
	next.X += 2
	s.session++
	c.present(s, next, 5, start.Add(10*time.Second+3*time.Millisecond), true, false)
	if c.follow.center != next {
		t.Fatal("new scope did not reset")
	}
	next.X += 2
	c.present(s, next, 6, start.Add(10*time.Second+4*time.Millisecond), true, true)
	if c.follow.center != next {
		t.Fatal("hard correction did not reset")
	}
}

func TestMMOFarmCameraLastDrawSharedAcrossHitAndHover(t *testing.T) {
	g, _ := mmoHoverQA(t)
	g.farmCameraEnabled = true
	g.movement.enabled = false
	q := r.At(0, 4)
	g.preview.s.Player = q.Center()
	before, _ := json.Marshal(g.preview.s)
	if _, ok := g.targetMMOCell(144, 102); ok {
		t.Fatal("accepted before first Draw")
	}
	start := time.Unix(1700000000, 0)
	cam := g.presentMMOFarmCamera(q.Center(), start, true, false)
	x, y := q.Col*32+16-cam.x, q.Row*32+16-cam.y
	if got, ok := g.targetMMOCell(x, y); !ok || got != q {
		t.Fatal(got, ok, cam)
	}
	// Future pose/query cannot advance the actual last displayed camera.
	g.frame++
	if g.mmoCamera() != cam || g.mmoHoverCamera() != cam {
		t.Fatal("hit/hover not last Draw")
	}
	if n := testing.AllocsPerRun(100, func() { g.mmoCamera(); g.mmoHoverCamera() }); n != 0 {
		t.Fatal("camera query alloc", n)
	}
	if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(raw, before) {
		t.Fatal("camera changed durable bytes")
	}
	g.sessionEpoch++
	if _, ok := g.targetMMOCell(x, y); ok {
		t.Fatal("stale owner/session camera accepted")
	}
	if got := g.presentMMOFarmCamera(q.Center(), start.Add(time.Second), true, false); got != cam {
		t.Fatal("reset should reanchor")
	}
	g.hideMMOPreview()
	if g.movement.camera.have {
		t.Fatal("hidden preview retained camera")
	}
}

func TestMMOFarmCameraSnapshotInstallWaitsForDraw(t *testing.T) {
	g, m := mmoHoverQA(t)
	g.farmCameraEnabled = true
	g.movement.enabled = false
	g.ui = &Game{}
	g.preview.ui = g.ui
	q := r.At(59, 94)
	start := q.Center()
	g.preview.s.Player = start
	g.preview.s.Fields[q.ID()] = r.Plot{Crop: r.CropWheat, Planted: true, Moist: 30, Growth: .1}
	now := time.Unix(1700000000, 0)
	g.frame = 10
	cam := g.presentMMOFarmCamera(start, now, true, false)
	x, y := q.Col*32+16-cam.x, q.Row*32+16-cam.y
	if _, f, ok := g.mmoCropHoverPlot(cam, x, y); !ok || f.Growth != .1 {
		t.Fatal("old drawn crop not available", f, ok)
	}
	for _, rev := range []int64{1, 2} {
		f := m.farm
		f.Revision = rev
		s, err := decodeMMOFarm(f)
		if err != nil {
			t.Fatal(err)
		}
		s.Player = start.Add(world.Vec{X: 2 * float64(g.frame-9)})
		s.Fields[q.ID()] = r.Plot{Crop: r.CropWheat, Planted: true, Moist: 30, Growth: .8}
		f.Snapshot, err = json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if !g.installMMOSnapshot(client.Loaded{Farm: f, Profile: g.loaded.Profile}, s) {
			t.Fatal(g.notice)
		}
		if g.mmoCamera() != cam || g.mmoHoverCamera() != cam {
			t.Fatal("snapshot changed last actual camera before Draw")
		}
		if g.farmCameraInputReady() {
			t.Fatal("snapshot install accepted undrawn geometry")
		}
		if _, ok := g.targetMMOCell(x, y); ok {
			t.Fatal("hit crossed undrawn snapshot")
		}
		if _, _, ok := g.mmoCropHoverPlot(cam, x, y); ok {
			t.Fatal("hover crossed undrawn snapshot")
		}
		// Reduced Motion changes ambient rendering only. It must not
		// reset the camera/filter or manufacture an input-ready frame.
		before := g.movement.camera.follow
		g.preview.applyRiverMotion(&riverMotionPreference{reduced: rev == 1})
		if g.movement.camera.follow != before || g.farmCameraInputReady() {
			t.Fatal("motion preference changed input/camera")
		}
		g.frame++
		now = now.Add(time.Second / 60)
		raw, _ := json.Marshal(s)
		cam = g.presentMMOFarmCamera(s.Player, now, true, false)
		x, y = q.Col*32+16-cam.x, q.Row*32+16-cam.y
		if !g.farmCameraInputReady() || g.movement.camera.follow.center == s.Player {
			t.Fatal("camera reset instead of retaining filter on snapshot")
		}
		if got, ok := g.targetMMOCell(x, y); !ok || got != q {
			t.Fatal("drawn hit", got, ok)
		}
		if got, f, ok := g.mmoCropHoverPlot(cam, x, y); !ok || got != q || f.Growth != .8 {
			t.Fatal("new drawn crop", got, f, ok)
		}
		if after, _ := json.Marshal(s); !bytes.Equal(raw, after) {
			t.Fatal("render/input mapping mutated snapshot")
		}
	}
}

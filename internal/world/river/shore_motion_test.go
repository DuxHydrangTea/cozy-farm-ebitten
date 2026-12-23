package river

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// Continuous reference independent of the runtime intersection code: clip
// the drawn convex face against the four edges of the swept actor footprint.
// Oracle probes use non-integral coordinates away from shared native edges.
func clippedArea(face ShoreFace, left, top, right, bottom float64) float64 {
	var poly []world.Vec
	for _, a := range face.Points[:face.N] {
		poly = append(poly, world.Vec{X: float64(a.X), Y: float64(a.Y)})
	}
	for edge, bound := range []float64{left, right, top, bottom} {
		input := poly
		poly = nil
		if len(input) == 0 {
			return 0
		}
		value := func(v world.Vec) float64 {
			if edge < 2 {
				return v.X
			}
			return v.Y
		}
		inside := func(v world.Vec) bool {
			if edge%2 == 0 {
				return value(v) >= bound
			}
			return value(v) <= bound
		}
		prev := input[len(input)-1]
		for _, cur := range input {
			if inside(prev) != inside(cur) {
				u := (bound - value(prev)) / (value(cur) - value(prev))
				poly = append(poly, world.Vec{X: prev.X + u*(cur.X-prev.X), Y: prev.Y + u*(cur.Y-prev.Y)})
			}
			if inside(cur) {
				poly = append(poly, cur)
			}
			prev = cur
		}
	}
	if len(poly) < 3 {
		return 0
	}
	origin := poly[0]
	var twice float64
	for i := 1; i+1 < len(poly); i++ {
		a, b := poly[i], poly[i+1]
		twice += (a.X-origin.X)*(b.Y-origin.Y) - (a.Y-origin.Y)*(b.X-origin.X)
	}
	return math.Abs(twice) / 2
}

func drawnBankAllows(a, b world.Vec) bool {
	sole := currentSole()
	left, right := min(a.X, b.X)+float64(sole.Left), max(a.X, b.X)+float64(sole.Right)
	top, bottom := min(a.Y, b.Y)+float64(sole.Top), max(a.Y, b.Y)+float64(sole.Bottom)
	for row := int(top) / Tile; row <= int(bottom)/Tile; row++ {
		for col := int(left) / Tile; col <= int(right)/Tile; col++ {
			hit := false
			ShoreFaces(At(row, col), func(f ShoreFace) bool {
				hit = clippedArea(f, left, top, right, bottom) > 1e-9
				return !hit
			})
			if hit {
				return false
			}
		}
	}
	return true
}

func TestSweptSoleAgainstDrawnShoreFaces(t *testing.T) {
	s := new(State)
	for _, p := range []Cell{At(80, 163), At(81, 158), At(81, 163), At(84, 151), At(86, 149), At(55, 168), At(94, 147), At(4, 173)} {
		for y := -4; y < 20; y += 2 {
			for x := -4; x < 20; x += 2 {
				a := world.Vec{X: float64(p.Col*Tile+x) + .21347, Y: float64(p.Row*Tile+y) + .69131}
				for _, d := range []world.Vec{{}, {X: 17.11}, {X: -4.75}, {Y: 9.25}, {Y: -18.50}} {
					b := a.Add(d)
					if got, want := s.contactsFree(a, b), drawnBankAllows(a, b); got != want {
						t.Fatalf("%v at %+v delta %+v: physics free=%v; independently clipped F8 faces free=%v", p, a, d, got, want)
					}
				}
			}
		}
	}
}

func TestFractionalDiagonalBankAndSliding(t *testing.T) {
	s := new(State)
	for _, p := range []Cell{At(80, 163), At(81, 163), At(84, 151), At(86, 149)} {
		for y := -3; y < Tile+2; y++ {
			for x := -3; x < Tile+2; x++ {
				for _, d := range []world.Vec{{X: .7}, {X: -.7}, {Y: .7}, {Y: -.7}} {
					a := world.Vec{X: float64(p.Col*Tile+x) + .137, Y: float64(p.Row*Tile+y) + .193}
					if d.X < 0 {
						a.X += .7
					}
					if d.Y < 0 {
						a.Y += .7
					}
					b := a.Add(d)
					// Both points and their soles cover identical integer pixel
					// indices. Only a genuine diagonal can distinguish them.
					if !drawnBankAllows(a, a) || drawnBankAllows(b, b) {
						continue
					}
					if !s.Fits(a) || s.Fits(b) || s.routeEdge(a, b) {
						t.Fatal("fractional contour rounded or routed through", a, b)
					}
					s.Player = a
					s.Move(d.X, d.Y)
					if s.Player != a {
						t.Fatal("walked across fractional diagonal")
					}
					for _, along := range []world.Vec{{X: .5}, {X: -.5}, {Y: .5}, {Y: -.5}} {
						if d.X*along.X != 0 || d.Y*along.Y != 0 {
							continue
						}
						end := a.Add(along)
						if !drawnBankAllows(a, end) {
							continue
						}
						// X is attempted first. With an X blocker the Y step must
						// proceed; with a Y blocker test Y then the free X step.
						s.Player = a
						if d.X != 0 {
							s.Move(d.X, along.Y)
						} else {
							s.Move(0, d.Y)
							s.Move(along.X, 0)
						}
						if s.Player != end {
							t.Fatal("blocked axis also swallowed a legal slide", a, d, along, s.Player)
						}
						return
					}
				}
			}
		}
	}
	t.Fatal("none of the diagonal lake fixtures distinguished two subpixel feet positions")
}

func TestFastSweepAcrossLakeTipAndBridgeSeams(t *testing.T) {
	s := new(State)
	p := At(80, 163) // a one-cell tip at the extreme north of the lake
	found := false
	for y := 2; y < Tile; y++ {
		a := world.Vec{X: float64((p.Col-2)*Tile) + .2345, Y: float64(p.Row*Tile+y) + .3789}
		b := a.Add(world.Vec{X: 5 * Tile})
		if !drawnBankAllows(a, a) || !drawnBankAllows(b, b) || drawnBankAllows(a, b) {
			continue
		}
		found = true
		s.Player = a
		s.Move(b.X-a.X, 0)
		if s.Player != a || s.routeEdge(a, b) {
			t.Fatal("skipped whole water tip between dry ends")
		}
		s.Player = b
		s.Move(a.X-b.X, 0)
		if s.Player != b {
			t.Fatal("skipped whole water tip going west")
		}
		break
	}
	if !found {
		t.Fatal("fixture no longer crosses an isolated water tip")
	}
	sole := currentSole()
	for _, y := range []float64{55*Tile - float64(sole.Top) + .25, 58*Tile - float64(sole.Bottom) - .25} {
		a := world.Vec{X: 167*Tile + 8.5, Y: y}
		b := a.Add(world.Vec{X: 6 * Tile})
		s.Player = a
		s.Move(b.X-a.X, 0)
		if s.Player != b || !s.routeEdge(a, b) {
			t.Fatal("false blocker at fractional bridge rim", a, b)
		}
		s.Move(a.X-b.X, 0)
		if s.Player != a {
			t.Fatal("bridge rim blocked west")
		}
	}
}

// Load a real temporary content pack; older runs could author both their own
// player sole and their own atlas mask. Never read or write a play save.
func activatePixelHistoryFixture(t *testing.T) {
	t.Helper()
	old := rivercontent.Active()
	r, e := rivercontent.Bundled()
	if e != nil {
		t.Fatal(e)
	}
	r.Terrain.PlayerSole = rivercontent.SoleSpec{Left: -1, Top: -1, Right: 1, Bottom: 0}
	// Old art-matched rules allowed standing on an extra strip of bank. Clear
	// selected old contact rows (not the new authored contour), retaining
	// both dry and wet data and the normal sprite sheet/transform.
	atlas := &r.Terrain.Shore.Atlas
	for i := range atlas.BlockedRowsHex {
		if i%16 < 8 {
			atlas.BlockedRowsHex[i] = "000000000000"
		}
	}
	tmp := t.TempDir()
	for name, v := range map[string]any{"trees.v1.json": r.Trees, "objects.v1.json": r.Objects, "terrain.v1.json": r.Terrain} {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(tmp, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	custom, e := rivercontent.LoadDir(tmp)
	if e != nil {
		t.Fatal(e)
	}
	if e = UseContent(custom); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := UseContent(old); e != nil {
			t.Fatal(e)
		}
	})
}

func TestPreContourStandingPositionIsRecoveredOnlyDuringDecode(t *testing.T) {
	for _, custom := range []bool{false, true} {
		name := "shipped"
		if custom {
			name = "external v1"
		}
		t.Run(name, func(t *testing.T) {
			if custom {
				activatePixelHistoryFixture(t)
			}
			verifyPreContourRecovery(t, custom)
		})
	}
}

func verifyPreContourRecovery(t *testing.T, custom bool) {
	t.Helper()
	s := New()
	// Real former raster-only standing positions, sampled on the northern
	// stream (row 6, col 174) and the custom shoreline (row 81, col 158).
	v := world.Vec{X: 2791.25, Y: 111.5}
	if custom {
		v = world.Vec{X: 2528.25, Y: 1305.5}
	}
	s.Player = v
	f, h := currentSole(), historicalSole()
	if s.Fits(v) || !s.freeBounds(v.X+float64(f.Left), v.X+float64(f.Right), v.Y+float64(f.Top), v.Y+float64(f.Bottom), pixelShoreGround) {
		t.Fatal("fixture must be legal in former rules only", v)
	}
	if custom && s.freeBounds(v.X+float64(h.Left), v.X+float64(h.Right), v.Y+float64(h.Top), v.Y+float64(h.Bottom), preConfigGround) {
		t.Fatal("custom history witness accidentally covered by the bundled snapshot", v)
	}
	before := s.Player
	if s.Validate() == nil || s.Player != before {
		t.Fatal("normal play cannot repair or save invalid live feet")
	}
	data, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	source := append([]byte(nil), data...)
	var reloaded State
	if e = json.Unmarshal(data, &reloaded); e != nil {
		t.Fatal(e)
	}
	if e = reloaded.ValidateLoaded(); e != nil {
		t.Fatal(e)
	}
	after := reloaded.Player
	if after == before || !reloaded.Fits(after) || world.Dist2(after, before) > 4*Tile*Tile || after.X-math.Floor(after.X) != .25 || after.Y-math.Floor(after.Y) != .5 {
		t.Fatal("lost valid old feet or subpixel offset", before, after)
	}
	if e = reloaded.ValidateLoaded(); e != nil || reloaded.Player != after {
		t.Fatal("reload drift", e)
	}
	reloaded.Player = before
	same, e := json.Marshal(&reloaded)
	if e != nil || !bytes.Equal(same, source) || !bytes.Equal(source, data) {
		t.Fatal("recovery modified more than player or modified source", e)
	}
}

func TestNoShoreRescueInsidePreviouslyImpassableLake(t *testing.T) {
	s := New()
	s.Player = At(95, 163).Center()
	v := s.Player
	if s.Fits(v) || s.legacyPositionWasFree() || s.ValidateLoaded() == nil || s.Player != v {
		t.Fatal("invalid save deep in solid water was silently rescued")
	}
}

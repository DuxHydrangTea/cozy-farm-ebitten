//go:build !js

package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"maps"
	"math"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func customPenNativeGame(t *testing.T, s *r.State) *riverGame {
	t.Helper()
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Skip("opt-in actual owner art pack")
	}
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: s, dir: r.At(1, 0), moving: -1, frame: 137, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	g.wind.mute = true
	g.follow.reset(s.Player)
	g.showRiverMap()
	return g
}

func runCustomPenNative(t *testing.T, g *riverGame, check func() error) {
	t.Helper()
	q := &farmJPEGNativeWitness{g: g, check: check}
	e.SetWindowSize(960, 600)
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if !q.done || q.err != nil {
		t.Fatal(q.err)
	}
}

// The same Standard fixture is used on exact pre-render L1 source and the
// candidate; compare raw actual 3200x2048 image SHA, not a mock screenshot.
func TestStandardPenNativeSnapshotParity(t *testing.T) {
	s := r.New()
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	g := customPenNativeGame(t, s)
	runCustomPenNative(t, g, func() error {
		key := s.PenVisualRevision()
		g.updateRiverAnimalHeadings()
		before, _ := json.Marshal(s)
		cam := g.cameraPixels()
		_ = customPenNativeViewport(g, cam.x/2, cam.y/2)
		if s.PenVisualRevision() != key {
			return fmt.Errorf("Standard viewport allocated or synchronized pen session")
		}
		im, err := g.captureFarmJPEGFrame()
		if err != nil {
			return err
		}
		after, _ := json.Marshal(s)
		if !bytes.Equal(before, after) || s.PenVisualRevision() != key {
			return fmt.Errorf("standard capture modified state or pen session")
		}
		t.Logf("STANDARD_RAW_SHA256=%x STATE_SHA256=%x", sha256.Sum256(im.Pix), sha256.Sum256(before))
		return nil
	})
}

func customPenNativePNG(im image.Image, name string) error {
	out := os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if out == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(out, name), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, im)
}
func customPenPixelDelta(a, b *image.RGBA, rect image.Rectangle) int {
	q := rect.Intersect(a.Bounds()).Intersect(b.Bounds())
	n := 0
	for y := q.Min.Y; y < q.Max.Y; y++ {
		for x := q.Min.X; x < q.Max.X; x++ {
			i, j := a.PixOffset(x, y), b.PixOffset(x, y)
			if !bytes.Equal(a.Pix[i:i+3], b.Pix[j:j+3]) {
				n++
			}
		}
	}
	return n
}

// Actual 2x viewport witness, independent of export mode and its full-world
// dimensions. Keep drawable render targets separate from the live map.
func customPenNativeViewport(g *riverGame, ox, oy int) *image.RGBA {
	oldView, oldFG, oldPlayer := g.view, g.foreground, g.playerLayer
	g.view, g.foreground, g.playerLayer = e.NewImage(641, 361), e.NewImage(641, 361), e.NewImage(64, 64)
	screen := e.NewImage(1280, 720)
	defer func() {
		g.view.Deallocate()
		g.foreground.Deallocate()
		g.playerLayer.Deallocate()
		screen.Deallocate()
		g.view, g.foreground, g.playerLayer = oldView, oldFG, oldPlayer
	}()
	cam := riverCamera{x: 2 * ox, y: 2 * oy, px: 2 * int(math.Round(g.s.Player.X)), py: 2 * int(math.Round(g.s.Player.Y))}
	g.drawFarmScene(screen, cam, 640, 360, 2, false)
	im := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	screen.ReadPixels(im.Pix)
	return im
}

func TestCustomPenNativeRendererQA(t *testing.T) {
	// Separate actual-state fixtures; no saved player data or production art.
	barn, bi, bgap := customRenderPenFixture(t, r.Barn)
	coop, ci, cgap := customRenderPenFixture(t, r.Coop)
	g := customPenNativeGame(t, barn)
	runCustomPenNative(t, g, func() error {
		invisible := 0
		for _, v := range []struct {
			name string
			s    *r.State
			i    int
			gap  r.Cell
		}{{"barn", barn, bi, bgap}, {"coop", coop, ci, cgap}} {
			g.s = v.s
			g.route = v.s.VisitorRoute()
			g.follow.reset(v.s.Player)
			g.animalHeadings = riverAnimalHeadings{}
			v.s.PreparePenLayouts()
			g.updateRiverAnimalHeadings()
			state, _ := json.Marshal(v.s)
			heads := maps.Clone(g.animalHeadings.pen)
			full, err := g.captureFarmJPEGFrame()
			if err != nil {
				return err
			}
			again, err := g.captureFarmJPEGFrame()
			if err != nil {
				return err
			}
			after, _ := json.Marshal(v.s)
			if !bytes.Equal(full.Pix, again.Pix) || !bytes.Equal(state, after) || !maps.Equal(heads, g.animalHeadings.pen) {
				return fmt.Errorf("%s export state or repeat mismatch", v.name)
			}
			o := v.s.Objects[v.i]
			footY := 24
			width := 7
			top := 15
			bottom := 0
			if o.Kind == r.Barn {
				footY = 27
				width = 13
				top = 23
				bottom = 1
			}
			// Compare the actual render against the same paused world without herd.
			// This QA-only mutation is immediately undone, never persisted.
			v.s.Objects[v.i].Herd = nil
			empty, err := g.captureFarmJPEGFrame()
			v.s.Objects[v.i].Herd = o.Herd
			if err != nil {
				return err
			}
			var counts [12]int
			for k := range o.Herd {
				pose, ok := v.s.LivestockPoseAt(v.i, k, float64(g.frame%120)/120)
				pos := pose.Position
				if !ok {
					return fmt.Errorf("%s valid fixture slot%d sheltered", v.name, k)
				}
				x, y := int(pos.X), int(pos.Y)
				// Full-frame envelope with subpixel round margin, not whole pen area.
				box := image.Rect(x-width-1, y-top-1, x+width+1, y+bottom+1)
				counts[k] = customPenPixelDelta(full, empty, box)
				if counts[k] == 0 {
					invisible++
					t.Logf("%s invisible slot=%d pos=%v house=%v pivot=%d", v.name, k, pos, o.Anchor(), footY)
				}
			}
			t.Logf("%s actual per-animal visible pixel differences: %v", v.name, counts)
			status, ok := v.s.PenRenderStatusAt(v.i)
			troughRect, troughOK := customPenTroughRect(status)
			if !ok || !troughOK || len(status.ServiceLane) == 0 {
				return fmt.Errorf("%s no authoritative trough or path", v.name)
			}
			// Real trough layer, independently from animal pixels.
			trough := g.art[riverPenTrough]
			if trough == nil {
				return fmt.Errorf("owner trough atlas missing")
			}
			delete(g.art, riverPenTrough)
			withoutTrough, err := g.captureFarmJPEGFrame()
			g.art[riverPenTrough] = trough
			if err != nil {
				return err
			}
			troughPixels := customPenPixelDelta(full, withoutTrough, troughRect)
			if troughPixels == 0 {
				return fmt.Errorf("%s authoritative trough not visible", v.name)
			}
			// Draw only the actual lane against transparent ground to check
			// that source art never leaks beyond the authoritative cells.
			oldView := g.view
			laneImg := e.NewImage(r.Cols*r.Tile, r.Rows*r.Tile)
			g.view = laneImg
			g.drawCustomPenGroundInView(map[int]r.PenRenderStatus{v.i: status}, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile)
			lanePixels := image.NewRGBA(image.Rect(0, 0, r.Cols*r.Tile, r.Rows*r.Tile))
			laneImg.ReadPixels(lanePixels.Pix)
			g.view = oldView
			laneImg.Deallocate()
			allowed := map[r.Cell]bool{}
			plan := g.makePenPathPlan(o, v.i, status)
			fullStatus, _ := v.s.PenStatusAt(v.i)
			inside := map[r.Cell]bool{}
			for _, cell := range fullStatus.Region {
				inside[cell] = true
			}
			// The widened visual ground may include eligible in-region décor
			// and the exact authoritative trough footprint. At a registered
			// gate only its own ground and the two adjacent fence feet may be
			// added, provided the paired lane directly inside is actual dirt.
			gateGround := map[r.Cell]bool{}
			for _, gate := range fullStatus.Gates {
				if !plan.cells[gate] {
					continue
				}
				gi := v.s.Index(gate)
				if gi < 0 || v.s.Objects[gi].Kind != r.Gate {
					return fmt.Errorf("%s invalid gate ground %v", v.name, gate)
				}
				gateGround[gate] = true
				flanks := 0
				for axis, dirs := range penWidthDirs {
					for _, d := range dirs {
						inner := gate.Add(d.Row, d.Col)
						if !inside[inner] || !plan.cells[inner] {
							continue
						}
						for _, side := range penWidthDirs[axis^1] {
							q := gate.Add(side.Row, side.Col)
							if !plan.cells[q] || !plan.cells[inner.Add(side.Row, side.Col)] {
								continue
							}
							fi := v.s.Index(q)
							if fi < 0 || v.s.Objects[fi].Kind != r.Fence {
								continue
							}
							if !gateGround[q] {
								gateGround[q] = true
								flanks++
							}
						}
					}
				}
				if flanks != 2 {
					return fmt.Errorf("%s gate %v has %d approved rail foot tiles, expected two", v.name, gate, flanks)
				}
			}
			if !maps.Equal(gateGround, plan.gateGround) {
				return fmt.Errorf("%s gate ground did not match independently validated footprint: %v != %v", v.name, gateGround, plan.gateGround)
			}
			troughGround := map[r.Cell]bool{}
			for _, c := range status.TroughCells {
				troughGround[c] = true
			}
			for _, pos := range plan.order {
				_, field := v.s.Fields[pos.ID()]
				idx := v.s.Index(pos)
				decor := idx >= 0 && idx != v.i && penPathCosmeticKind(v.s.Objects[idx].Kind)
				ordinary := inside[pos] && (g.customPenPathCell(status, v.i, pos) || decor || (troughGround[pos] && idx < 0))
				if !pos.Valid() || r.Land(pos) != r.Grass || field || (!ordinary && !gateGround[pos]) {
					return fmt.Errorf("%s visual lane escaped approved region: %v", v.name, pos)
				}
				allowed[pos] = true
			}
			// Independently authorize exact native dark grass shade pixels
			// from the shifted port source. No base turf, dirt, contour or
			// unknown pixel may appear outside a planned dirt cell.
			assetFile, err := os.Open(filepath.Join(os.Getenv("COZY_QA_ASSETS"), "Tiles", "Grass", "Grass_Tiles_3.png"))
			if err != nil {
				return err
			}
			rawAtlas, err := png.Decode(assetFile)
			assetFile.Close()
			if err != nil {
				return err
			}
			shadeSrc := riverPenPortShade(riverPenRimCrop{image: rawAtlas, bounds: image.Rect(0, 80, 48, 160)})
			shadeExpected := map[image.Point][3]uint8{}
			for _, cell := range plan.order {
				if !plan.narrow(cell) {
					continue
				}
				join := func(x, y int) bool { q := cell.Add(y, x); return plan.cells[q] || penRoadCell(q) }
				grass := func(x, y int) bool {
					q := cell.Add(y, x)
					return !plan.gateContact(cell, q) && g.penPathGrassRim(o, v.i, cell, q, plan.dirt)
				}
				parts, n := riverPenPortShadeParts(join, grass)
				for _, part := range parts[:n] {
					q := cell.Add(part.Neighbor.Y, part.Neighbor.X)
					if !q.Valid() || r.Land(q) != r.Grass {
						continue
					}
					if _, ok := v.s.Fields[q.ID()]; ok {
						continue
					}
					shade := float32(patch(q, 11))
					f := [3]float32{.81 + .36*shade, .93 + .16*shade, 1.12 - .26*shade}
					for y := 0; y < part.Source.Dy(); y++ {
						for x := 0; x < part.Source.Dx(); x++ {
							c := shadeSrc.NRGBAAt(part.Source.Min.X+x, part.Source.Min.Y+y)
							if c.A == 0 {
								continue
							}
							if !riverPenGrassShade(c) || c.R == 124 {
								return fmt.Errorf("%s non-shadow exterior source", v.name)
							}
							at := image.Pt(cell.Col*r.Tile+part.Dest.Min.X+x, cell.Row*r.Tile+part.Dest.Min.Y+y)
							shadeExpected[at] = [3]uint8{uint8(float32(c.R) * f[0]), uint8(float32(c.G) * f[1]), uint8(float32(c.B) * f[2])}
						}
					}
				}
			}

			actual := map[r.Cell]bool{}
			for y := 0; y < r.Rows*r.Tile; y++ {
				for x := 0; x < r.Cols*r.Tile; x++ {
					if lanePixels.Pix[lanePixels.PixOffset(x, y)+3] == 0 {
						continue
					}
					cell := r.At(y/r.Tile, x/r.Tile)
					if !allowed[cell] {
						want, ok := shadeExpected[image.Pt(x, y)]
						pixel := lanePixels.RGBAAt(x, y)
						if !ok || pixel.A != 255 || absRiver(int(pixel.R)-int(want[0])) > 1 || absRiver(int(pixel.G)-int(want[1])) > 1 || absRiver(int(pixel.B)-int(want[2])) > 1 {
							return fmt.Errorf("%s non-native exterior lane pixel %v at %d,%d: got %v want %v", v.name, cell, x, y, pixel, want)
						}
						continue
					}
					actual[cell] = true
				}
			}
			if len(actual) != len(allowed) {
				return fmt.Errorf("%s lane art missing allowed cell: %d/%d", v.name, len(actual), len(allowed))
			}
			t.Logf("%s actual authoritative trough delta %d pixels at %v; clipped lane %d/%d eligible cells", v.name, troughPixels, troughRect, len(actual), len(allowed))
			// Pick a legal real pose whose house is outside the exact old
			// normal viewport culling condition. Compare actual 2x pixels
			// before/after temporary removal of this disposable fixture herd.
			witnessed := false
			for k := range o.Herd {
				pose, ok := v.s.LivestockPoseAt(v.i, k, float64(g.frame%120)/120)
				pos := pose.Position
				if !ok || counts[k] == 0 {
					continue
				}
				// Prefer viewport top/left edge, then right/bottom edge.
				for _, origin := range []image.Point{{int(pos.X) - 20, int(pos.Y) - 100}, {int(pos.X) - 620, int(pos.Y) - 100}, {int(pos.X) - 200, int(pos.Y) - 20}, {int(pos.X) - 200, int(pos.Y) - 340}} {
					ox, oy := origin.X, origin.Y
					if ox < 0 || oy < 0 || ox+640 > r.Cols*r.Tile || oy+360 > r.Rows*r.Tile {
						continue
					}
					dx, dy := int(o.Anchor().X)-ox, int(o.Anchor().Y)-oy
					if dx >= -100 && dx <= 740 && dy >= -20 && dy <= 570 {
						continue
					}
					withHerd := customPenNativeViewport(g, ox, oy)
					v.s.Objects[v.i].Herd = nil
					emptyViewport := customPenNativeViewport(g, ox, oy)
					v.s.Objects[v.i].Herd = o.Herd
					x, y := 2*(int(pos.X)-ox), 2*(int(pos.Y)-oy)
					n := customPenPixelDelta(withHerd, emptyViewport, image.Rect(x-2*(width+1), y-2*(top+1), x+2*(width+1), y+2*(bottom+1)))
					if n == 0 {
						return fmt.Errorf("%s actual viewport hid off-house slot%d", v.name, k)
					}
					t.Logf("%s actual normal 1280x720 viewport slot%d with culled house offset=%d,%d: %d changed animal pixels", v.name, k, dx, dy, n)
					witnessed = true
					break
				}
				if witnessed {
					break
				}
			}
			if !witnessed {
				return fmt.Errorf("%s fixture lacks off-house actual viewport witness", v.name)
			}
			clip := image.Rect(111*r.Tile, 69*r.Tile, 134*r.Tile, 90*r.Tile)
			if err = customPenNativePNG(full.SubImage(clip), v.name+"-actual-day.png"); err != nil {
				return err
			}
			// Sample actual render at different movement/visual conditions;
			// reduced motion changes presentation preference, not the local
			// physical position or L1 containment result.
			oldMinutes, oldPhase, oldRemaining, oldFrame := v.s.Minutes, v.s.Phase, v.s.Remaining, g.frame
			oldRM := g.ui.reduced
			for _, mode := range []struct {
				name                            string
				minute, phase, remaining, frame int
				reduced                         bool
			}{
				{"heavy-rain", 720, 3, 50, 259, false}, {"night", 1320, 0, 200, 381, false}, {"reduced-motion", 723, 0, 200, 515, true},
			} {
				v.s.Minutes, v.s.Phase, v.s.Remaining, g.frame = mode.minute, mode.phase, mode.remaining, mode.frame
				g.ui.reduced = mode.reduced
				g.updateRiverAnimalHeadings()
				pre, _ := json.Marshal(v.s)
				headBefore := maps.Clone(g.animalHeadings.pen)
				rendered, err := g.captureFarmJPEGFrame()
				if err != nil {
					return err
				}
				post, _ := json.Marshal(v.s)
				if !bytes.Equal(pre, post) || !maps.Equal(headBefore, g.animalHeadings.pen) {
					return fmt.Errorf("%s %s modified state", v.name, mode.name)
				}
				v.s.Objects[v.i].Herd = nil
				plain, err := g.captureFarmJPEGFrame()
				v.s.Objects[v.i].Herd = o.Herd
				if err != nil {
					return err
				}
				var visibleCounts [12]int
				for k := range o.Herd {
					pose, ok := v.s.LivestockPoseAt(v.i, k, float64(g.frame%120)/120)
					pos := pose.Position
					if !ok {
						return fmt.Errorf("%s %s unexpected shelter slot%d", v.name, mode.name, k)
					}
					x, y := int(pos.X), int(pos.Y)
					visibleCounts[k] = customPenPixelDelta(rendered, plain, image.Rect(x-width-1, y-top-1, x+width+1, y+bottom+1))
					if visibleCounts[k] == 0 {
						invisible++
						t.Logf("%s %s invisible slot%d", v.name, mode.name, k)
					}
				}
				t.Logf("%s %s actual visible per-slot pixels %v", v.name, mode.name, visibleCounts)
				if err = customPenNativePNG(rendered.SubImage(clip), v.name+"-actual-"+mode.name+".png"); err != nil {
					return err
				}
			}
			v.s.Minutes, v.s.Phase, v.s.Remaining, g.frame = oldMinutes, oldPhase, oldRemaining, oldFrame
			g.ui.reduced = oldRM
			g.updateRiverAnimalHeadings()
			if !v.s.Remove(v.s.Index(v.gap)) {
				return fmt.Errorf("failed to open %s fence", v.name)
			}
			v.s.PreparePenLayouts()
			g.frame++
			g.updateRiverAnimalHeadings()
			invalid, err := g.captureFarmJPEGFrame()
			if err != nil {
				return err
			}
			j := v.s.Index(o.Foot)
			saved := v.s.Objects[j].Herd
			v.s.Objects[j].Herd = nil
			noHerd, err := g.captureFarmJPEGFrame()
			v.s.Objects[j].Herd = saved
			if err != nil {
				return err
			}
			if customPenPixelDelta(invalid, noHerd, clip) != 0 {
				return fmt.Errorf("%s invalid pen rendered sheltered herd", v.name)
			}
			if len(saved) != 12 {
				return fmt.Errorf("%s lost herd", v.name)
			}
			if err = customPenNativePNG(invalid.SubImage(clip), v.name+"-actual-open-gap.png"); err != nil {
				return err
			}
			t.Logf("%s broken fence: no visible herd pixels, 12 retained", v.name)
		}
		if invisible > 0 {
			return fmt.Errorf("%d authoritative poses are completely occluded by art; anchor visual clearance needs domain review", invisible)
		}
		return nil
	})
}

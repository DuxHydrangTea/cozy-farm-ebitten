package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestGrassBatchCellEligibility(t *testing.T) {
	g := &riverGame{s: r.New()}
	p := r.At(36, 60)
	if r.Land(p) != r.Grass {
		t.Fatal("test coordinate not grass")
	}
	delete(g.s.Fields, p.ID())
	if g.grassBatchCell(p) {
		t.Fatal("meadow detail mistakenly batched")
	}
	for _, f := range []r.Plot{{Bare: true}, {Moist: 0}, {Planted: true, Moist: 100}} {
		g.s.Fields[p.ID()] = f
		if !g.grassBatchCell(p) {
			t.Fatal("present field not eligible", f)
		}
	}
	for _, o := range g.s.Objects[:2] {
		p := o.Door()
		for dx := -1; dx <= 1; dx++ {
			z := p.Add(0, dx)
			g.s.Fields[z.ID()] = r.Plot{Bare: true}
			if g.grassBatchCell(z) {
				t.Fatal("porch candidate batched", z)
			}
		}
	}
	for _, p := range []r.Cell{r.At(55, 92), r.At(5, 174)} {
		g.s.Fields[p.ID()] = r.Plot{Bare: true}
		if g.grassBatchCell(p) {
			t.Fatal("non-grass batched", p)
		}
	}
}

func grassBatchSyntheticRGBA(bounds image.Rectangle, opaque bool) *image.RGBA {
	im := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			a := uint8(255)
			if !opaque && (x*19+y*13)%7 < 3 {
				a = uint8((x*163 + y*69) % 255)
			}
			premul := func(v int) uint8 { return uint8(int(a) * (v % 256) / 255) }
			im.SetRGBA(x, y, color.RGBA{premul(x*17 + y*31), premul(x*31 + y*13), premul(x*19 + y*11), a})
		}
	}
	return im
}

func grassBatchSyntheticGame() *riverGame {
	g := &riverGame{s: r.New(), view: e.NewImage(641, 361), art: map[string]*e.Image{}}
	// Exercise nonzero atlas-subimage origin, not just a private 16x16 source.
	cpu := grassBatchSyntheticRGBA(image.Rect(0, 0, 48, 48), true)
	g.art["grass"] = e.NewImageFromImage(cpu).SubImage(image.Rect(16, 16, 32, 32)).(*e.Image)
	g.grassBatch.rememberArt(g.art["grass"], cpu)
	for _, key := range []string{"paving", "edge", "path", "spots", "blades", "tuft", "daisy", "flowers", "details"} {
		im := grassBatchSyntheticRGBA(image.Rect(0, 0, 128, 128), false)
		g.art[key] = e.NewImageFromImage(im)
	}
	return g
}

// Frozen ground traversal, not the new pass's disabled switch.
func grassBatchLegacy(g *riverGame, ox, oy, width, height int, inspect bool, trace *riverTileSourceTrace, joins map[r.Cell]bool) {
	for row := oy / 16; row <= min(r.Rows-1, (oy+height)/16); row++ {
		for col := ox / 16; col <= min(r.Cols-1, (ox+width)/16); col++ {
			p := r.At(row, col)
			var tr *riverTileSourceTrace
			if inspect && p == g.aim {
				tr = trace
			}
			g.ground(p, col*16-ox, row*16-oy, tr, joins)
		}
	}
}

func grassBatchDenseFields(g *riverGame) {
	g.s.Fields = map[int]r.Plot{}
	for row := range r.Rows {
		for col := range r.Cols {
			p := r.At(row, col)
			if r.Land(p) == r.Grass && (col+5*row)%17 != 0 {
				g.s.Fields[p.ID()] = r.Plot{Moist: 100, Planted: true, Growth: .8}
			}
		}
	}
}

func TestGrassBatchDenseDrawPlan(t *testing.T) {
	g := &riverGame{s: r.New()}
	grassBatchDenseFields(g)
	ox, oy := 1047, 569
	tiles, runs, n := 0, 0, 0
	for row := oy / 16; row <= min(r.Rows-1, (oy+360)/16); row++ {
		for col := ox / 16; col <= min(r.Cols-1, (ox+640)/16); col++ {
			if g.grassBatchCell(r.At(row, col)) {
				tiles++
				n++
				if n == riverGrassBatchLimit {
					runs++
					n = 0
				}
				continue
			}
			if n != 0 {
				runs++
				n = 0
			}
		}
	}
	if n != 0 {
		runs++
	}
	if tiles < 500 || runs == 0 || runs*4 >= tiles {
		t.Fatalf("test fixture no longer provides dense batch: %d eligible tiles, %d contiguous runs", tiles, runs)
	}
	t.Logf("%d eligible DrawImage calls -> %d exact-order submissions (call plan, not GPU draw count or FPS)", tiles, runs)
}

func grassBatchCompareNative(g *riverGame, ox, oy, width, height int, label string, inspect bool, export bool) error {
	defer func() { g.treeRenderExport = false }()
	g.treeRenderExport = export
	paint := func(legacy bool) ([]byte, riverTileSourceTrace) {
		g.view.Fill(color.RGBA{85, 90, 86, 255})
		var trace riverTileSourceTrace
		if legacy {
			grassBatchLegacy(g, ox, oy, width, height, inspect, &trace, nil)
		} else {
			g.drawRiverGroundPass(ox, oy, width, height, inspect, &trace, nil)
		}
		raw := make([]byte, g.view.Bounds().Dx()*g.view.Bounds().Dy()*4)
		g.view.ReadPixels(raw)
		return raw, trace
	}
	old, oldTrace := paint(true)
	new, newTrace := paint(false)
	if !reflect.DeepEqual(oldTrace, newTrace) {
		return fmt.Errorf("%s: debug trace differs from original", label)
	}
	if !bytes.Equal(old, new) {
		for i := 0; i < len(old); i += 4 {
			if !bytes.Equal(old[i:i+4], new[i:i+4]) {
				return fmt.Errorf("%s: first mismatch at %d,%d (old=%v new=%v)", label, i/4%g.view.Bounds().Dx(), i/4/g.view.Bounds().Dx(), old[i:i+4], new[i:i+4])
			}
		}
	}
	if len(g.grassBatch.vertices) != 0 || len(g.grassBatch.indices) != 0 || cap(g.grassBatch.vertices) > 4*riverGrassBatchLimit || cap(g.grassBatch.indices) > 6*riverGrassBatchLimit {
		return fmt.Errorf("%s: unbounded or retained batch", label)
	}
	return nil
}

// Run singly: COZY_GRASS_BATCH_GPU=1 go test ./internal/desktop -run '^TestGrassBatchNativeOracle$'.
// Synthetic original art is always tested. COZY_QA_ASSETS additionally uses
// the caller's authorized local pack; the test never writes or publishes it.
func TestGrassBatchNativeOracle(t *testing.T) {
	if os.Getenv("COZY_GRASS_BATCH_GPU") != "1" {
		t.Skip("opt-in native grass batch witness")
	}
	games := []*riverGame{grassBatchSyntheticGame()}
	if root := os.Getenv("COZY_QA_ASSETS"); root != "" {
		g := &riverGame{s: r.New(), view: e.NewImage(641, 361)}
		if err := g.loadRiver(root); err != nil {
			t.Fatal(err)
		}
		games = append(games, g)
	}
	for _, g := range games {
		if g.grassBatch.source == nil {
			t.Fatal("grass fallback used: art is not fully opaque 16x16")
		}
		grassBatchDenseFields(g)
	}
	q := &farmJPEGNativeWitness{g: games[0]}
	q.check = func() error {
		for idx, g := range games {
			initial, _ := json.Marshal(g.s)
			// Porch, road, field holes and meadow edge overlap. Include clipped
			// odd camera pixels, tile-aligned and shifted coordinates.
			// The synthetic game intentionally never visits water because the
			// authorized water atlas has its own independent native witness.
			for _, p := range []image.Point{{X: 1040, Y: 560}, {X: 1047, Y: 569}, {X: 1303, Y: 753}, {X: 1264, Y: 720}, {X: 0, Y: 0}} {
				for _, frame := range []int{0, 29, 117} {
					g.frame = frame
					if err := grassBatchCompareNative(g, p.X, p.Y, 640, 360, fmt.Sprintf("game%d/%v/frame%d", idx, p, frame), false, false); err != nil {
						return err
					}
				}
			}
			if idx == 1 {
				// Real pack includes water/shore/bridge and animated decoration.
				for _, p := range []image.Point{{X: 2317, Y: 674}, {X: 2553, Y: 1501}, {X: 2560, Y: 1688}} {
					if err := grassBatchCompareNative(g, p.X, p.Y, 640, 360, fmt.Sprint(p), false, false); err != nil {
						return err
					}
				}
			}
			after, _ := json.Marshal(g.s)
			if !bytes.Equal(initial, after) {
				return fmt.Errorf("render modified save bytes")
			}
			// Rebuild-free visibility after mutation, then fallback cases.
			for row := 40; row < 43; row++ {
				for col := 80; col < 84; col++ {
					delete(g.s.Fields, r.At(row, col).ID())
				}
			}
			if err := grassBatchCompareNative(g, 1047, 569, 640, 360, "clear-fields", false, false); err != nil {
				return err
			}
			g.aim = r.At(40, 80)
			if err := grassBatchCompareNative(g, 1047, 569, 640, 360, "debug-trace", true, false); err != nil {
				return err
			}
			if err := grassBatchCompareNative(g, 1047, 569, 640, 360, "export-legacy", false, true); err != nil {
				return err
			}
			if len(g.grassBatch.vertices) != 0 || cap(g.grassBatch.vertices) != 4*riverGrassBatchLimit {
				return fmt.Errorf("native fast path never exercised or buffer retained")
			}
			view := g.view
			g.view = view.SubImage(image.Rect(3, 7, 90, 81)).(*e.Image)
			err := grassBatchCompareNative(g, 1047, 569, 64, 64, "unusual-destination-legacy", false, false)
			g.view = view
			if err != nil {
				return err
			}
			// Replacement or nonopaque source has to use the exact legacy path.
			cpu := grassBatchSyntheticRGBA(image.Rect(0, 0, 16, 16), false)
			g.art["grass"] = e.NewImageFromImage(cpu)
			if g.grassBatch.ready(g, 1047, 569, 640, 360, false) {
				return fmt.Errorf("replacement grass wrongly accepted")
			}
			g.grassBatch.rememberArt(g.art["grass"], cpu)
			if g.grassBatch.source != nil {
				return fmt.Errorf("fractional alpha wrongly accepted")
			}
			if err := grassBatchCompareNative(g, 1047, 569, 640, 360, "replacement-alpha", false, false); err != nil {
				return err
			}
		}
		return nil
	}
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
}

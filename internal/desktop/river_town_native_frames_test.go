package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"os"
	"path/filepath"
	"testing"
)

// Runtime validation agrees with the CLI on a matching but invalid sheet;
// a replaced external asset never inherits coordinates for a different PNG.
func TestTownMatchedBadFrameFailsWithoutBreakingExternalArt(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const original = "Outdoor decoration/Signs.png"
	g := riverGame{artSourcePaths: map[string]string{"sign": "custom/sign.png"}, art: map[string]*e.Image{"sign": new(e.Image)}}
	f := []c.TownFrame{{Sprite: "sign", IfAsset: original, Source: [4]int{0, 16, 16, 32}}}
	if err := g.loadTownFrames(root, f); err != nil {
		t.Fatalf("custom sign should retain own frame: %v", err)
	}
	g.artSourcePaths["sign"] = original
	if err := g.loadTownFrames(root, f); err == nil {
		t.Fatal("missing matching sheet was silently ignored")
	}
	if err := g.loadTownFrames(root, nil); err != nil {
		t.Fatal("old town's absent overrides must be accepted", err)
	}
}

// The local art pack is optional in CI. When available, audit the complete
// authored variant cell (not just four corner samples) including partial-alpha
// shadows. This catches a one-row crop regression on a roof OR at the feet.
func TestTownRegisteredNativeFraming(t *testing.T) {
	dir := filepath.Join("..", "..", "assets")
	if _, err := os.Stat(filepath.Join(dir, "Outdoor decoration", "Signs.png")); err != nil {
		t.Skip("local town art not installed")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	reg := c.Active()
	frames := map[string]c.TownFrame{}
	for _, f := range reg.Town.Frames {
		frames[f.Sprite] = f
	}
	variants := map[string][4]int{"house": {0, 0, 96, 128}, "glass": {0, 0, 96, 128}, "stall": {0, 0, 48, 48}, "shed": {0, 0, 96, 112}}
	for _, sp := range reg.Objects.Sprites {
		sz, ok := variants[sp.ID]
		if !ok {
			continue
		}
		f, over := frames[sp.ID]
		q := sp.Source
		if over {
			if f.IfAsset != sp.Path {
				t.Fatal("unexpected fallback", sp.ID)
			}
			q = f.Source
		}
		img := townSourceRegion(root, sp.Path, sz)
		if img == nil {
			t.Fatal("invalid original native frame", sp.ID)
		}
		lost := 0
		for y := 0; y < sz[3]; y++ {
			for x := 0; x < sz[2]; x++ {
				if img.NRGBAAt(x, y).A > 0 && (x < q[0] || x >= q[0]+q[2] || y < q[1] || y >= q[1]+q[3]) {
					lost++
				}
			}
		}
		if lost != 0 {
			t.Errorf("%s cuts %d drawn native pixels", sp.ID, lost)
		}
		if sp.ID == "shed" {
			if !over || sp.Source[0] != q[0] || sp.Source[1] != q[1] || sp.Source[2] != q[2] || sp.Source[3]+1 != q[3] || f.DrawOffset != [2]int{0, 1} {
				t.Fatalf("cottage old facade/door should not shift: %+v -> %+v", sp.Source, f)
			}
			n := 0
			for x := q[0]; x < q[0]+q[2]; x++ {
				color := img.NRGBAAt(x, q[1]+q[3]-1)
				if color.A > 0 {
					n++
					if color.R != 0 || color.G != 0 || color.B != 0 || color.A != 100 {
						t.Fatal("wrong source shadow", color)
					}
				}
			}
			if n != 16 {
				t.Fatalf("native base shadow = %d px", n)
			}
		}
	}
	// Sample only the source quarters the town's actual roads select (the
	// atlas also contains unused transparent cells). Confirm every road/plaza
	// edge has continuous opaque ground on both sides, not background gaps.
	var floor townGroundCache
	floor.resolve(&reg.Town)
	road := townSourceRegion(root, "Tiles/Grass/Grass_Tiles_3.png", [4]int{0, 80, 48, 80})
	plaza := townSourceRegion(root, "Tiles/Pavement_Tiles.png", [4]int{0, 0, 32, 32})
	if road == nil || plaza == nil {
		t.Fatal("missing regular terrain source")
	}
	edges, quarters, holes := 0, 0, 0
	for row := 0; row < reg.Town.Rows; row++ {
		for col := 0; col < reg.Town.Cols; col++ {
			p := r.At(row, col)
			s := floor.surface(p)
			for _, d := range []r.Cell{r.At(0, 1), r.At(1, 0)} {
				n := floor.surface(p.Add(d.Row, d.Col))
				if (s == townRoad && n == townPlaza) || (s == townPlaza && n == townRoad) {
					edges++
				}
			}
			if s != townRoad {
				continue
			}
			qq := landground.Neighborhood(func(dx, dy int) bool { return floor.surface(p.Add(dy, dx)) != townGrass })
			for _, q := range qq {
				quarters++
				for y := 0; y < 8; y++ {
					for x := 0; x < 8; x++ {
						if road.NRGBAAt(q.X+x, q.Y+y).A != 255 {
							holes++
						}
					}
				}
			}
		}
	}
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			if plaza.NRGBAAt(x, y).A != 255 {
				holes++
			}
		}
	}
	if holes != 0 || edges == 0 {
		t.Fatalf("autotile sources leave %d non-opaque pixels, %d path/plaza seams", holes, edges)
	}
	t.Logf("town checks %d pavement connections and %d actual road quarters", edges, quarters)
	sign := frames["sign"]
	if sign.Source != [4]int{0, 16, 16, 32} || sign.DrawOffset != [2]int{} {
		t.Fatalf("sign must select just one full written post: %+v", sign)
	}
	sheet := townSourceRegion(root, sign.IfAsset, [4]int{0, 0, 16, 49})
	if sheet == nil {
		t.Fatal("missing sign")
	}
	for y := 16; y <= 48; y++ {
		any := false
		for x := 0; x < 16; x++ {
			any = any || sheet.NRGBAAt(x, y).A > 0
		}
		if any != (y > 16 && y < 48) {
			t.Fatalf("unexpected second sign/body truncation at %d", y)
		}
	}
}

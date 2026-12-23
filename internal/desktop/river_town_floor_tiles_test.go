package desktop

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
)

func TestTownBrickTopologyNativeCoordinates(t *testing.T) {
	for q := range 4 {
		x, y := q%2, q/2
		dx, dy := 2*x-1, 2*y-1
		for b := range 256 {
			m := townFloorMask(b)
			side, s := brickQuarter(m, q)
			h, v, d := m.has(dx, 0), m.has(0, dy), m.has(dx, dy)
			switch {
			case !h && !v:
				if side != rimOuter || s != image.Pt(24*x, 24*y) {
					t.Fatal("convex source", b, q, s)
				}
			case !h:
				if side != rimOuter || s != image.Pt(24*x, 8+8*y) {
					t.Fatal("vertical source", b, q, s)
				}
			case !v:
				if side != rimOuter || s != image.Pt(8+8*x, 24*y) {
					t.Fatal("horizontal source", b, q, s)
				}
			case !d:
				want := [...]image.Point{{32, 32}, {8, 32}, {32, 8}, {8, 8}}
				if side != rimInner || s != want[q] {
					t.Fatal("inward cut source", b, q, s)
				}
			default:
				if side != rimNone {
					t.Fatal("spurious divider in filled ground", b, q, s)
				}
			}
			stamp := cobbleQuarters(m)[q]
			if stamp.X < 0 || stamp.Y < 0 || stamp.X+8 > 48 || stamp.Y+8 > 80 || stamp.Y >= 48 && stamp.X >= 32 {
				t.Fatal("transparent/invalid cobble donor", b, q, stamp)
			}
			if h && v && !d && stamp.Y < 48 {
				t.Fatal("cobble lost an inner corner at a T-junction", b, q, stamp)
			}
		}
	}
}

func TestTownFloorOpensOnlyExplicitJoins(t *testing.T) {
	twn := c.TownSpec{Rows: 8, Cols: 8, FloorMaterials: []c.TownFloorMaterial{{ID: "plaza", OpenTo: []string{"road"}}, {ID: "cobble"}},
		Ground: []c.TownPatch{{Kind: "plaza", Rect: [4]int{1, 1, 4, 4}}, {Kind: "road", Rect: [4]int{2, 5, 2, 2}}, {Kind: "cobble", Rect: [4]int{4, 5, 1, 1}}}}
	var g townGroundCache
	g.resolve(&twn)
	if !g.maskAt(r.At(2, 4)).has(1, 0) || !g.maskAt(r.At(2, 5)).has(-1, 0) {
		t.Fatal("one-sided wall at intended road/plaza entrance")
	}
	if g.maskAt(r.At(4, 5)).has(-1, 0) || g.maskAt(r.At(4, 4)).has(1, 0) {
		t.Fatal("different, unjoined walkable materials must not erase their boundaries")
	}
	if got := g.labels[g.surface(r.At(4, 5))]; got != "cobble" {
		t.Fatalf("custom floor was painted as %s", got)
	}
}

func nativeTownFloorTest(t *testing.T, mode, file string) *townFloorPaint {
	t.Helper()
	dir := filepath.Join("..", "..", "assets")
	if _, e := os.Stat(filepath.Join(dir, filepath.FromSlash(file))); os.IsNotExist(e) {
		t.Skip("native environment atlas not installed")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	get := func(q [4]int) *image.NRGBA {
		im := townSourceRegion(root, file, q)
		if im == nil {
			t.Fatal("bad native sample", file, q)
		}
		return im
	}
	p := &townFloorPaint{mode: mode}
	if mode == "brick_rim" {
		p.fill = get([4]int{0, 0, 32, 32})
		p.outer = get([4]int{80, 0, 32, 32})
		p.inner = get([4]int{32, 0, 48, 48})
	} else {
		p.sheet = get([4]int{0, 0, 48, 80})
	}
	p.prepare()
	return p
}

func nativeGroundMask(layout []string, x, y int) (m townFloorMask) {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			xx, yy := x+dx, y+dy
			if yy >= 0 && yy < len(layout) && xx >= 0 && xx < len(layout[yy]) && layout[yy][xx] == '#' {
				m |= 1 << quarterIndex(dx, dy)
			}
		}
	}
	return
}
func floorFixturePixels(p *townFloorPaint, rows []string) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, len(rows[0])*16, len(rows)*16))
	for y, s := range rows {
		for x, r := range s {
			if r == '#' {
				box := image.Rect(x*16, y*16, x*16+16, y*16+16)
				draw.Draw(im, box, p.nativeTile(nativeGroundMask(rows, x, y), x, y), image.Point{}, draw.Src)
			}
		}
	}
	return im
}

func TestTownNativeBrickAndCobblePixelGoldens(t *testing.T) {
	brick := nativeTownFloorTest(t, "brick_rim", "Tiles/Pavement_Tiles.png")
	cob := nativeTownFloorTest(t, "cobble_3x5", "Tiles/Cobble_Road/Cobble_Road_1.png")
	single := brick.nativeTile(0, 0, 0)
	for _, pos := range []image.Point{{0, 0}, {15, 0}, {0, 15}, {15, 15}} {
		if single.NRGBAAt(pos.X, pos.Y).A != 0 {
			t.Fatal("boxed-in outer corner instead of the authored one-pixel contour", pos)
		}
	}
	if single.NRGBAAt(8, 0) != brick.outer.NRGBAAt(16, 0) || single.NRGBAAt(7, 7) != brick.fill.NRGBAAt(7, 7) {
		t.Fatal("single tile lost native curb or fill")
	}
	if bytes.Equal(brick.nativeTile(255, 0, 0).Pix, brick.nativeTile(255, 1, 0).Pix) {
		t.Fatal("32px bond pattern was restarted every tile")
	}
	core := brick.nativeTile(255, 1, 1)
	for y := range 16 {
		for x := range 16 {
			if core.NRGBAAt(x, y) != brick.fill.NRGBAAt(16+x, 16+y) {
				t.Fatal("artificial tint/curb in contiguous interior", x, y)
			}
		}
	}
	island := cob.nativeTile(0, 0, 0)
	paint := 0
	for y := range 16 {
		for x := range 16 {
			if island.NRGBAAt(x, y).A != 0 {
				paint++
			}
		}
	}
	if paint < 32 || paint == 256 {
		t.Fatalf("isolated cobble must have stones AND exterior dirt, got %d opaque", paint)
	}
	shapes := map[string][]string{
		"L": {"##.", "#..", "#.."}, "T": {"###", ".#.", ".#."}, "cross": {".#.", "###", ".#."}, "U": {"#.#", "#.#", "###"}, "donut": {"#####", "#####", "##.##", "#####", "#####"}, "diagonal": {"##.", "#.#", ".##"}, "strip": {"####"},
	}
	for name, shape := range shapes {
		for material, p := range map[string]*townFloorPaint{"brick": brick, "cobble": cob} {
			im := floorFixturePixels(p, shape)
			hash := fmt.Sprintf("%x", sha256.Sum256(im.Pix))
			key := material + "/" + name
			if want := townFloorGoldens[key]; hash != want {
				t.Fatalf("%s: artist-native pixels changed: got %s want %s", key, hash, want)
			}
			t.Logf("%s %s", key, hash)
		}
	}
}

func TestTownWarmCobbleDoesNotGlobalKeyMatchingStonePigment(t *testing.T) {
	s := image.NewNRGBA(image.Rect(0, 0, 48, 80))
	tan := color.NRGBA{228, 166, 114, 255}
	edge := color.NRGBA{120, 84, 60, 255}
	draw.Draw(s, s.Bounds(), &image.Uniform{C: tan}, image.Point{}, draw.Src)
	for y := 4; y < 11; y++ {
		for x := 4; x < 11; x++ {
			if x == 4 || x == 10 || y == 4 || y == 10 {
				s.SetNRGBA(x, y, edge)
			}
		}
	}
	p := &townFloorPaint{mode: "cobble_3x5", sheet: s}
	p.prepare()
	if s.NRGBAAt(0, 0).A != 0 || s.NRGBAAt(7, 7) != tan || s.NRGBAAt(4, 7) != edge {
		t.Fatal("removed enclosed original stone pigment, or failed to release bare outside dirt")
	}
}

var townFloorGoldens = map[string]string{
	"brick/L":         "c6040290933c8cb8c34ad8c919c2febed4a603c0f54b32d96affd3898e612d28",
	"brick/T":         "5a882cc6077bf1eb5aca79f835fcf21afeae74707fa9a1000ef0f328cef6604b",
	"brick/U":         "77987f85d3f80e61ae09bb19ba28b1875c04801309dfad9ff61e31b1d07a98d0",
	"brick/cross":     "b57f461b2fba27c57887e8f68a73ef256192c46953c5ab85ea714b115405ceea",
	"brick/diagonal":  "86a7f8975b466f53f96d5555c6432a2ad620aba6e54472ce196ff92266db0a91",
	"brick/donut":     "e4eeec3c5b24903e6bb93d1623fc93c6d29971bbcef88ffd68e4d4461772ffa3",
	"brick/strip":     "8092b00fe13f43d039a57afda8c59e3ff0818932d32178ee8eef348f4e588fdf",
	"cobble/L":        "9880beaa00b73582c076e850a9a16d05056f8b6ca3a06c7a35906a3a91b7fe0e",
	"cobble/T":        "de34e6790ab20323bc85aeb938e0117b5b35d990343c3cd0a9fab9da5a4422cc",
	"cobble/U":        "2d8ad430d9d09a7d6b864992fd42cced8206e773c63726f629ce04657cebad34",
	"cobble/cross":    "8e21cef31b88dcf0052bebcc00dbe4cfc08b682e14fd8038d927be84060a94f3",
	"cobble/diagonal": "9b9fc08a4a3fd46b6b6ca63869127394254b2f92e490cb8f357a9216511fd138",
	"cobble/donut":    "b6d813ca66240d8d21b718205dd7752fa80d5ddca8a2ae6420e4ce1675e9bc24",
	"cobble/strip":    "a63d3e7f641809a48409244a5a7506f2dbc5f1db518ef4417ff5c01d73f30873",
}

// Independent geometric oracle: a 16×16 hole in a broad court must match
// the 48×48 donor's actual continuous native curb silhouette exactly, from
// the straight upper edge around all four material-inside corner joins.
func TestTownBrickRecessMatchesPaintedDonor(t *testing.T) {
	p := nativeTownFloorTest(t, "brick_rim", "Tiles/Pavement_Tiles.png")
	shape := []string{"#####", "#####", "##.##", "#####", "#####"}
	for y := range 48 {
		for x := range 48 {
			tx, ty := 1+x/16, 1+y/16
			ink := false
			if shape[ty][tx] == '#' {
				dx, dy := x%16, y%16
				kind, at := brickQuarter(nativeGroundMask(shape, tx, ty), dy/8*2+dx/8)
				sx, sy := at.X+dx%8, at.Y+dy%8
				switch kind {
				case rimOuter:
					ink = p.outer.NRGBAAt(sx, sy).A > 0
				case rimInner:
					ink = p.inner.NRGBAAt(sx, sy).A > 0
				}
			}
			if want := p.inner.NRGBAAt(x, y).A > 0; ink != want {
				t.Fatalf("discontinuous native recess at (%d,%d): got curb %v want %v", x, y, ink, want)
			}
		}
	}
}

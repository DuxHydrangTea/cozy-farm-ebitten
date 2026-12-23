package river

import (
	"image"
	"image/png"
	"math/bits"
	"os"
	"path/filepath"
	"testing"
)

func shoreAtlas(t *testing.T) image.Image {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "..", "assets", "Tiles", "Water", "Water_Tile_3.png"))
	if os.IsNotExist(err) {
		t.Skip("owner-supplied bank sheet absent; geometry tests still run")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return im
}

func TestShoreAtlasParity(t *testing.T) {
	im := shoreAtlas(t)
	if im.Bounds() != image.Rect(0, 0, 48, 80) {
		t.Fatal("bank sheet changed; inspect its native contact data", im.Bounds())
	}
	atlas := &currentShoreData().terrain.Shore.Atlas
	for y := range atlas.Height {
		mask := atlas.ContactRow(y)
		for x := 0; x < 48; x++ {
			rr, gg, bb, aa := im.At(x, y).RGBA()
			want := aa != 0 && (bb > gg || rr > gg)
			if ((mask>>x)&1 != 0) != want {
				t.Fatalf("stale contact data at source (%d,%d)", x, y)
			}
		}
	}
}

func TestShoreEveryNeighbourhoodHasWaterAndMatchesItsNativePixels(t *testing.T) {
	im := shoreAtlas(t)
	for m, s := range currentShoreData().styles {
		wet := 0
		for y := range Tile {
			for x := range Tile {
				at := s.Pixel(x, y)
				rr, gg, bb, aa := im.At(at.X, at.Y).RGBA()
				if aa != 65535 {
					t.Fatalf("transparent/invalid atlas source mask=%08b at %v", m, at)
				}
				if bb > gg && gg > rr {
					wet++
				}
				if (bb > gg || rr > gg) != (s.blocked[y]&(1<<x) != 0) {
					t.Fatalf("render/physics mismatch mask=%08b at %v", m, at)
				}
			}
		}
		if wet == 0 {
			t.Fatalf("ghost Water cell: neighbourhood %08b completely dry", m)
		}
	}
}

func TestLakeTipsAndConcaveBankAreContinuous(t *testing.T) {
	im := shoreAtlas(t)
	for _, p := range []Cell{At(80, 163), At(81, 163), At(84, 151), At(86, 149)} {
		stamp := ShoreArt(p)
		wet, face := 0, 0
		for y := range Tile {
			for x := range Tile {
				at := stamp.Pixel(x, y)
				rr, gg, bb, _ := im.At(at.X, at.Y).RGBA()
				if bb > gg && gg > rr {
					wet++
				} else if rr > gg {
					face++
				}
			}
		}
		if wet == 0 || face == 0 || ShoreInterior(p) {
			t.Fatalf("clipped lake shoreline at %v water=%d cliff=%d interior=%v", p, wet, face, ShoreInterior(p))
		}
	}
}

func TestShoreGroundAndCrossingsRemainOpen(t *testing.T) {
	var pass, solid int
	for i := range Size {
		p := From(i)
		land := Land(p)
		rows := ShoreRows(p)
		n := 0
		for _, row := range rows {
			n += bits.OnesCount16(row)
		}
		switch land {
		case Falls:
			if n != 256 {
				t.Fatalf("waterfall hole at %v", p)
			}
		case Water:
			if n == 0 {
				t.Fatalf("water without an impassable core at %v", p)
			}
			solid++
			if n < 256 {
				pass++
			}
		default:
			if n != 0 {
				t.Fatalf("dry ground/bridge/dock gained a blocker at %v", p)
			}
		}
	}
	if pass == 0 || solid == pass {
		t.Fatalf("missing shore or lake interior: %d/%d", pass, solid)
	}
	for _, p := range []Cell{At(81, 158), At(81, 160)} {
		s := ShoreRows(p)
		if s[0] != 0 || s[1] != 0 || s[2] != 0 || s[15] != 0xffff {
			t.Fatal("straight northern shore does not allow dry ground up to the native edge", p, s)
		}
	}
}

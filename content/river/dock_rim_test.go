package rivercontent

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDockRimBandsCoverRegisteredWidthOnceAndJoinCornerProfiles(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	v := r.Terrain.Dock.Rim
	if v == nil {
		t.Fatal("new bundled pier missing surface bands")
	}
	const w = DockWidthCells * dockTile
	for _, side := range []struct {
		name string
		b    DockBand
	}{{"north", v.North}, {"south", v.South}} {
		h := side.b.Body[3]
		covers := [8][w]int{}
		n := 0
		for x, q := range side.b.Spans {
			n++
			dy := 0
			switch x {
			case 0:
				if q != side.b.West {
					t.Fatalf("%s: western cap missing", side.name)
				}
				dy = -side.b.CapLift
			case w - side.b.East[2]:
				if q != side.b.East {
					t.Fatalf("%s: eastern cap missing", side.name)
				}
				dy = -side.b.CapLift
			default:
				if q != side.b.Body {
					t.Fatalf("%s: damaged repeating beam", side.name)
				}
			}
			for y := 0; y < h; y++ {
				if y < dy || y >= dy+q[3] {
					t.Fatal("cap leaves a hole where it meets the beam")
				}
				for j := x; j < x+q[2]; j++ {
					if j < 0 || j >= w {
						t.Fatal("stamp outside pier")
					}
					covers[y][j]++
				}
			}
		}
		if n != 12 {
			t.Fatal("expected ten body repeats and two caps", side.name, n)
		}
		for y := 0; y < h; y++ {
			for x, n := range covers[y] {
				if n != 1 {
					t.Fatalf("%s seam or overlap at native (%d,%d): %d", side.name, x, y, n)
				}
			}
		}
	}
	n := 0
	for id := range v.Frames {
		if !strings.HasPrefix(id, "dock.rim.") {
			t.Fatal(id)
		}
		n++
	}
	if n != 7 {
		t.Fatal("author manifest must cover every labeled rim crop", n)
	}
}

// Optional asset verification exercises the actual source, not a fabricated
// stroke. Licensed art is not required for server or ordinary Go module use.
func TestShippedDockRimNativeBeamHasNoAlphaBreak(t *testing.T) {
	r, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	v := r.Terrain.Dock.Rim
	f, e := os.Open(filepath.Join("..", "..", "assets", filepath.FromSlash(v.Asset)))
	if os.IsNotExist(e) {
		t.Skip("licensed dock art is not installed")
	}
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	im, e := png.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	for _, b := range []DockBand{v.North, v.South} {
		for x, q := range b.Spans {
			sy := q[1]
			if x == 0 || x == DockWidthCells*dockTile-b.East[2] {
				sy += b.CapLift
			}
			for y := 0; y < b.Body[3]; y++ {
				for xx := 0; xx < q[2]; xx++ {
					_, _, _, a := im.At(q[0]+xx, sy+y).RGBA()
					if a != 65535 {
						t.Fatalf("visible hole in shipped native band: dest x=%d,y=%d source=(%d,%d)", x+xx, y, q[0]+xx, sy+y)
					}
				}
			}
		}
	}
}

func TestDockRimExternalProfilesAndUnmodifiedOldCustomPacks(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	const name = "terrain.v1.json"
	base, e := LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	edit := func(fn func(map[string]any)) {
		editDocument(t, dir, name, func(doc map[string]any) { fn(doc["dock"].(map[string]any)) })
	}
	edit(func(d map[string]any) { delete(d, "rim"); d["deck_asset"] = "Private Art/Old Pier.png" })
	old, e := LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if old.Terrain.Dock.Rim != nil || old.Terrain.Dock.DeckAsset != "Private Art/Old Pier.png" || old.Digest() == base.Digest() {
		t.Fatal("pre-rim explicit pack must retain its own selection, not acquire unknown frames")
	}
	testDocuments(t, dir)
	edit(func(d map[string]any) {
		v := d["rim"].(map[string]any)
		v["asset"] = "Custom/Other_Wood.png"
		n := v["north"].(map[string]any)
		n["body"] = []int{16, 13, 16, 5}
	})
	auth, e := LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if auth.Terrain.Dock.Rim.Asset != "Custom/Other_Wood.png" || auth.Digest() == base.Digest() || !reflect.DeepEqual(auth.Terrain.Dock.Trim, base.Terrain.Dock.Trim) {
		t.Fatal("art-only changes not applied independently")
	}
	n := 0
	for range auth.Terrain.Dock.Rim.North.Spans {
		n++
	}
	if n != 7 {
		t.Fatal("alternate 16px body should cover width with five repeats between the caps")
	}
}

func TestDockRimRejectsIncompleteUnsafeOrUnseamedProfiles(t *testing.T) {
	const file = "terrain.v1.json"
	for label, change := range map[string]func(map[string]any){
		"tail wider than its cap": func(d map[string]any) {
			d["rim"].(map[string]any)["south"].(map[string]any)["west_tail"] = []int{4, 52, 9, 7}
		},
		"null instead of omitted": func(d map[string]any) { d["rim"] = nil },
		"unsafe asset":            func(d map[string]any) { d["rim"].(map[string]any)["asset"] = "../other.png" },
		"wrong frame vector size": func(d map[string]any) { d["rim"].(map[string]any)["south"].(map[string]any)["west"] = []int{4, 44, 8} },
		"negative crop": func(d map[string]any) {
			d["rim"].(map[string]any)["south"].(map[string]any)["west"] = []int{-1, 0, 8, 8}
		},
		"case typo": func(d map[string]any) { d["rim"].(map[string]any)["South"] = map[string]any{} },
		"fractional repeats leave seam": func(d map[string]any) {
			d["rim"].(map[string]any)["north"].(map[string]any)["body"] = []int{11, 13, 7, 5}
		},
		"cap misses physical band": func(d map[string]any) {
			d["rim"].(map[string]any)["north"].(map[string]any)["east"] = []int{35, 10, 8, 7}
		},
		"deep cap crosses too much walkway": func(d map[string]any) {
			d["rim"].(map[string]any)["north"].(map[string]any)["west"] = []int{4, 10, 8, 16}
		},
		"missing east corner": func(d map[string]any) { delete(d["rim"].(map[string]any)["north"].(map[string]any), "east") },
		"negative lift":       func(d map[string]any) { d["rim"].(map[string]any)["north"].(map[string]any)["cap_lift"] = -1 },
		"excessive overhang":  func(d map[string]any) { d["rim"].(map[string]any)["north"].(map[string]any)["cap_lift"] = 9 },
	} {
		t.Run(label, func(t *testing.T) {
			dir := t.TempDir()
			testDocuments(t, dir)
			editDocument(t, dir, file, func(doc map[string]any) { change(doc["dock"].(map[string]any)) })
			r, e := LoadDir(dir)
			if e == nil || r != nil || !strings.Contains(e.Error(), "dock.rim") {
				t.Fatalf("invalid rim accepted or unexplained: %v", e)
			}
		})
	}
}

// The bank-side lower post ends in native wood, with no eighth, matte-blue
// column. Pre-tail rim packs retain all six original frames and no add-on.
func TestSouthWestDockTailIsOptionalAndRegistered(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	registered, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	rim := registered.Terrain.Dock.Rim
	s := rim.South
	tail := s.WestTail
	if rim.North.WestTail != nil || tail == nil || *tail != [4]int{4, 52, 7, 7} || tail[0] != s.West[0] || tail[1] != s.West[1]+s.West[3] {
		t.Fatal("need only the measured continuation of the SW support", tail)
	}
	y := DockHeightCells*dockTile - s.Body[3] - s.CapLift + s.West[3]
	if y != 32 {
		t.Fatalf("tail must attach immediately below the existing SW cap: y=%d", y)
	}
	found := false
	for id, q := range rim.Frames {
		if id == "dock.rim.south.west_tail" {
			found = q == *tail
		}
	}
	if !found {
		t.Fatal("asset author checker would not see SW crop")
	}
	editDocument(t, dir, "terrain.v1.json", func(doc map[string]any) {
		delete(doc["dock"].(map[string]any)["rim"].(map[string]any)["south"].(map[string]any), "west_tail")
	})
	old, e := LoadDir(dir)
	if e != nil || old.Terrain.Dock.Rim.South.WestTail != nil || old.Digest() == registered.Digest() {
		t.Fatal("explicit previous pack should still load without a tail", e)
	}
	n := 0
	for range old.Terrain.Dock.Rim.Frames {
		n++
	}
	if n != 6 {
		t.Fatal("old frame list changed", n)
	}
}

package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Native artwork, not image rectangles or the F8 contact box. A tiny
// overhanging branch is fine; a crown must not hide most of a walking lane.
// These are content QA measurements in world pixels, independent of zoom.
func TestTownTreeCanopiesLeavePublicCenterlinesReadable(t *testing.T) {
	v := rc.Active()
	decor := map[string]bool{}
	for _, o := range v.Objects.Objects {
		if v.Objects.GroundProfiles[o.Ground].Kind == "tree" {
			decor[o.Sprite] = true
		}
	}
	sprites := map[string]rc.SpriteSpec{}
	for _, s := range v.Objects.Sprites {
		sprites[s.ID] = s
	}
	centers := map[image.Point]bool{}
	for _, l := range v.Town.ClearLanes {
		r, c, h, w := l.Rect[0], l.Rect[1], l.Rect[2], l.Rect[3]
		for y := r; y < r+h; y++ {
			for x := c; x < c+w; x++ {
				if w >= h && y >= r+(h-1)/2 && y <= r+h/2 || h >= w && x >= c+(w-1)/2 && x <= c+w/2 {
					centers[image.Pt(x, y)] = true
				}
			}
		}
	}
	if len(centers) == 0 {
		t.Fatal("no public centerlines in shipped town")
	}
	// The existing art pack is optional in source-only CI; geometry checks
	// do not skip, and native builds with assets always evaluate this test.
	root, e := os.OpenRoot(filepath.Join("..", "..", "assets"))
	if os.IsNotExist(e) {
		t.Skip("owner art pack not installed")
	}
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	type counts struct {
		texels map[image.Point]bool
		tree   string
	}
	cover := map[image.Point]*counts{}
	seen := 0
	for _, f := range v.Town.Fixtures {
		if !decor[f.Sprite] {
			continue
		}
		seen++
		s := sprites[f.Sprite]
		source := s.Source
		shift := [2]int{}
		for _, fr := range v.Town.Frames {
			if fr.Sprite == f.Sprite && fr.IfAsset == s.Path {
				source, shift = fr.Source, fr.DrawOffset
			}
		}
		file, e := root.Open(s.Path)
		if os.IsNotExist(e) {
			t.Skip("owner native tree PNG absent")
		}
		if e != nil {
			t.Fatal(e)
		}
		im, e := png.Decode(file)
		file.Close()
		if e != nil {
			t.Fatal(e)
		}
		x0, y0 := f.Cell[1]*16+8+shift[0]-source[2]/2, f.Cell[0]*16+16+shift[1]-source[3]
		for y := 0; y < source[3]; y++ {
			for x := 0; x < source[2]; x++ {
				wx, wy := x0+x, y0+y
				if wx < 0 || wy < 0 {
					continue
				}
				q := image.Pt(wx/16, wy/16)
				if !centers[q] {
					continue
				}
				_, _, _, a := im.At(source[0]+x, source[1]+y).RGBA()
				if a < 180*257 {
					continue
				}
				if cover[q] == nil {
					cover[q] = &counts{texels: map[image.Point]bool{}}
				}
				cover[q].tree = f.ID
				cover[q].texels[image.Pt(wx, wy)] = true
			}
		}
	}
	if seen == 0 {
		t.Fatal("expected authored trees in the town")
	}
	var worst image.Point
	maxInk := 0
	for q, a := range cover {
		n := len(a.texels)
		if n > maxInk || n == maxInk && (q.Y < worst.Y || q.Y == worst.Y && q.X < worst.X) {
			maxInk = n
			worst = q
		}
	}
	if maxInk > 64 {
		t.Fatalf("near %s: canopy hides %d/256 native centerline pixels at [row %d,col %d]; keep at least 75%% legible", cover[worst].tree, maxInk, worst.Y, worst.X)
	}
	t.Logf("%d trees, %d signed centerline cells; worst canopy covers %d/256 native pixels", seen, len(centers), maxInk)
}

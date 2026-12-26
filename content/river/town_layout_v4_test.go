package rivercontent

import (
	"image"
	"testing"
)

func TestTownV4NineSweptRoutes(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string][][2]int{
		"thao": {{0, 5}, {-1, 5}, {-1, 7}, {-2, 7}, {-2, 6}, {-4, 6}, {-2, 6}, {-2, 7}, {-1, 7}, {-1, 5}, {0, 5}},
		"nam":  {{0, -1}}, "hoa": {{1, 0}, {1, 5}, {1, 0}}, "binh": {{2, 0}, {2, 5}, {2, 0}},
		"son": {{1, 0}, {1, 8}, {0, 8}, {1, 8}, {1, 0}}, "hanh": {{0, -3}}, "loc": {{0, -2}, {-1, -2}, {0, -2}}, "mai": {{0, 4}}, "tam": {{0, 9}, {0, 11}, {0, 9}},
	}
	stands := map[string][2]int{"thao": {9, 46}, "nam": {30, 19}, "hoa": {16, 11}, "binh": {18, 23}, "son": {34, 44}, "hanh": {10, 67}, "loc": {9, 88}, "mai": {10, 65}, "tam": {33, 94}}
	w := &r.Town
	var solids []image.Rectangle
	w.CollisionRects(func(q image.Rectangle) bool { solids = append(solids, q); return true })
	w.WaterBounds(func(q image.Rectangle) bool { solids = append(solids, q); return true })
	sole := r.Terrain.PlayerSole
	reserved := map[[2]int]bool{w.Portal.TownCell: true, w.Portal.TownArrival: true, {32, 119}: true, {31, 119}: true, {4, 43}: true}
	for _, f := range w.Fixtures {
		if f.Approach != nil {
			reserved[*f.Approach] = true
		}
	}
	for id, offsets := range routes {
		t.Run(id, func(t *testing.T) {
			var home [2]int
			found := false
			for _, p := range w.Residents {
				if p.ID == id {
					home = p.Cell
					found = true
					break
				}
			}
			if !found {
				t.Fatal("resident missing")
			}
			a := home
			reached := false
			for _, off := range append(append([][2]int(nil), offsets...), [2]int{}) {
				b := [2]int{home[0] + off[0], home[1] + off[1]}
				if b == stands[id] {
					reached = true
				}
				dr, dc := b[0]-a[0], b[1]-a[1]
				distance := max(dr, -dr) + max(dc, -dc)
				if distance < 1 || distance > 12 || dr != 0 && dc != 0 {
					t.Fatal("invalid leg", a, b)
				}
				p, q := townPoint(a), townPoint(b)
				rect := image.Rect(min(p.X, q.X)+sole.Left, min(p.Y, q.Y)+sole.Top, max(p.X, q.X)+sole.Right+1, max(p.Y, q.Y)+sole.Bottom+1)
				if !rect.In(image.Rect(0, 0, w.Cols*16, w.Rows*16)) {
					t.Fatal("outside map", a, b)
				}
				for _, s := range solids {
					if s.Overlaps(rect) {
						t.Fatal("collision", a, b, s)
					}
				}
				for k := 1; k <= distance; k++ {
					if reserved[[2]int{a[0] + dr*k/distance, a[1] + dc*k/distance}] {
						t.Fatal("reserved cell", a, b)
					}
				}
				a = b
			}
			if !reached {
				t.Fatal("target not on route")
			}
		})
	}
}

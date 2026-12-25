package rivercontent

import (
	"fmt"
	"image"
	"strings"
)

// InteriorArt declares one verified native atlas region. Source is x,y,w,h;
// Pivot is the art's foot anchor inside that region. No scaling or rotation
// is implied by the configuration. An absent room disables the feature until
// the licensed art pack has been inspected.
type InteriorArt struct {
	Asset  string `json:"asset"`
	Atlas  [2]int `json:"atlas"`
	Source [4]int `json:"source"`
	Pivot  [2]int `json:"pivot"`
}

func (a InteriorArt) Rect() image.Rectangle {
	return image.Rect(a.Source[0], a.Source[1], a.Source[0]+a.Source[2], a.Source[1]+a.Source[3])
}

type InteriorTile struct {
	Art InteriorArt `json:"art"`
	At  [2]int      `json:"at"` // native tile origin; x,y
}
type InteriorDecor struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Art      InteriorArt `json:"art"`
	Foot     [4]int      `json:"foot"`               // min x,y,max x,y relative to pivot
	Approach *[2]int     `json:"approach,omitempty"` // optional reachable local offset (e.g. bed)
	Step     int         `json:"step"`
	Price    int         `json:"price"`
}
type InteriorStarter struct {
	Decor string `json:"decor"`
	At    [2]int `json:"at"`
}

type InteriorRoom struct {
	ID        string            `json:"id"`
	Size      [2]int            `json:"size"` // native width,height; 12×10 cells
	Walk      [4]int            `json:"walk"` // exact walkable rectangle, max-exclusive
	Door      [2]int            `json:"door"`
	DoorClear [4]int            `json:"door_clear"`
	Floor     InteriorArt       `json:"floor"`
	Walls     []InteriorTile    `json:"walls"`
	Decor     []InteriorDecor   `json:"decor"`
	Starter   []InteriorStarter `json:"starter,omitempty"`
}
type InteriorDocument struct {
	Version int           `json:"version"`
	Room    *InteriorRoom `json:"room,omitempty"`
}

func interiorRectOrdered(v [4]int) bool     { return v[0] < v[2] && v[1] < v[3] }
func InteriorRect(v [4]int) image.Rectangle { return image.Rect(v[0], v[1], v[2], v[3]) }
func interiorArtOK(a InteriorArt) bool {
	w, h := a.Atlas[0], a.Atlas[1]
	x, y, sw, sh := a.Source[0], a.Source[1], a.Source[2], a.Source[3]
	return validAssetPath(a.Asset) && strings.HasSuffix(a.Asset, ".png") && w > 0 && h > 0 && w <= 2048 && h <= 2048 && x >= 0 && y >= 0 && sw > 0 && sh > 0 && sw <= w && sh <= h && x <= w-sw && y <= h-sh && a.Pivot[0] >= 0 && a.Pivot[0] <= sw && a.Pivot[1] >= 0 && a.Pivot[1] <= sh
}
func validateInterior(d *InteriorDocument, sole SoleSpec) error {
	if d.Version != 1 {
		return fmt.Errorf("interior.version must be 1")
	}
	if d.Room == nil {
		return nil
	}
	r := d.Room
	bounds := image.Rect(0, 0, 192, 160)
	walk, clear := InteriorRect(r.Walk), InteriorRect(r.DoorClear)
	door := image.Pt(r.Door[0], r.Door[1])
	if !validID(r.ID) || r.Size != [2]int{192, 160} || !interiorRectOrdered(r.Walk) || !interiorRectOrdered(r.DoorClear) || walk.Empty() || !walk.In(bounds) || clear.Empty() || !clear.In(walk) || !door.In(clear) || door.X%4 != 0 || door.Y%4 != 0 ||
		door.X+sole.Left < walk.Min.X || door.X+sole.Right >= walk.Max.X || door.Y+sole.Top < walk.Min.Y || door.Y+sole.Bottom >= walk.Max.Y {
		return fmt.Errorf("interior room: invalid bounds, doorway or sole clearance")
	}
	if !interiorArtOK(r.Floor) || (r.Floor.Source[2] != 16 && r.Floor.Source[2] != 32) || (r.Floor.Source[3] != 16 && r.Floor.Source[3] != 32) || r.Floor.Pivot != [2]int{} || len(r.Walls) == 0 || len(r.Walls) > 120 {
		return fmt.Errorf("interior room: expected native floor tile and verified wall tiles")
	}
	seenTiles := map[image.Point]bool{}
	for _, wall := range r.Walls {
		at := image.Pt(wall.At[0], wall.At[1])
		if !interiorArtOK(wall.Art) || wall.Art.Source[2] != 16 || wall.Art.Source[3] != 16 || wall.Art.Pivot != [2]int{} || at.X%16 != 0 || at.Y%16 != 0 ||
			!(image.Rectangle{Min: at, Max: at.Add(image.Pt(16, 16))}).In(bounds) || (image.Rectangle{Min: at, Max: at.Add(image.Pt(16, 16))}).Overlaps(walk) || seenTiles[at] {
			return fmt.Errorf("interior room: invalid or repeated wall tile")
		}
		seenTiles[at] = true
	}
	if len(r.Decor) < 4 || len(r.Decor) > 8 {
		return fmt.Errorf("interior room: expected 4–8 audited decor entries")
	}
	seen := map[string]bool{}
	for _, f := range r.Decor {
		foot := InteriorRect(f.Foot)
		art := image.Rect(-f.Art.Pivot[0], -f.Art.Pivot[1], f.Art.Source[2]-f.Art.Pivot[0], f.Art.Source[3]-f.Art.Pivot[1])
		if !validID(f.ID) || seen[f.ID] || f.Name == "" || len(f.Name) > 80 || !interiorArtOK(f.Art) || !interiorRectOrdered(f.Foot) || foot.Empty() || !foot.In(art) || f.Step != 4 && f.Step != 16 || f.Price < 1 || f.Price > 1000000 {
			return fmt.Errorf("interior decor %q: invalid id/frame/foot/snap/price", f.ID)
		}
		if f.Approach != nil {
			p := image.Pt((*f.Approach)[0], (*f.Approach)[1])
			if p.X%4 != 0 || p.Y%4 != 0 || p.In(foot) || p.X < -96 || p.X > 96 || p.Y < -96 || p.Y > 96 {
				return fmt.Errorf("interior decor %q: invalid approach", f.ID)
			}
		}
		seen[f.ID] = true
	}
	// A single bundled starter bed is optional for custom test packs. Its
	// collision and accessibility are checked by the same domain rules on entry.
	if len(r.Starter) > 1 {
		return fmt.Errorf("interior starter: expected at most one furnishing")
	}
	for _, st := range r.Starter {
		d, ok := r.Find(st.Decor)
		if !ok || st.At[0] < 0 || st.At[1] < 0 || st.At[0] >= r.Size[0] || st.At[1] >= r.Size[1] || st.At[0]%d.Step != 0 || st.At[1]%d.Step != 0 {
			return fmt.Errorf("interior starter: invalid placement")
		}
		f := InteriorRect(d.Foot).Add(image.Pt(st.At[0], st.At[1]))
		if !f.In(walk) || f.Overlaps(clear) {
			return fmt.Errorf("interior starter: blocked doorway or wall")
		}
	}
	return nil
}
func (r *InteriorRoom) Find(id string) (InteriorDecor, bool) {
	if r != nil {
		for _, d := range r.Decor {
			if d.ID == id {
				return d, true
			}
		}
	}
	return InteriorDecor{}, false
}

package rivercontent

import (
	"fmt"
	"image"
)

// Optional sixth v1 document. These are privately owned town-yard animals, not
// farm inventory. Native sheet frames carry no gameplay or ledger quantities.
type TownAnimals struct {
	Version int          `json:"version"`
	Looks   []YardLook   `json:"looks"`
	Animals []YardAnimal `json:"animals"`
}
type YardLook struct {
	ID         string              `json:"id"`
	Optional   bool                `json:"optional,omitempty"`
	Asset      string              `json:"asset"`
	Sheet      [2]int              `json:"sheet"`
	Size       int                 `json:"frame_px"`
	Pivot      [2]int              `json:"pivot"`
	Radius     int                 `json:"foot_radius"`
	Clips      map[string]YardClip `json:"clips"`
	NativeSide string              `json:"native_side,omitempty"` // empty retains v1's west-facing side art
	NorthIdle  string              `json:"north_idle,omitempty"`
	SouthIdle  string              `json:"south_idle,omitempty"`
	North      string              `json:"north_stride,omitempty"`
	South      string              `json:"south_stride,omitempty"`
	Stride     string              `json:"stride"`
	Night      string              `json:"night,omitempty"` // empty: shelters overnight
}
type YardClip struct {
	Row   int     `json:"row"`
	Count int     `json:"count"`
	Ticks int     `json:"ticks"`
	Asset string  `json:"asset,omitempty"`
	Sheet *[2]int `json:"sheet,omitempty"`
}
type YardStop struct {
	Cell [2]int `json:"cell"`
	Hold int    `json:"hold_ticks"`
	Clip string `json:"clip"`
}
type YardAnimal struct {
	Mode           string     `json:"mode,omitempty"`
	Water          *YardWater `json:"water,omitempty"`
	Land           *YardLand  `json:"land,omitempty"`
	VisibleMinutes *[2]int    `json:"visible_minutes,omitempty"`
	ID             string     `json:"id"`
	Look           string     `json:"look"`
	Yard           [4]int     `json:"yard"`            // top,left,height,width in cells. Do not spill even one native pixel.
	Stops          []YardStop `json:"stops,omitempty"` // final leg closes the loop; no teleports
	Travel         int        `json:"ticks_per_cell"`
	Delay          int        `json:"dawn_delay_ticks"`
	lookIndex      int
}

func (a YardAnimal) LookIndex() int { return a.lookIndex }

const MaxYardAnimals = 32

func validateAnimals(d *TownAnimals, t *TownSpec) error {
	if d.Version != 1 || len(d.Animals) > MaxYardAnimals || len(d.Looks) > 24 {
		return fmt.Errorf("invalid version or animal count")
	}
	totalTexels := 0
	assets := map[string][2]int{}
	looks := map[string]int{}
	registerSheet := func(asset string, size int, sheet [2]int) error {
		if !validAssetPath(asset) {
			return fmt.Errorf("invalid native sheet path")
		}
		for _, n := range sheet {
			if n < size || n > 1024 || n%size != 0 {
				return fmt.Errorf("invalid native sheet")
			}
		}
		if old, ok := assets[asset]; ok {
			if old != sheet {
				return fmt.Errorf("conflicting sheet dimensions")
			}
			return nil
		}
		assets[asset] = sheet
		totalTexels += sheet[0] * sheet[1]
		if totalTexels > 4<<20 {
			return fmt.Errorf("animal atlas budget exceeded")
		}
		return nil
	}
	for i, l := range d.Looks {
		if _, ok := looks[l.ID]; ok || !validID(l.ID) || !validAssetPath(l.Asset) || l.Size < 4 || l.Size > 64 || len(l.Clips) == 0 || len(l.Clips) > 12 || l.Radius < 1 || l.Radius > 16 || l.Pivot[0] < 0 || l.Pivot[0] > l.Size || l.Pivot[1] < 0 || l.Pivot[1] > l.Size {
			return fmt.Errorf("invalid yard look %q", l.ID)
		}
		if err := registerSheet(l.Asset, l.Size, l.Sheet); err != nil {
			return fmt.Errorf("%s: %w", l.ID, err)
		}
		if l.NativeSide != "" && l.NativeSide != "west" && l.NativeSide != "east" {
			return fmt.Errorf("%s: native side must be east or west", l.ID)
		}
		for _, s := range []string{l.North, l.South, l.NorthIdle, l.SouthIdle} {
			if _, ok := l.Clips[s]; !ok && s != "" {
				return fmt.Errorf("%s: unregistered directional clip", l.ID)
			}
		}
		for key, c := range l.Clips {
			if (c.Asset == "") != (c.Sheet == nil) {
				return fmt.Errorf("%s: incomplete clip sheet %q", l.ID, key)
			}
			asset, sheet := l.ClipSource(c)
			if err := registerSheet(asset, l.Size, sheet); err != nil {
				return fmt.Errorf("%s/%s: %w", l.ID, key, err)
			}
			if !validID(key) || c.Row < 0 || c.Row >= sheet[1]/l.Size || c.Count < 1 || c.Count > sheet[0]/l.Size || c.Ticks < 1 || c.Ticks > 240 {
				return fmt.Errorf("%s: invalid clip %q", l.ID, key)
			}
		}
		if _, ok := l.Clips[l.Stride]; !ok && (l.Stride != "" || !l.Optional) {
			return fmt.Errorf("%s: missing walking clip", l.ID)
		}
		if _, ok := l.Clips[l.Night]; !ok && l.Night != "" {
			return fmt.Errorf("%s: missing night clip", l.ID)
		}
		looks[l.ID] = i
	}
	ids := map[string]bool{}
	var waterRects, landRects, landFeet, legacySweeps []image.Rectangle
	for i := range d.Animals {
		a := &d.Animals[i]
		k, ok := looks[a.Look]
		b := a.Yard
		if !validID(a.ID) || ids[a.ID] || !ok || a.Delay < 0 || a.Delay > 1800 {
			return fmt.Errorf("invalid actor, look or timing for %q", a.ID)
		}
		ids[a.ID] = true
		a.lookIndex = k
		l := d.Looks[k]
		start, end := a.Visibility()
		if !validTownMinuteWindow(start, end, 90) {
			return fmt.Errorf("%s: invalid visibility window", a.ID)
		}
		if a.Mode == "water-static" {
			if err := validateWaterAnimal(a, &l, t); err != nil {
				return err
			}
			rect := waterActorRect(a.Water, &l)
			for _, prior := range waterRects {
				if prior.Overlaps(rect) {
					return fmt.Errorf("%s: overlapping stationary-water actor footprint", a.ID)
				}
			}
			waterRects = append(waterRects, rect)
			continue
		}
		if a.Mode == "land-static" {
			if err := validateLandAnimal(a, &l, t); err != nil {
				return err
			}
			rect, foot := landActorRect(a.Land, &l), landActorFoot(a.Land, &l)
			for _, prior := range landRects {
				if prior.Overlaps(rect) {
					return fmt.Errorf("%s: overlapping stationary-land actor footprint", a.ID)
				}
			}
			landRects = append(landRects, rect)
			landFeet = append(landFeet, foot)
			continue
		}
		if a.Mode != "" || a.Water != nil || a.Land != nil || l.Stride == "" || len(a.Stops) < 2 || len(a.Stops) > 16 || a.Travel < 16 || a.Travel > 240 || b[0] < 0 || b[1] < 0 || b[2] < 1 || b[2] > 32 || b[3] < 1 || b[3] > 32 || b[0] > t.Rows-b[2] || b[1] > t.Cols-b[3] {
			return fmt.Errorf("invalid actor, look, timing or yard for %q", a.ID)
		}
		yard := image.Rect(b[1]*16, b[0]*16, (b[1]+b[3])*16, (b[0]+b[2])*16)
		for j, p := range a.Stops {
			n := a.Stops[(j+1)%len(a.Stops)]
			for _, c := range [][2]int{p.Cell, n.Cell} {
				if c[0] < b[0] || c[0] >= b[0]+b[2] || c[1] < b[1] || c[1] >= b[1]+b[3] {
					return fmt.Errorf("%s: stop outside yard", a.ID)
				}
			}
			// A land animal may walk vertically only with a registered genuine
			// front/back gait. Never slide a side-facing sheet up a building.
			if _, ok := l.Clips[p.Clip]; !ok || p.Hold < 12 || p.Hold > 3600 || (p.Cell[0] != n.Cell[0] && p.Cell[1] != n.Cell[1]) || (n.Cell[0] > p.Cell[0] && l.South == "") || (n.Cell[0] < p.Cell[0] && l.North == "") || p.Cell == n.Cell {
				return fmt.Errorf("%s: invalid facing, dwell, or stop %d", a.ID, j)
			}
			x, y := p.Cell[1]*16+8, p.Cell[0]*16+8
			nx, ny := n.Cell[1]*16+8, n.Cell[0]*16+8
			sweep := image.Rect(min(x, nx)-l.Radius, min(y, ny)-2, max(x, nx)+l.Radius+1, max(y, ny)+1)
			legacySweeps = append(legacySweeps, sweep)
			if !sweep.In(yard) {
				return fmt.Errorf("%s: footprint leaves yard", a.ID)
			}
			for _, solid := range t.contact {
				if sweep.Overlaps(solid) {
					return fmt.Errorf("%s: route crosses fixture or fence", a.ID)
				}
			}
			for col := sweep.Min.X / 16; col <= (sweep.Max.X-1)/16; col++ {
				for row := sweep.Min.Y / 16; row <= (sweep.Max.Y-1)/16; row++ {
					if _, wet := t.WaterMask(row, col); wet {
						return fmt.Errorf("%s: route crosses water", a.ID)
					}
					if t.GroundAt(row, col) != "grass" {
						return fmt.Errorf("%s: route crosses paved ground", a.ID)
					}
				}
			}
			for _, v := range t.Fixtures {
				if v.Approach != nil && townPoint(*v.Approach).In(sweep.Inset(-12)) {
					return fmt.Errorf("%s: route overlaps service", a.ID)
				}
			}
			if l.Optional && overlapsTownFishing(sweep.Inset(-4), t) {
				return fmt.Errorf("%s: route overlaps fishing stance/target", a.ID)
			}
			for _, gate := range [][2]int{t.Portal.TownCell, t.Portal.TownArrival} {
				if townPoint(gate).In(sweep.Inset(-12)) {
					return fmt.Errorf("%s: route overlaps portal", a.ID)
				}
			}
		}
	}
	// Check after all actor modes have been visited. A land sprite may
	// overhang water as transparent padding; its actual contact may never
	// be in the water actor's envelope or another animal's swept route.
	for _, foot := range landFeet {
		for _, water := range waterRects {
			if foot.Overlaps(water) {
				return fmt.Errorf("stationary-land foot overlaps stationary-water actor")
			}
		}
		for _, sweep := range legacySweeps {
			if foot.Overlaps(sweep) {
				return fmt.Errorf("stationary-land foot overlaps legacy yard route")
			}
		}
	}
	return nil
}

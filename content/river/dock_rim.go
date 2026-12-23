package rivercontent

import "fmt"

// DockRim is surface artwork only, drawn for the entire pier irrespective of
// the neighboring terrain. None of its stamps reserves cells or blocks its
// western mouth. Frame coordinates are relative to the named whole source PNG.
type DockRim struct {
	Asset string   `json:"asset"`
	North DockBand `json:"north"`
	South DockBand `json:"south"`
}

type DockBand struct {
	West     [4]int  `json:"west"`
	WestTail *[4]int `json:"west_tail,omitempty"` // optional visual continuation, flush left and directly below the cap
	Body     [4]int  `json:"body"`
	East     [4]int  `json:"east"`
	CapLift  int     `json:"cap_lift"` // cap top = body top minus this visual offset, in native pixels
}

func (r *DockRim) Frames(yield func(string, [4]int) bool) {
	if r == nil {
		return
	}
	for _, side := range []struct {
		key  string
		band DockBand
	}{{"north", r.North}, {"south", r.South}} {
		for _, part := range []struct {
			key string
			q   [4]int
		}{{"west", side.band.West}, {"body", side.band.Body}, {"east", side.band.East}} {
			if !yield("dock.rim."+side.key+"."+part.key, part.q) {
				return
			}
		}
		if q := side.band.WestTail; q != nil && !yield("dock.rim."+side.key+".west_tail", *q) {
			return
		}
	}
}

// Spans visits [x,x+frame.width) once per stamp, x measured from the deck's
// west end. A validated band's three parts tile exactly the physical width.
func (b DockBand) Spans(yield func(int, [4]int) bool) {
	if b.Body[2] < 1 || b.West[2] < 1 || b.East[2] < 1 || !yield(0, b.West) {
		return
	}
	width := DockWidthCells * dockTile
	for x := b.West[2]; x < width-b.East[2]; x += b.Body[2] {
		if !yield(x, b.Body) {
			return
		}
	}
	yield(width-b.East[2], b.East)
}

func validateDockRim(r *DockRim) error {
	if r == nil {
		return nil
	} // legacy pack explicitly authored its dock before rims existed
	if !dockPNG(r.Asset) {
		return fmt.Errorf("terrain.dock.rim.asset: expected a portable relative PNG path")
	}
	for name, q := range r.Frames {
		if !dockFrame(q, 32) || q[3] > 16 {
			return fmt.Errorf("terrain.%s: invalid native crop (max 32x16)", name)
		}
	}
	for _, side := range []struct {
		key  string
		band DockBand
	}{{"north", r.North}, {"south", r.South}} {
		b := side.band
		if tail := b.WestTail; tail != nil && (tail[2] > b.West[2] || tail[3] > 8) {
			return fmt.Errorf("terrain.dock.rim.%s.west_tail: tail must fit its cap width and extend at most 8px", side.key)
		}
		if b.CapLift < 0 || b.CapLift > 4 || b.Body[3] > 8 {
			return fmt.Errorf("terrain.dock.rim.%s: cap_lift must be 0..4 and beam height 1..8 pixels", side.key)
		}
		for _, cap := range [][4]int{b.West, b.East} {
			if cap[3] < b.Body[3]+b.CapLift || cap[3] > b.Body[3]+b.CapLift+4 {
				return fmt.Errorf("terrain.dock.rim.%s: a lifted corner must cover the entire beam edge, with at most 4px of extra trim", side.key)
			}
		}
		span := DockWidthCells*dockTile - b.West[2] - b.East[2]
		if span < b.Body[2] || span%b.Body[2] != 0 {
			return fmt.Errorf("terrain.dock.rim.%s: the center repeat must fill the span between end caps exactly", side.key)
		}
	}
	return nil
}

package river

import (
	"image"
	"math"

	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// Present only in a v2 away save. Player is the active location; the farm
// return anchor is not a second avatar and never owns inventory or time.
type TownVisit struct {
	Zone       string    `json:"zone"`
	Content    string    `json:"content"`
	FarmReturn world.Vec `json:"farmReturn"`
}

func (s *State) InTown() bool { return s != nil && s.TownVisit != nil }
func townCell(a [2]int) Cell  { return At(a[0], a[1]) }
func FarmTownGate() Cell      { return townCell(rivercontent.Active().Town.Portal.FarmCell) }
func activeTownID() string    { return rivercontent.Active().Town.ID }
func farmPortalReserved(p Cell) bool {
	t := &rivercontent.Active().Town.Portal
	return p == townCell(t.FarmCell) || p == townCell(t.FarmArrival)
}

// Only the declared arrival or the player's actual nearby entry position
// can be a return, never an arbitrary distant farm coordinate from a save.
func validFarmReturn(v world.Vec) bool {
	p := &rivercontent.Active().Town.Portal
	return v == townCell(p.FarmArrival).Center() || world.Dist2(v, townCell(p.FarmCell).Center()) <= townReach*townReach
}
func TownExit() Cell { return townCell(rivercontent.Active().Town.Portal.TownCell) }
func TownDimensions() (cols, rows int) {
	t := &rivercontent.Active().Town
	return t.Cols, t.Rows
}

// This is also F8's source. Decorative art and villagers do not reserve
// extra feet space; a facade uses only its authored ground rectangle.
func TownCollisionRects(yield func(image.Rectangle) bool) {
	rivercontent.Active().Town.CollisionRects(yield)
}

// TownSweepClear exposes the exact headless town collision predicate to the
// authoritative online room service without constructing a private farm State.
// It does not change positions, the clock, inventory, or any save.
func TownSweepClear(a, b world.Vec) bool {
	return townSweep(a, b)
}

func townSweep(a, b world.Vec) bool {
	f := currentSole()
	l, r := min(a.X, b.X)+float64(f.Left), max(a.X, b.X)+float64(f.Right)
	t, d := min(a.Y, b.Y)+float64(f.Top), max(a.Y, b.Y)+float64(f.Bottom)
	w, h := TownDimensions()
	if !(l >= 0 && t >= 0 && r < float64(w*Tile) && d < float64(h*Tile)) {
		return false
	}
	clear := true
	TownCollisionRects(func(v image.Rectangle) bool {
		clear = !(l < float64(v.Max.X) && r >= float64(v.Min.X) && t < float64(v.Max.Y) && d >= float64(v.Min.Y))
		return clear
	})
	return clear && !townWaterBlocks(l, t, r, d)
}

func (s *State) activeSweep(a, b world.Vec) bool {
	if s.InTown() {
		return townSweep(a, b)
	}
	return s.contactsFree(a, b)
}

func townEdge(a, b world.Vec) bool {
	if a.X == b.X || a.Y == b.Y {
		return townSweep(a, b)
	}
	k := world.Vec{X: b.X, Y: a.Y}
	if townSweep(a, k) && townSweep(k, b) {
		return true
	}
	k = world.Vec{X: a.X, Y: b.Y}
	return townSweep(a, k) && townSweep(k, b)
}

// Decode and transition check: a point must communicate with the actual
// exit, not just be an unoccupied coordinate behind a solid wall. Validate
// traversed segments with precisely the swept runtime sole.
func townCanReturn(start world.Vec) bool {
	if !townSweep(start, start) {
		return false
	}
	w, h := TownDimensions()
	goal := TownExit()
	first := Locate(start)
	seen := make([]bool, w*h)
	queue := make([]Cell, 1, 64)
	queue[0] = first
	seen[first.Row*w+first.Col] = true
	for i := 0; i < len(queue); i++ {
		c := queue[i]
		a := c.Center()
		if i == 0 {
			a = start
		}
		if c == goal && townEdge(a, goal.Center()) {
			return true
		}
		for _, d := range [...]Cell{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
			q := c.Add(d.Row, d.Col)
			if q.Row < 0 || q.Col < 0 || q.Row >= h || q.Col >= w {
				continue
			}
			j := q.Row*w + q.Col
			if seen[j] || !townEdge(a, q.Center()) {
				continue
			}
			queue = append(queue, q)
			seen[j] = true
		}
	}
	return false
}

const townReach = 22.0 // normal one-cell interaction plus a little room at the soles
func townNear(a, b world.Vec) bool {
	return world.Dist2(a, b) <= townReach*townReach && townEdge(a, b)
}

// TownPortalReach applies the exact native town portal distance and swept route.
func TownPortalReach(v world.Vec) bool { return townNear(v, TownExit().Center()) }

func (s *State) NearTravel() bool {
	if s.InInterior() {
		return false
	}
	if s == nil {
		return false
	}
	v := s.Player
	if s.InTown() {
		return s.TownVisit.Zone == rivercontent.Active().Town.ID && TownPortalReach(v)
	}
	c := FarmTownGate()
	if world.Dist2(v, c.Center()) > townReach*townReach || !s.contactsFree(v, v) {
		return false
	}
	if s.contactsFree(c.Center(), c.Center()) {
		return s.routeEdge(v, c.Center())
	}
	// Grandfather a post or other object already placed on this newly
	// registered marker. A reachable adjacent road approach is sufficient.
	for _, d := range [...]Cell{{0, -1}, {0, 1}, {1, 0}, {-1, 0}} {
		k := c.Add(d.Row, d.Col).Center()
		if world.Dist2(v, k) <= Tile*Tile && s.routeEdge(v, k) {
			return true
		}
	}
	return false
}

// TryTravel is an interaction command (one key/button press, not a held
// input). Refusals are side-effect free. No clock tick or economic action
// is implied. Returning reuses the known reachable farm-side entrance.
func (s *State) TryTravel() bool {
	if !s.NearTravel() {
		return false
	}
	t := &rivercontent.Active().Town
	if s.InTown() {
		back := s.TownVisit.FarmReturn
		if !validFarmReturn(back) || s.farmRoutes(back, false) != "" {
			return false
		}
		s.Player = back
		s.TownVisit = nil
		s.treeZoneEpoch++
		s.setZoneVersion()
		return true
	}
	target := townCell(t.Portal.TownArrival).Center()
	if !townCanReturn(target) {
		return false
	}
	back := townCell(t.Portal.FarmArrival).Center()
	// An old structure may cover this new preferred arrival. Never move it
	// or teleport beyond it; preserve the position from which the player
	// actually reached the marker instead.
	if !s.routeEdge(s.Player, back) || s.farmRoutes(back, false) != "" {
		back = s.Player
	}
	if s.farmRoutes(back, false) != "" {
		return false
	}
	// Older builds reject v2 instead of treating the town's coordinates
	// as a farm position and overwriting this journey on save.
	s.TownVisit = &TownVisit{Zone: t.ID, Content: rivercontent.Active().Digest(), FarmReturn: back}
	s.Player = target
	s.treeZoneEpoch++
	s.setZoneVersion()
	return true
}

func (s *State) NearbyResident() string {
	if !s.InTown() || s.TownVisit.Zone != activeTownID() {
		return ""
	}
	t := &rivercontent.Active().Town
	id := ""
	best := math.Inf(1)
	for _, n := range t.Residents {
		if rivercontent.Active().TownLife.Passive(n.ID) {
			continue
		}
		p := townCell(n.Cell).Center()
		d := world.Dist2(s.Player, p)
		if d < best && townNear(s.Player, p) {
			id = n.ID
			best = d
		}
	}
	return id
}
func (s *State) nearbyTownFixture() *rivercontent.TownFixture {
	if !s.InTown() || s.TownVisit.Zone != activeTownID() {
		return nil
	}
	t := &rivercontent.Active().Town
	var result *rivercontent.TownFixture
	best := math.Inf(1)
	for i := range t.Fixtures {
		f := &t.Fixtures[i]
		if f.Approach == nil || f.Service == "" || f.Service == "none" {
			continue
		}
		front, foot := townCell(*f.Approach).Center(), townCell(f.Cell).Center()
		// Do not open a front-counter action from the back through a wall.
		if (s.Player.X-foot.X)*(front.X-foot.X)+(s.Player.Y-foot.Y)*(front.Y-foot.Y) < 0 {
			continue
		}
		check := func(p world.Vec) {
			if d := world.Dist2(s.Player, p); d < best && townNear(s.Player, p) {
				result = f
				best = d
			}
		}
		check(front)
		for _, n := range t.Residents {
			// Only staff actually stationed at this front counter extend its
			// service. Away from it they are ordinary conversation targets.
			if n.Venue != f.ID || rivercontent.Active().TownLife.Passive(n.ID) {
				continue
			}
			p := townCell(n.Cell).Center()
			if world.Dist2(front, p) <= 4*Tile*Tile && townEdge(front, p) {
				check(p)
			}
		}
	}
	return result
}
func (s *State) NearbyVenue() string {
	if f := s.nearbyTownFixture(); f != nil {
		return f.ID
	}
	return ""
}
func (s *State) NearbyTownService() string {
	if f := s.nearbyTownFixture(); f != nil {
		return f.Service
	}
	return ""
}

// On decode only, a revised layout with the same stable zone ID can cover a
// formerly valid in-town position. Fall back to the validated town entry;
// never reinterpret it on the farm, revive out-of-bounds feet, alter a farm
// object or write the slot here. A retired venue ID isn't needed for saves.
func (s *State) rebindTownContent() {
	v := s.TownVisit
	active := rivercontent.Active()
	if v.Zone != active.Town.ID || v.Content == active.Digest() || len(v.Content) != 64 || !validFarmReturn(v.FarmReturn) || s.farmRoutes(v.FarmReturn, false) != "" {
		return
	}
	for _, c := range v.Content {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return
		}
	}
	p := s.Player
	w, h := TownDimensions()
	sole := currentSole()
	if !(p.X+float64(sole.Left) >= 0 && p.Y+float64(sole.Top) >= 0 && p.X+float64(sole.Right) < float64(w*Tile) && p.Y+float64(sole.Bottom) < float64(h*Tile)) {
		return
	}
	// A new block can displace the soles directly, or new walls can
	// enclose otherwise valid ground. Both require the same safe landing.
	if !townCanReturn(p) {
		landing := townCell(active.Town.Portal.TownArrival).Center()
		if !townCanReturn(landing) {
			return
		}
		s.Player = landing
	}
	v.Content = active.Digest()
}
func (s *State) validZoneVersion() bool {
	return s.Version == s.requiredZoneVersion() && !(s.InTown() && s.InInterior())
}
func currentTownContent() string { return rivercontent.Active().Digest() }

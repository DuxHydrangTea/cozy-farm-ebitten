package river

import (
	"image"
	"math"

	"cozyfarm.local/golang/internal/world"
)

type FishingSite uint8

const (
	FishingFarm FishingSite = iota + 1
	FishingTown
)

type FishingFacing uint8

const (
	FishNorth FishingFacing = iota + 1
	FishEast
	FishSouth
	FishWest
)

// FishingSpot is a content contract, not an automatic "near any water" rule.
// This pure domain receives explicitly reviewed stances and cast targets;
// the canonical live registration is in fishing_state.go.
type FishingSpot struct {
	ID, Tag         string
	Site            FishingSite
	Stance          Cell
	Facing          FishingFacing
	Targets         []Cell
	CooldownMinutes int
}

func fishingDirection(f FishingFacing) (Cell, bool) {
	switch f {
	case FishNorth:
		return At(-1, 0), true
	case FishEast:
		return At(0, 1), true
	case FishSouth:
		return At(1, 0), true
	case FishWest:
		return At(0, -1), true
	default:
		return Cell{}, false
	}
}

func spotCellValid(site FishingSite, p Cell) bool {
	switch site {
	case FishingFarm:
		return p.Valid()
	case FishingTown:
		w, h := TownDimensions()
		return p.Row >= 0 && p.Row < h && p.Col >= 0 && p.Col < w
	default:
		return false
	}
}

func validFishingSpot(spot FishingSpot) bool {
	d, ok := fishingDirection(spot.Facing)
	if !ok || !validFishingID(spot.ID) || !validFishingID(spot.Tag) || !spotCellValid(spot.Site, spot.Stance) ||
		len(spot.Targets) < 1 || len(spot.Targets) > 3 || spot.CooldownMinutes < 5 || spot.CooldownMinutes > 10 {
		return false
	}
	for i, target := range spot.Targets {
		dr, dc := target.Row-spot.Stance.Row, target.Col-spot.Stance.Col
		n := dr*d.Row + dc*d.Col
		if !spotCellValid(spot.Site, target) || n < 1 || n > 3 || dr != n*d.Row || dc != n*d.Col {
			return false
		}
		for _, prior := range spot.Targets[:i] {
			if prior == target {
				return false
			}
		}
	}
	return true
}

// A feet position on blue art is not by itself enough to be a cast target;
// the center must be in the current, continuous water collider.
func fishingWater(site FishingSite, p Cell) bool {
	v := p.Center()
	if site == FishingTown {
		return townWaterBlocks(v.X, v.Y, v.X, v.Y)
	}
	return Land(p) == Water && shoreShapeOverlap(p, v.X, v.Y, v.X, v.Y)
}

func fishingDryCell(site FishingSite, p Cell) bool {
	if site == FishingTown {
		stamp, _ := TownShoreArt(p)
		return stamp == nil
	}
	k := Land(p)
	return k != Water && k != Falls
}

func fishingStance(s *State, spot FishingSpot, facing FishingFacing, blocked bool) bool {
	return s != nil && fishingStanceAt(s, s.Player, spot, facing, blocked)
}

func fishingStanceAt(s *State, position world.Vec, spot FishingSpot, facing FishingFacing, blocked bool) bool {
	if s == nil || blocked || facing != spot.Facing || s.InTown() != (spot.Site == FishingTown) ||
		s.InTown() && s.TownVisit.Zone != activeTownID() {
		return false
	}
	// The whole marked stance tile is eligible, not a hidden circle around
	// its center. Still require a dry cell and the actual collision-safe
	// sole; the independent ray check still starts at the player's feet.
	return s.Fits(position) && Locate(position) == spot.Stance && fishingDryCell(spot.Site, spot.Stance)
}

func fishingCastClear(s *State, spot FishingSpot, target Cell) bool {
	return fishingCastClearAt(s, s.Player, spot, target)
}

func fishingCastClearAt(s *State, position world.Vec, spot FishingSpot, target Cell) bool {
	if !fishingWater(spot.Site, target) {
		return false
	}
	a, b := position, target.Center()
	hits := func(r image.Rectangle) bool { return fishingSegmentHits(a, b, r) }
	if spot.Site == FishingTown {
		clear := true
		TownCollisionRects(func(r image.Rectangle) bool {
			clear = !hits(r)
			return clear
		})
		return clear
	}
	// Surface deposits are not indexed ordinary objects. Use the same
	// live physical ground rectangles that movement/F8 uses; depleted
	// nodes intentionally do not obstruct a line.
	for node := range s.SurfaceResources {
		if hits(node.Ground) {
			return false
		}
	}
	l, r := int(math.Min(a.X, b.X))/Tile, int(math.Max(a.X, b.X))/Tile
	t, d := int(math.Min(a.Y, b.Y))/Tile, int(math.Max(a.Y, b.Y))/Tile
	// A shifted prop may extend out of its originating grid cell, just as in
	// State.freeBounds. No sprite canopy or art bounds enter this check.
	for row := max(0, t-1); row <= d; row++ {
		for col := max(0, l-1); col <= r; col++ {
			if i := s.Index(At(row, col)); i >= 0 {
				clear := true
				s.CollisionRects(i, func(r image.Rectangle) bool {
					clear = !hits(r)
					return clear
				})
				if !clear {
					return false
				}
			}
		}
	}
	return true
}

// Segment/closed-footprint slab test. A cast grazing a solid edge is
// conservatively refused; successive water cells aren't solid for a line.
func fishingSegmentHits(a, b world.Vec, r image.Rectangle) bool {
	if r.Empty() {
		return false
	}
	t0, t1 := 0.0, 1.0
	for _, v := range [][4]float64{
		{a.X, b.X - a.X, float64(r.Min.X), float64(r.Max.X)},
		{a.Y, b.Y - a.Y, float64(r.Min.Y), float64(r.Max.Y)},
	} {
		if v[1] == 0 {
			if v[0] < v[2] || v[0] > v[3] {
				return false
			}
			continue
		}
		in, out := (v[2]-v[0])/v[1], (v[3]-v[0])/v[1]
		t0, t1 = math.Max(t0, math.Min(in, out)), math.Min(t1, math.Max(in, out))
		if t0 > t1 {
			return false
		}
	}
	return true
}

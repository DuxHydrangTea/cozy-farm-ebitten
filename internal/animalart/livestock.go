package animalart

import (
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"math"
)

// LivestockAction is a renderer projection, independent of the simulation
// and unused by the classic herd, ducks, sheep or bees.
type LivestockAction uint8

const (
	LivestockIdle LivestockAction = iota
	LivestockWalk
	LivestockForage
	LivestockShelter
)

// LivestockMotion is authored state + actual distance along the current
// leg. Neither player motion nor a global animation clock advances feet.
type LivestockMotion struct {
	Facing, Side      int
	Action            LivestockAction
	Distance, Elapsed float64
}

func strideFrame(species int, distance float64, count int) int {
	if count <= 0 || distance < 0 || math.IsNaN(distance) || math.IsInf(distance, 0) {
		return 0
	}
	perFrame := 2.5
	if species == farm.Cow {
		perFrame = 2.0
	}
	return int(math.Mod(math.Floor(distance/perFrame), float64(count)))
}

// Existing owner-audited idle and stationary forage rows. These are
// optional groups so older partial art installations still retain the
// original required walk + idle poses. No new source is embedded.
func livestockExtraGroups(species int) [][]frame {
	switch species {
	case farm.Chicken:
		return [][]frame{{{0, 1}}, {{2, 0}, {2, 1}, {2, 2}, {2, 3}, {2, 4}, {2, 5}, {2, 6}, {2, 7}}}
	case farm.Cow:
		return [][]frame{{{0, 1}}, {{1, 1}}, {{2, 1}}, {{6, 0}, {6, 1}, {6, 2}, {6, 3}, {6, 4}, {6, 5}, {6, 6}, {6, 7}}}
	}
	return nil
}
func visibleLivestockFrame(im image.Image, species int, f frame) bool {
	if im == nil {
		return false
	}
	rect := f.rect(specs[species].size)
	if !rect.In(im.Bounds()) {
		return false
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a > 0 {
				return true
			}
		}
	}
	return false
}
func verifiedLivestockExtraFrames(im image.Image, species int) []frame {
	var out []frame
	for _, group := range livestockExtraGroups(species) {
		valid := true
		for _, f := range group {
			if !visibleLivestockFrame(im, species, f) {
				valid = false
				break
			}
		}
		if valid {
			out = append(out, group...)
		}
	}
	return out
}
func livestockElapsedColumn(elapsed, fps float64, count int) int {
	if elapsed < 0 || math.IsNaN(elapsed) || math.IsInf(elapsed, 0) {
		return 0
	}
	return int(math.Mod(math.Floor(math.Mod(elapsed, float64(count)/fps)*fps), float64(count)))
}

// State-local elapsed controls only verified stationary art. Actual distance
// selects feet; a stopped actor never samples a walking frame.
func selectLivestockFrame(species int, m LivestockMotion, reduced bool) (frame, bool) {
	if species != farm.Chicken && species != farm.Cow {
		return frame{}, false
	}
	s := specs[species]
	side := m.Side
	if m.Facing == farm.West || m.Facing == farm.East {
		side = m.Facing
	}
	flip := side == farm.East
	moving := m.Action == LivestockWalk && !reduced && m.Distance >= 0 && !math.IsNaN(m.Distance) && !math.IsInf(m.Distance, 0)
	idle := 0
	if s.vertical && (m.Facing == farm.North || m.Facing == farm.South) {
		idle, walk := 1, 4
		if m.Facing == farm.North {
			idle, walk = 2, 5
		}
		if moving {
			return frame{walk, strideFrame(species, m.Distance, s.walkCount)}, false
		}
		col := 0
		if !reduced && m.Action != LivestockWalk {
			col = livestockElapsedColumn(m.Elapsed, 1.5, 2)
		}
		// No front/back grazing art is audited. Preserve direction instead.
		return frame{idle, col}, false
	}
	if moving {
		return frame{s.walkRow, strideFrame(species, m.Distance, s.walkCount)}, flip
	}
	if !reduced && m.Action == LivestockForage {
		row := 2
		if species == farm.Cow {
			row = 6
		}
		return frame{row, livestockElapsedColumn(m.Elapsed, 6, 8)}, flip
	}
	col := 0
	if !reduced && m.Action != LivestockWalk {
		col = livestockElapsedColumn(m.Elapsed, 1.5, 2)
	}
	return frame{idle, col}, flip
}

// DrawLivestock is a cached atlas draw only. A missing or rejected
// sheet returns false so the caller can use its independent fallback.
func (a *Art) DrawLivestock(dst *ebiten.Image, species int, x, y, zoom float64, m LivestockMotion, reduced bool) bool {
	if a == nil || dst == nil || (species != farm.Chicken && species != farm.Cow) || a.atlas[species] == nil || !(zoom > 0 && zoom <= 16) || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	f, flip := selectLivestockFrame(species, m, reduced)
	if a.drawFrame(dst, species, x, y, zoom, f, flip) {
		return true
	}
	// Optional frames never replace the known direction-specific idle.
	m.Action = LivestockIdle
	f, flip = selectLivestockFrame(species, m, true)
	return a.drawFrame(dst, species, x, y, zoom, f, flip)
}

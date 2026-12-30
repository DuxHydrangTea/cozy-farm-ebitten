package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"math"
)

// The game's preexisting crafting-material ledger is independent of the produce/seed bag.
// All durations below are active farm ticks; menus/town/closed saves don't simulate pickups.
const woodFlight = 20
const woodSettle = 30
const maxWoodDrops = Size * 8

type WoodDrop struct {
	ID      uint64    `json:"id"`
	Pos     world.Vec `json:"pos"`
	Landing world.Vec `json:"landing"`
	Age     int       `json:"age"`
	Radius  int       `json:"radius"`
}

const maxTreeDamage = 15 // largest legal profile has 16 hits
func (o Object) harvestProfile() (c.WoodProfile, bool) {
	t, ok := o.treeDefinition()
	if !ok {
		return c.WoodProfile{}, false
	}
	return c.Active().Trees.Harvest(t), true
}
func (o Object) RemainingStrikes() int {
	p, ok := o.harvestProfile()
	if !ok {
		return 0
	}
	return max(1, p.Hits-o.ChopDamage)
}
func (s *State) TreeStrikesRemaining(o Object) int {
	if o.PlantedTree != nil {
		if !IsPlantableTreeSpecies(o.TypeID) {
			return 0
		}
		if s.plantedStage(o) != TreeMature {
			return 1
		}
		return s.ToolUpgrades.AxeStrikesRemaining(ForestryMatureBaseHits, o.ChopDamage)
	}
	p, ok := o.harvestProfile()
	if !ok {
		return 0
	}
	return s.ToolUpgrades.AxeStrikesRemaining(p.Hits, o.ChopDamage)
}

func (s *State) canStrikeTree(i int) bool {
	o := s.Objects[i]
	p, ok := o.harvestProfile()
	if o.PlantedTree != nil {
		sp, valid := treeSpecies(o.TypeID)
		if !valid || !s.canReachPlantedTree(i) {
			return false
		}
		if s.plantedStage(o) != TreeMature {
			return true
		}
		p.Hits, p.Yield = ForestryMatureBaseHits, sp.WoodYield
	}
	if !ok || s.InTown() || world.Dist2(s.Player, o.Anchor()) > 28*28 {
		return false
	}
	return s.ToolUpgrades.AxeStrikesRemaining(p.Hits, o.ChopDamage) > 1 || len(s.WoodDrops) <= maxWoodDrops-p.Yield && s.NextWoodID <= math.MaxUint64-uint64(p.Yield)
}

func (s *State) strikeTree(i int) bool {
	if !s.canStrikeTree(i) {
		return false
	}
	o := s.Objects[i]
	p, _ := o.harvestProfile()
	if o.PlantedTree != nil {
		if s.plantedStage(o) != TreeMature {
			s.detachObject(i)
			return true
		}
		sp, _ := treeSpecies(o.TypeID)
		p.Hits, p.Yield = ForestryMatureBaseHits, sp.WoodYield
	}
	if s.ToolUpgrades.AxeStrikesRemaining(p.Hits, o.ChopDamage) > 1 {
		s.Objects[i].ChopDamage++
		s.markObjectDirty(i)
		return true
	}
	s.detachObject(i)
	root := o.TreeGround().Root
	from := o.Anchor().Add(world.Vec{X: float64(root.Min.X+root.Max.X) / 2, Y: float64(root.Min.Y+root.Max.Y) / 2})
	for k := 0; k < p.Yield; k++ {
		// Fan logs into pasture, not the neighboring river, building, or wall.
		// Endpoints are sampled without disturbing farm/weather RNG.
		phase := float64(Hash(o.Foot.ID())%360) * math.Pi / 180
		angle := phase + float64(k)*2*math.Pi/float64(p.Yield)
		landing := from
		for n := 0; n < 8; n++ {
			a := angle + float64(n)*math.Pi/4
			v := from.Add(world.Vec{X: 8 * math.Cos(a), Y: 8 * math.Sin(a)})
			if Locate(v).Valid() && s.Fits(v) {
				landing = v
				break
			}
		}
		s.NextWoodID++
		s.WoodDrops = append(s.WoodDrops, WoodDrop{ID: s.NextWoodID, Pos: from, Landing: landing, Radius: p.Radius})
	}
	// Award once for a completed resource tree, not for each strike/drop.
	if p.Yield > 0 {
		s.AwardXP(XPFor(XPTree, 0))
	}
	return true
}
func (d WoodDrop) Height() int {
	if d.Age >= woodFlight {
		return 0
	}
	t := float64(d.Age) / woodFlight
	return int(math.Round(8*(1-t) + 24*t*(1-t)))
}

// StepWoodDrops advances a single frame on the farm. Each physical unit settles
// before pickup, then moves toward the feet. Credit and removal occur together.
func (s *State) StepWoodDrops() int {
	if s.InTown() || len(s.WoodDrops) == 0 {
		return 0
	}
	live := s.WoodDrops[:0]
	picked := 0
	for _, d := range s.WoodDrops {
		if d.Age < woodSettle {
			if d.Age < woodFlight {
				rem := float64(woodFlight - d.Age)
				d.Pos.X += (d.Landing.X - d.Pos.X) / rem
				d.Pos.Y += (d.Landing.Y - d.Pos.Y) / rem
			}
			d.Age++
		} else if s.Wood >= 0 && s.Wood < math.MaxInt {
			dx, dy := s.Player.X-d.Pos.X, s.Player.Y-d.Pos.Y
			ds := dx*dx + dy*dy
			if ds <= float64(d.Radius*d.Radius) {
				if ds <= 2.25*2.25 {
					s.Wood++
					picked++
					continue
				}
				scale := 2.25 / math.Sqrt(ds)
				d.Pos.X += dx * scale
				d.Pos.Y += dy * scale
			}
		}
		live = append(live, d)
	}
	if len(live) == 0 {
		s.WoodDrops = nil
	} else {
		s.WoodDrops = live
	}
	return picked
}
func (s *State) validateWoodDrops() error {
	if len(s.WoodDrops) > maxWoodDrops {
		return fmt.Errorf("too many loose wood pieces")
	}
	if len(s.WoodDrops) == 0 {
		return nil
	}
	seen := make(map[uint64]bool, len(s.WoodDrops))
	for _, d := range s.WoodDrops {
		posOK := func(v world.Vec) bool { return v.X >= 0 && v.Y >= 0 && v.X < Cols*Tile && v.Y < Rows*Tile }
		if d.ID == 0 || d.ID > s.NextWoodID || seen[d.ID] || d.Age < 0 || d.Age > woodSettle || d.Radius < 8 || d.Radius > 48 || !posOK(d.Pos) || !posOK(d.Landing) {
			return fmt.Errorf("invalid loose wood %d", d.ID)
		}
		seen[d.ID] = true
	}
	return nil
}

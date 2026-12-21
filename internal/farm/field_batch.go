package farm

import (
	"fmt"

	"cozyfarm.local/golang/internal/world"
)

type FieldBatchAction uint8

const (
	FieldBatchNone FieldBatchAction = iota
	FieldBatchPlant
	FieldBatchHarvest
	FieldBatchFertilize
)

// FieldBatch is a read-only preview of an all-or-nothing batch.
// Cells are physical map IDs, not ledger slots that may be reassigned by planting.
type FieldBatch struct {
	Action FieldBatchAction
	Cells  [5]int
	Count  int
	Ready  bool
}

type fieldBatchPlan struct {
	preview FieldBatch
	slots   [5]int
	yield   [NumItems]int
	bonus   int
}

func plotAction(p Plot, item int) FieldBatchAction {
	switch {
	case p.Crop == 0 && SeedCrop(item) != 0:
		return FieldBatchPlant
	case p.Crop != 0 && p.Growth >= 1:
		return FieldBatchHarvest
	case p.Crop != 0 && item == Fertilizer && !p.Fertilized:
		return FieldBatchFertilize
	}
	return FieldBatchNone
}

// PreviewFieldBatch follows the same relocatable layout and preflight as FieldWork.
// It never moves slots, changes crop progress, spends units or reserves space.
func (g *State) PreviewFieldBatch(target, item int) FieldBatch {
	if g == nil || g.Area != int(world.Farm) {
		return FieldBatch{}
	}
	layout, slot := g.planField(target, item, true)
	return g.planBatch(&layout, slot, item).preview
}

func (g *State) planBatch(layout *world.FieldLayout, i, item int) (p fieldBatchPlan) {
	cap := PlotCapacity(g.Level)
	if i < 0 || i >= cap {
		return p
	}
	action := plotAction(g.Plots[i], item)
	c := SeedCrop(item)
	if action == FieldBatchNone || (action == FieldBatchPlant && (!CanPlant(c, g.Day, g.Level) ||
		(item == WheatSeed && g.Inv[item] == 0 && g.EmergencySeed()))) {
		return p
	}
	filter := action == FieldBatchHarvest && c != 0 && c == g.Plots[i].Crop
	count := 0
	for _, id := range neighbors(world.FieldSlotID(layout, i)) {
		j := findCell(layout, id, cap)
		if j < 0 || plotAction(g.Plots[j], item) != action || (filter && g.Plots[j].Crop != c) {
			continue
		}
		p.slots[count], p.preview.Cells[count] = j, id
		count++
	}
	if count < 2 {
		return fieldBatchPlan{}
	}
	p.preview.Action, p.preview.Count = action, count
	if action != FieldBatchHarvest {
		p.preview.Ready = g.Inv[item] >= count
		return p
	}
	for _, j := range p.slots[:count] {
		crop := g.Plots[j]
		p.yield[Rule(crop.Crop).Produce]++
		if g.wheatBonus(crop) {
			p.bonus++
		}
	}
	for k, n := range p.yield {
		if n > InventoryLimit-g.Inv[k] {
			return p
		}
	}
	// Bonus seed is opportunistic and does not make a real harvest infeasible.
	p.preview.Ready = true
	return p
}

func (g *State) workBatch(i, item int) (string, bool) {
	p := g.planBatch(&g.FieldCells, i, item)
	v := p.preview
	if v.Count == 0 {
		return "", false
	}
	if v.Action != FieldBatchHarvest {
		if !v.Ready || !g.Spend(item, v.Count) {
			return "Not enough seeds or fertilizer for the batch. Use E for one plot.", true
		}
		for _, j := range p.slots[:v.Count] {
			if v.Action == FieldBatchPlant {
				g.Plots[j] = g.planted(j, SeedCrop(item))
			} else {
				g.Plots[j].Fertilized = true
			}
		}
		if v.Action == FieldBatchPlant {
			return "Nearby plots planted.", true
		}
		return "Nearby crops fertilized.", true
	}
	if !v.Ready {
		return "Not enough bag space for the batch. Use E for one plot.", true
	}
	for k, n := range p.yield {
		g.Inv[k] += n
	}
	bonus := min(p.bonus, max(0, InventoryLimit-g.Inv[WheatSeed]))
	g.Inv[WheatSeed] += bonus
	regrew := false
	for _, j := range p.slots[:v.Count] {
		if g.harvested(j) {
			regrew = true
		}
	}
	switch {
	case bonus > 0 && regrew:
		return fmt.Sprintf("Berry bushes regrow. Saved %d wheat seeds.", bonus), true
	case bonus > 0:
		return fmt.Sprintf("Harvested and saved %d wheat seeds.", bonus), true
	case regrew:
		return "Harvested. Fertilized berry bushes will regrow.", true
	}
	return "Nearby crops harvested.", true
}

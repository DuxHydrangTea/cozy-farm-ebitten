package river

import (
	"slices"

	"cozyfarm.local/golang/internal/world/river/pasture"
)

const (
	PenStaleRef PenReason = pasture.NoSafePath + 1 + iota
	PenSpatialConflict
	PenInsufficientMaterials
	PenWrongMode
)

// PenConversionPlan is a read-only quote for one Standard pen. Existing
// integrated rails are NOT returned as items. Fence/Gate are actual stock
// requirements, with reusable independently placed matching fence cells.
type PenConversionPlan struct {
	Ref                         PenRef
	Current, Prospective        PenStatus
	ProposedFoot                Cell
	RequiredFence, RequiredGate int
	FenceCells, GateCells       []Cell
}

type penConversionBounds struct{ top, bottom, left, right int }

// NewCustomPenObject is a read-only proposal for the normal Place path.
// Only successful placement consumes stock and allocates the monotonic ID.
func (s *State) NewCustomPenObject(kind Kind, foot Cell) (Object, bool) {
	if s == nil || !kind.Pen() || s.NextPenID == ^uint64(0) {
		return Object{}, false
	}
	return Object{Kind: kind, Foot: foot, Pen: &PenMeta{ID: s.NextPenID + 1, Schema: PenMetaSchema, Mode: PenCustom, Level: 1}}, true
}

func (s *State) penWorldTrial() *State {
	// Placement/reclaim/conversion do not mutate herd data, fields, economy,
	// processing queues, or referenced metadata. The objects slice, grid,
	// stock and transient caches are the complete spatial mutation set.
	c := *s
	c.Objects = slices.Clone(s.Objects)
	c.penLayout = penLayoutCache{}
	return &c
}

type PenLayoutChange struct {
	Reason        string
	Before, After []PenStatus
}

func (s *State) allPenStatuses() []PenStatus {
	var out []PenStatus
	for i, o := range s.Objects {
		if o.Kind.Pen() {
			if v, ok := s.PenStatusAt(i); ok {
				out = append(out, v)
			}
		}
	}
	return out
}
func (s *State) PreviewPenPlacement(o Object, moving int) PenLayoutChange {
	if s == nil {
		return PenLayoutChange{Reason: "Không hợp lệ"}
	}
	p := PenLayoutChange{Before: s.allPenStatuses()}
	c := s.penWorldTrial()
	p.Reason = c.Place(o, moving, true)
	if p.Reason == "" {
		p.After = c.allPenStatuses()
	}
	return p
}
func (s *State) PreviewPenReclaim(p Cell) PenLayoutChange {
	if s == nil {
		return PenLayoutChange{Reason: "Không hợp lệ"}
	}
	out := PenLayoutChange{Before: s.allPenStatuses()}
	c := s.penWorldTrial()
	switch c.ReclaimBuilt(p, false) {
	case ReclaimReturned:
		out.After = c.allPenStatuses()
	case ReclaimBlockedHinge:
		out.Reason = "Chặn lối cổng"
	default:
		out.Reason = "Không thể thu hồi vật phẩm"
	}
	return out
}

// PreviewPenConversion tries bounded deterministic footprints, preserving the
// Standard house's actual on-screen anchor. Coop's rear compact reservation
// reaches the old integrated back rail, so it needs one extra northern row.
// Other expansion attempts give enough spare ground for all four old slots.
func (s *State) PreviewPenConversion(ref PenRef) (PenConversionPlan, PenReason) {
	p, _, r := s.previewPenConversionTrial(ref)
	return p, r
}
func (s *State) previewPenConversionTrial(ref PenRef) (PenConversionPlan, *State, PenReason) {
	i, ok := s.ResolvePenRef(ref)
	if !ok {
		return PenConversionPlan{}, nil, PenStaleRef
	}
	o := s.Objects[i]
	if o.IsCustomPen() || s.InTown() || s.InInterior() {
		return PenConversionPlan{}, nil, PenWrongMode
	}
	if s.NextPenID == ^uint64(0) && o.Pen == nil {
		return PenConversionPlan{}, nil, PenBadInput
	}
	id := s.NextPenID + 1
	if o.Pen != nil {
		id = o.Pen.ID
	}
	meta := PenMeta{ID: id, Schema: PenMetaSchema, Mode: PenCustom, Level: 1}
	current, _ := s.PenStatusAt(i)
	base := o.FootprintSpec()
	foot := o.Foot.Add(-4, 0)
	outer := penConversionBounds{o.Foot.Row - base.Depth + 1, o.Foot.Row, o.Foot.Col - base.Width/2, o.Foot.Col + base.Width/2}
	if o.Kind == Coop {
		outer.top--
	}
	// First try compact original bounds; enlarge predictably if the old
	// four-slot capacity would otherwise be lost.
	for margin := 0; margin <= 2; margin++ {
		b := penConversionBounds{outer.top - margin, outer.bottom + margin, outer.left - margin, outer.right + margin}
		trial, fences, gates, needF, needG := s.buildPenConversionTrial(i, foot, meta, b)
		if trial == nil {
			continue
		}
		prospective, ok := trial.PenStatusAt(i)
		if !ok || prospective.Reason != PenReady || prospective.Capacity < 4 {
			continue
		}
		p := PenConversionPlan{Ref: ref, Current: current, Prospective: prospective, ProposedFoot: foot, RequiredFence: needF, RequiredGate: needG, FenceCells: fences, GateCells: gates}
		if s.Stock[Fence] < needF || s.Stock[Gate] < needG {
			return p, nil, PenInsufficientMaterials
		}
		trial.Stock[Fence] -= needF
		trial.Stock[Gate] -= needG
		return p, trial, PenReady
	}
	return PenConversionPlan{Ref: ref, Current: current, ProposedFoot: foot}, nil, PenSpatialConflict
}

func (s *State) buildPenConversionTrial(index int, foot Cell, meta PenMeta, b penConversionBounds) (*State, []Cell, []Cell, int, int) {
	c := s.penWorldTrial()
	old := c.Objects[index]
	for p := range old.Cells {
		c.grid[p.ID()] = 0
	}
	o := old
	o.Foot = foot
	o.Pen = &meta
	// The same one-tile clearance contract as Place, evaluated on the
	// original world so legacy already-blocked plots are not overwritten
	// or incorrectly classified as newly blocked.
	if s.blocksPreparedPlot(o) {
		return nil, nil, nil, 0, 0
	}
	canPlace := func(p Cell) bool {
		if !p.Valid() || Land(p) >= Water || farmPortalReserved(p) || c.Index(p) >= 0 {
			return false
		}
		_, field := c.Fields[p.ID()]
		return !field
	}
	for p := range o.Cells {
		if !canPlace(p) {
			return nil, nil, nil, 0, 0
		}
	}
	c.Objects[index] = o
	c.mark(index)
	if c.surfaceObjectBlocksResource(index) {
		return nil, nil, nil, 0, 0
	}
	var fences, gates []Cell
	needF, needG := 0, 0
	for row := b.top; row <= b.bottom; row++ {
		for col := b.left; col <= b.right; col++ {
			if row != b.top && row != b.bottom && col != b.left && col != b.right {
				continue
			}
			p := At(row, col)
			if !p.Valid() {
				return nil, nil, nil, 0, 0
			}
			k := Fence
			if row == b.bottom && col == old.Foot.Col {
				k = Gate
				gates = append(gates, p)
			} else {
				fences = append(fences, p)
			}
			if i := c.Index(p); i >= 0 {
				if c.Objects[i].Kind != k {
					return nil, nil, nil, 0, 0
				}
				continue
			}
			if !canPlace(p) {
				return nil, nil, nil, 0, 0
			}
			if k == Fence {
				needF++
			} else {
				needG++
			}
			i := len(c.Objects)
			c.Objects = append(c.Objects, Object{Kind: k, Foot: p})
			c.mark(i)
			if c.surfaceObjectBlocksResource(i) {
				return nil, nil, nil, 0, 0
			}
		}
	}
	if c.farmRoutes(c.Player, true) != "" {
		return nil, nil, nil, 0, 0
	}
	c.NextPenID = max(c.NextPenID, meta.ID)
	c.structureEpoch++
	c.InvalidatePenLayout()
	return c, fences, gates, needF, needG
}
func samePenConversion(a, b PenConversionPlan) bool {
	return a.Ref == b.Ref && a.ProposedFoot == b.ProposedFoot && a.RequiredFence == b.RequiredFence && a.RequiredGate == b.RequiredGate &&
		a.Current.HerdCount == b.Current.HerdCount && a.Prospective.Capacity == b.Prospective.Capacity &&
		slices.Equal(a.FenceCells, b.FenceCells) && slices.Equal(a.GateCells, b.GateCells)
}

// CommitPenConversion re-previews the exact staged spatial mutation and
// consumes required stock at the same publication point. The provided meta
// must be the existing ID or the next ID; it cannot clone another pen. Any
// economy quote must revalidate separately before invoking this transaction.
func (s *State) CommitPenConversion(plan PenConversionPlan, meta PenMeta) bool {
	fresh, trial, reason := s.previewPenConversionTrial(plan.Ref)
	if reason != PenReady || trial == nil || !samePenConversion(plan, fresh) {
		return false
	}
	i, ok := s.ResolvePenRef(plan.Ref)
	if !ok || trial.Objects[i].Pen == nil || *trial.Objects[i].Pen != meta {
		return false
	}
	// Publish exactly the staged spatial state; no herd, feed, products,
	// coins, unrelated fields or resource state changed during trial.
	s.Objects = trial.Objects
	s.markAllObjectsDirty()
	s.grid = trial.grid
	s.Stock = trial.Stock
	s.NextPenID = trial.NextPenID
	s.structureEpoch++
	s.InvalidatePenLayout()
	s.setZoneVersion()
	return true
}

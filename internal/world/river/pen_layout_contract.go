package river

import (
	"cozyfarm.local/golang/internal/world"
	"cozyfarm.local/golang/internal/world/river/pasture"
)

// PenMode is per instance. A nil Object.Pen (once installed by the world
// adapter) decodes as the historical Standard pen, level 1 and no allocated ID.
type PenMode uint8

const (
	PenStandard PenMode = iota
	PenCustom
)

const PenMetaSchema = 1
const PenMaxLevel = 3
const PenMaxAnimals = pasture.MaxAnimals

// PenMeta is the durable part only. The economy/save lane allocates ID and
// advances the save version only when a mutation succeeds. Region, cap and
// route are derived from current world geometry and must never be persisted.
type PenMeta struct {
	ID     uint64  `json:"id"`
	Schema int     `json:"schema"`
	Mode   PenMode `json:"mode"`
	Level  int     `json:"level"`
}

// PenRef is a comparable, session-bound reference suitable for exact quotes.
// For legacy nil metadata, ID is zero and Kind/Foot/structure are the target.
// The private owner pointer rejects an old ref after reload or profile switch;
// a revision plus exact target identity rejects changed layouts and swaps.
type PenRef struct {
	ID             uint64
	Kind           Kind
	Foot           Cell
	LayoutRevision uint64
	owner          *State
	session        uint64
	structure      uint64
}

// PenReason is an enum, not localized copy. UI maps it to Vietnamese/English.
type PenReason = pasture.Reason

const (
	PenReady             = pasture.Ready
	PenBadInput          = pasture.BadInput
	PenSeedBlocked       = pasture.SeedBlocked
	PenOpenBoundary      = pasture.OpenBoundary
	PenDiagonalGap       = pasture.DiagonalGap
	PenSharedRegion      = pasture.SharedRegion
	PenStandardConflict  = pasture.StandardConflict
	PenProtectedConflict = pasture.ProtectedConflict
	PenRegionTooLarge    = pasture.TooLarge
	PenNoGate            = pasture.NoGate
	PenNoSafePath        = pasture.NoSafePath
)

// PenStatus is the common projection for farm UI, NPC shop, upgrades and
// movement. Capacity is the new-purchase limit, not the size of the herd.
// Returning an invalid/overcrowded layout must not truncate Herd nor feed.
// Cells are snapshots; callers may not mutate a cache through them.
type PenStatus struct {
	Ref                             PenRef
	Mode                            PenMode
	Level, HerdCount                int
	UsableTiles                     int
	AreaCapacity, AnchorCapacity    int
	LevelCapacity, Capacity         int
	Reason                          PenReason
	Region, Usable, Excluded, Gates []Cell
	Gaps, Anchors                   []Cell
	ServiceLane, TroughCells        []Cell
	TroughAnchor                    world.Vec
	ShelterSeed                     Cell
	HasTrough                       bool
}

func (p PenStatus) Overcrowded() bool { return p.HerdCount > p.Capacity }

// PenLayoutValid is intentionally independent of available slots. A full
// or overcrowded valid pen remains careable and a bad region is not a bad save.
func (p PenStatus) PenLayoutValid() bool { return p.Reason == PenReady }

// PenLevelCapacity is the durable herd ceiling, independent of land/layout.
// Save and placement must validate against this (never the actual cap).
func PenLevelCapacity(mode PenMode, level int) int {
	switch mode {
	case PenStandard:
		if level == 1 {
			return 4
		}
	case PenCustom:
		if level >= 1 && level <= PenMaxLevel {
			return 4 * level
		}
	}
	return 0
}

// PenRenderStatus is the small, snapshot-only view needed by world art.
// Full Region/Usable/Excluded/Gaps/Anchors belong to inspection UI, not
// each Draw or JPEG export. Never return mutable aliases into the cache.
type PenRenderStatus struct {
	Ref                      PenRef
	Mode                     PenMode
	Reason                   PenReason
	ServiceLane, TroughCells []Cell
	TroughAnchor             world.Vec
	HasTrough                bool
}

package river

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"cozyfarm.local/golang/internal/world"
)

// StateScalars holds the frequently updated top-level numeric state stored as
// typed relational columns on the farms row.
type StateScalars struct {
	PlayerX, PlayerY                             float64
	Coins, Wood, Harvest, Can, Level, NextAnimal int
	Minutes, Phase, Remaining                    int
	Seed                                         uint32
	TotalXP                                      int64
}

// Scalars snapshots s's top-level scalar columns.
func (s *State) Scalars() StateScalars {
	if s == nil {
		return StateScalars{}
	}
	return StateScalars{
		PlayerX:    s.Player.X,
		PlayerY:    s.Player.Y,
		Coins:      s.Coins,
		Wood:       s.Wood,
		Harvest:    s.Harvest,
		Can:        s.Can,
		Level:      s.Level,
		NextAnimal: s.NextAnimal,
		Minutes:    s.Minutes,
		Phase:      s.Phase,
		Remaining:  s.Remaining,
		Seed:       s.Seed,
		TotalXP:    s.TotalXP,
	}
}

// ApplyScalars installs persisted top-level scalar columns onto s.
func (s *State) ApplyScalars(v StateScalars) {
	if s == nil {
		return
	}
	s.Player = world.Vec{X: v.PlayerX, Y: v.PlayerY}
	s.Coins = v.Coins
	s.Wood = v.Wood
	s.Harvest = v.Harvest
	s.Can = v.Can
	s.Level = v.Level
	s.NextAnimal = v.NextAnimal
	s.Minutes = v.Minutes
	s.Phase = v.Phase
	s.Remaining = v.Remaining
	s.Seed = v.Seed
	s.TotalXP = v.TotalXP
}

// CloneObject performs a complete deep copy of an Object without JSON encoding.
func CloneObject(o Object) Object {
	o.Herd = slices.Clone(o.Herd)
	if o.Hive != nil {
		v := *o.Hive
		o.Hive = &v
	}
	if o.PlantedTree != nil {
		v := *o.PlantedTree
		o.PlantedTree = &v
	}
	if o.Pen != nil {
		v := *o.Pen
		o.Pen = &v
	}
	if o.Processing != nil {
		v := cloneProcessingQueue(o.Processing)
		o.Processing = &v
	}
	return o
}

func cloneObjectsSlice(src []Object) []Object {
	if src == nil {
		return nil
	}
	out := make([]Object, len(src))
	for i, o := range src {
		out[i] = CloneObject(o)
	}
	return out
}

// MarshalCoreJSON serializes s without Fields and Objects so the farms table
// stores only the small (~2-12 KB) core metadata JSON while tiles and objects
// live in farm_tiles and farm_objects.
func (s *State) MarshalCoreJSON() ([]byte, StateScalars, error) {
	if s == nil {
		return nil, StateScalars{}, fmt.Errorf("nil state")
	}
	core := *s
	core.Fields = nil
	core.Objects = nil
	core.dirty = nil
	raw, err := json.Marshal(&core)
	if err != nil {
		return nil, StateScalars{}, err
	}
	return raw, s.Scalars(), nil
}

// SplitRelational decomposes a validated State into its core JSON, scalar
// header columns, sorted tile rows, and ordered object slot rows.
func (s *State) SplitRelational() ([]byte, StateScalars, []DirtyTile, []DirtyObject, error) {
	core, scalars, err := s.MarshalCoreJSON()
	if err != nil {
		return nil, StateScalars{}, nil, nil, err
	}
	var tiles []DirtyTile
	if len(s.Fields) > 0 {
		tiles = make([]DirtyTile, 0, len(s.Fields))
		for id, p := range s.Fields {
			tiles = append(tiles, DirtyTile{CellID: id, Plot: p})
		}
		slices.SortFunc(tiles, func(a, b DirtyTile) int { return a.CellID - b.CellID })
	}
	var objects []DirtyObject
	if len(s.Objects) > 0 {
		objects = make([]DirtyObject, len(s.Objects))
		for i, o := range s.Objects {
			objects[i] = DirtyObject{SlotIndex: i, Object: CloneObject(o)}
		}
	}
	return core, scalars, tiles, objects, nil
}

// AssembleRelational reconstructs a complete State from its core JSON, scalar
// columns, farm_tiles rows and ordered farm_objects rows, without validating;
// callers must run ValidateLoaded as on any repository read.
func AssembleRelational(coreJSON []byte, scalars StateScalars, tiles []DirtyTile, objects []DirtyObject) (*State, error) {
	var s State
	if err := json.Unmarshal(coreJSON, &s); err != nil {
		return nil, err
	}
	s.ApplyScalars(scalars)
	s.Fields = make(map[int]Plot, len(tiles))
	for _, t := range tiles {
		if t.CellID < 0 || t.CellID >= Size {
			return nil, fmt.Errorf("tile cell_id out of bounds: %d", t.CellID)
		}
		if _, dup := s.Fields[t.CellID]; dup {
			return nil, fmt.Errorf("duplicate tile cell_id: %d", t.CellID)
		}
		s.Fields[t.CellID] = t.Plot
	}
	s.Objects = make([]Object, len(objects))
	for i, row := range objects {
		if row.SlotIndex != i {
			return nil, fmt.Errorf("non-contiguous object slot_index %d at %d", row.SlotIndex, i)
		}
		s.Objects[i] = CloneObject(row.Object)
	}
	s.dirty = nil
	return &s, nil
}

// CloneForTransaction returns an isolated deep copy of a validated State
// without serializing Fields or Objects through JSON.
func (s *State) CloneForTransaction() (*State, error) {
	core, scalars, err := s.MarshalCoreJSON()
	if err != nil {
		return nil, err
	}
	var next State
	if err := json.Unmarshal(core, &next); err != nil {
		return nil, err
	}
	next.ApplyScalars(scalars)
	if s.Fields != nil {
		next.Fields = maps.Clone(s.Fields)
	} else {
		next.Fields = make(map[int]Plot)
	}
	next.Objects = cloneObjectsSlice(s.Objects)
	next.LegacyEconomyLoaded = s.LegacyEconomyLoaded
	next.SelectedCrop = s.SelectedCrop
	next.DebugGrowth = s.DebugGrowth
	next.realtimeNowUnix = s.realtimeNowUnix
	next.grid = s.grid
	next.structureEpoch = s.structureEpoch
	next.treeZoneEpoch = s.treeZoneEpoch
	next.surfaceNodesEnabled = s.surfaceNodesEnabled
	if s.surfaceRouteRetries != nil {
		next.surfaceRouteRetries = maps.Clone(s.surfaceRouteRetries)
	}
	next.dirty = nil
	return &next, nil
}

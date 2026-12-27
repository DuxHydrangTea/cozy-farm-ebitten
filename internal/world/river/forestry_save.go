package river

import (
	"fmt"
	"math"
)

// ForestrySaveVersion is the TREE V1 durable-feature gate. A non-nil marker
// remains after the final sapling or tree is removed: retired IDs must not
// be reused and previous readers must not silently rewrite the snapshot.
const ForestrySaveVersion = 8

// MaxTreeStock is a per-species limit, identical on native and Go/WASM.
const MaxTreeStock = 9999

// ForestryMatureBaseHits is the TREE V1 unupgraded mature harvest threshold.
// A persisted tree may have received two hits before an axe upgrade.
const ForestryMatureBaseHits = 3

type ForestryState struct {
	Stock      map[string]int `json:"stock,omitempty"`
	NextTreeID uint64         `json:"nextTreeId,omitempty"`
}

// PlantedTreeMeta belongs only to trees planted by the player. Natural
// objects keep their existing TypeID and ChopDamage fields unchanged.
// Absolute maturity thresholds survive future catalog balance changes.
type PlantedTreeMeta struct {
	ID            uint64 `json:"id"`
	PlantedMinute int    `json:"plantedMinute"`
	MidDawn       int    `json:"midDawn"`
	MatureDawn    int    `json:"matureDawn"`
	MidMinute     int    `json:"midMinute,omitempty"`
	MatureMinute  int    `json:"matureMinute,omitempty"`
}

// ValidateForestry is a pure load/write invariant check. Call the same
// method on both native and browser saves before granting write access.
// The canonical domain catalog, not a second hardcoded species table,
// decides which TypeIDs can be planted.
func (s *State) ValidateForestry() error {
	bad := fmt.Errorf("dữ liệu cây trồng không hợp lệ")
	if s == nil {
		return bad
	}
	if s.Forestry != nil {
		if s.Version < ForestrySaveVersion {
			return bad
		}
		for species, count := range s.Forestry.Stock {
			if !IsPlantableTreeSpecies(species) || count < 1 || count > MaxTreeStock {
				return fmt.Errorf("%w: giá trị kho giống %q", bad, species)
			}
		}
	} else if s.Version == ForestrySaveVersion {
		return bad
	}

	var seen map[uint64]bool
	for i := range s.Objects {
		o := &s.Objects[i]
		p := o.PlantedTree
		if p == nil {
			continue
		}
		if s.Forestry == nil || !o.IsTree() || !IsPlantableTreeSpecies(o.TypeID) ||
			p.ID == 0 || p.ID > s.Forestry.NextTreeID {
			return fmt.Errorf("%w: cây tại %v không có loài hoặc ID hợp lệ", bad, o.Foot)
		}
		if _, ok := o.treeDefinition(); !ok {
			return fmt.Errorf("%w: TypeID không khớp loại cây tại %v", bad, o.Foot)
		}
		if o.Pen != nil || o.Processing != nil || o.WarehouseID != 0 ||
			o.WarehouseLevel != 0 || len(o.Herd) != 0 || o.Stored != 0 ||
			o.Work != 0 || o.Level != 0 || o.Feed != 0 || o.LegacyGoods != 0 {
			return fmt.Errorf("%w: payload không thuộc cây tại %v", bad, o.Foot)
		}
		// The old clock is an int; bound persisted thresholds by the largest
		// minute representable on both 32-bit WASM and 64-bit native. Use
		// comparisons rather than arithmetic on untrusted timestamps.
		if p.PlantedMinute < 0 || p.PlantedMinute > s.Minutes || p.PlantedMinute > math.MaxInt32 {
			return fmt.Errorf("%w: mốc sinh trưởng tại %v", bad, o.Foot)
		}
		if s.RealtimeRules == nil {
			if p.MidMinute != 0 || p.MatureMinute != 0 || p.MidDawn <= careDay(p.PlantedMinute) ||
				p.MatureDawn <= p.MidDawn || p.MatureDawn > careDay(math.MaxInt32) {
				return fmt.Errorf("%w: mốc sinh trưởng tại %v", bad, o.Foot)
			}
		} else if p.MidMinute <= 0 || p.MatureMinute <= p.MidMinute || p.MatureMinute > math.MaxInt32 ||
			p.MatureMinute <= p.PlantedMinute || p.MidDawn < 0 || p.MatureDawn <= p.MidDawn ||
			int64(p.MatureMinute)-int64(s.Minutes) > int64(s.TreeGrowMinutes(o.TypeID))+1 {
			return fmt.Errorf("%w: mốc sinh trưởng thời gian thật tại %v", bad, o.Foot)
		}
		// Young/mid-stage trees are removed by their single legal hit, with
		// no output. Mature trees persist damage 0..2, independently of
		// the current axe tier; an upgrade must never invalidate a save.
		if o.ChopDamage < 0 || o.ChopDamage >= ForestryMatureBaseHits ||
			(s.TreeStage(*o) != TreeMature && o.ChopDamage != 0) {
			return fmt.Errorf("%w: sát thương không hợp lệ tại %v", bad, o.Foot)
		}
		if seen == nil {
			seen = make(map[uint64]bool)
		}
		if seen[p.ID] {
			return fmt.Errorf("%w: trùng ID cây %d", bad, p.ID)
		}
		seen[p.ID] = true
	}
	return nil
}

package domain

import (
	"math"
	"reflect"
	"slices"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Optional action-specific receipt. Old M1 responses still marshal exactly
// as before because Result omits this field when nil.
type BuildingResult struct {
	Kind        uint8                 `json:"kind"`
	Ref         *protocol.BuildingRef `json:"ref,omitempty"`
	StockDelta  int                   `json:"stock_delta"`
	CoinDelta   int                   `json:"coin_delta"`
	WoodDelta   int                   `json:"wood_delta"`
	RetiredPath bool                  `json:"retired_path,omitempty"`
}
type TreeResult struct {
	Species    string `json:"species"`
	TreeID     uint64 `json:"tree_id,omitempty"`
	Row        int    `json:"row"`
	Col        int    `json:"col"`
	StockDelta int    `json:"stock_delta"`
	CoinDelta  int    `json:"coin_delta"`
}

func farmBuildContext(s *r.State) bool  { return s != nil && !s.InTown() && !s.InInterior() }
func catalogBuildKind(kind r.Kind) bool { return kind != r.Hive && slices.Contains(r.Buildable, kind) }
func buildingRef(o r.Object) protocol.BuildingRef {
	ref := protocol.BuildingRef{Kind: uint8(o.Kind), Row: o.Foot.Row, Col: o.Foot.Col, SubRow: uint8(o.SubRow), SubCol: uint8(o.SubCol)}
	if o.Pen != nil {
		ref.ObjectID = o.Pen.ID
	}
	if o.Kind == r.Shed {
		ref.ObjectID = o.WarehouseID
	}
	if o.Processing != nil {
		ref.StationID = o.Processing.StationID
	}
	return ref
}
func withinBuildReach(s *r.State, o r.Object) bool {
	if !farmBuildContext(s) || !o.Foot.Valid() || !o.OffsetOK() {
		return false
	}
	d := world.Dist2(s.Player, o.Anchor())
	return !math.IsNaN(d) && d <= 64*64
}
func resolveBuildRef(s *r.State, ref protocol.BuildingRef) (int, r.Object, bool) {
	if !farmBuildContext(s) {
		return -1, r.Object{}, false
	}
	p := r.At(ref.Row, ref.Col)
	if !p.Valid() {
		return -1, r.Object{}, false
	}
	i := s.Index(p)
	if i < 0 || i >= len(s.Objects) {
		return -1, r.Object{}, false
	}
	o := s.Objects[i]
	if o.Kind < 0 || o.Kind >= r.Count || o.Kind.Natural() || o.IsTree() || o.PlantedTree != nil || o.Kind == r.Hive || o.Hive != nil ||
		buildingRef(o) != ref || !withinBuildReach(s, o) {
		return -1, r.Object{}, false
	}
	return i, o, true
}
func applyBuildAcquire(s *r.State, p protocol.BuildAcquirePayload) (Result, error) {
	kind := r.Kind(p.Kind)
	if !farmBuildContext(s) || !catalogBuildKind(kind) {
		return Result{}, ErrInvalidAction
	}
	before := s.Stock[kind]
	if before < 0 || before >= math.MaxInt32 {
		return Result{}, ErrInvalidAction
	}
	if kind == r.Lamp && s.Harvest < 3 {
		return Result{}, ErrInvalidAction
	}
	cost := s.BuildCost(kind, p.Craft)
	if cost <= 0 || p.Craft && s.Wood < cost || !p.Craft && s.Coins < cost {
		return Result{}, ErrInvalidAction
	}
	coins, wood, objects := s.Coins, s.Wood, len(s.Objects)
	// Domain returns translated copy; never treat it as success authority.
	s.Acquire(kind, p.Craft)
	coinDelta, woodDelta := s.Coins-coins, s.Wood-wood
	wantCoins, wantWood := -cost, 0
	if p.Craft {
		wantCoins, wantWood = 0, -cost
	}
	if s.Stock[kind] != before+1 || coinDelta != wantCoins || woodDelta != wantWood || len(s.Objects) != objects {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Building: &BuildingResult{Kind: p.Kind, StockDelta: 1, CoinDelta: coinDelta, WoodDelta: woodDelta}}, nil
}

// Match the offline confirmation when a spatial edit changes an existing
// pen's usable capacity. The preview is derived from current world topology;
// a true confirmation never bypasses Place's route/collision/payload checks.
func hasCustomPen(s *r.State) bool {
	for _, o := range s.Objects {
		if o.IsCustomPen() {
			return true
		}
	}
	return false
}
func penCapacityReduced(change r.PenLayoutChange) bool {
	for _, after := range change.After {
		for _, before := range change.Before {
			same := before.Ref.Kind == after.Ref.Kind && before.Ref.Foot == after.Ref.Foot
			if before.Ref.ID != 0 || after.Ref.ID != 0 {
				same = before.Ref.ID != 0 && before.Ref.ID == after.Ref.ID
			}
			if same && after.Capacity < before.Capacity {
				return true
			}
		}
	}
	return false
}
func confirmPenPlacement(s *r.State, o r.Object, moving int, confirmed bool) bool {
	if !hasCustomPen(s) {
		return true
	}
	preview := s.PreviewPenPlacement(o, moving)
	return preview.Reason == "" && (!penCapacityReduced(preview) || confirmed)
}

func applyBuildPlace(s *r.State, p protocol.BuildPlacePayload) (Result, error) {
	kind := r.Kind(p.Kind)
	if !farmBuildContext(s) || !catalogBuildKind(kind) || p.CustomPen && !kind.Pen() {
		return Result{}, ErrInvalidAction
	}
	o := r.Object{Kind: kind, Foot: r.At(p.Row, p.Col), SubRow: int(p.SubRow), SubCol: int(p.SubCol)}
	if p.CustomPen {
		custom, ok := s.NewCustomPenObject(kind, o.Foot)
		if !ok {
			return Result{}, ErrInvalidAction
		}
		custom.SubRow, custom.SubCol = o.SubRow, o.SubCol
		o = custom
	}
	if !withinBuildReach(s, o) || s.Stock[kind] <= 0 || !confirmPenPlacement(s, o, -1, p.ConfirmReducedCapacity) {
		return Result{}, ErrInvalidAction
	}
	stock, count, coins, wood := s.Stock[kind], len(s.Objects), s.Coins, s.Wood
	if reason := s.Place(o, -1, true); reason != "" {
		return Result{}, ErrInvalidAction
	}
	if len(s.Objects) != count+1 || s.Stock[kind] != stock-1 || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	placed := s.Objects[count]
	if placed.Kind != o.Kind || placed.Foot != o.Foot || placed.SubRow != o.SubRow || placed.SubCol != o.SubCol {
		return Result{}, ErrInvalidAction
	}
	ref := buildingRef(placed)
	return Result{Affected: 1, Building: &BuildingResult{Kind: p.Kind, Ref: &ref, StockDelta: -1}}, nil
}
func applyBuildMove(s *r.State, p protocol.BuildMovePayload) (Result, error) {
	i, old, ok := resolveBuildRef(s, p.From)
	if !ok || old.Kind == r.Path {
		return Result{}, ErrInvalidAction
	}
	next := old
	next.Foot = r.At(p.To.Row, p.To.Col)
	next.SubRow, next.SubCol = int(p.To.SubRow), int(p.To.SubCol)
	if !withinBuildReach(s, next) || next.Foot == old.Foot && next.SubRow == old.SubRow && next.SubCol == old.SubCol {
		return Result{}, ErrInvalidAction
	}
	if !confirmPenPlacement(s, next, i, p.ConfirmReducedCapacity) {
		return Result{}, ErrInvalidAction
	}
	stock, coins, wood, count := s.Stock, s.Coins, s.Wood, len(s.Objects)
	if reason := s.Place(next, i, true); reason != "" {
		return Result{}, ErrInvalidAction
	}
	if len(s.Objects) != count || s.Stock != stock || s.Coins != coins || s.Wood != wood || !reflect.DeepEqual(s.Objects[i], next) {
		return Result{}, ErrInvalidAction
	}
	ref := buildingRef(s.Objects[i])
	return Result{Affected: 1, Building: &BuildingResult{Kind: p.From.Kind, Ref: &ref}}, nil
}
func applyBuildReclaim(s *r.State, p protocol.BuildReclaimPayload) (Result, error) {
	_, old, ok := resolveBuildRef(s, p.Target)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	path := old.Kind == r.Path
	if (path || old.Kind.Interactive()) && !p.Confirm {
		return Result{}, ErrInvalidAction
	}
	if !p.Confirm && !path && !old.Kind.Interactive() && hasCustomPen(s) {
		preview := s.PreviewPenReclaim(old.Foot)
		if preview.Reason != "" || penCapacityReduced(preview) {
			return Result{}, ErrInvalidAction
		}
	}
	stock, count, coins, wood := s.Stock[old.Kind], len(s.Objects), s.Coins, s.Wood
	if !path && (stock < 0 || stock >= math.MaxInt32) {
		return Result{}, ErrInvalidAction
	}
	delta := 1
	if path {
		delta = 0
	}
	if old.Kind.Interactive() {
		q, status := s.PreviewBuildingReturn(old.Foot)
		if status != r.BuildingReturnReady || q.Kind() != old.Kind || s.CommitBuildingReturn(q) != r.BuildingReturnDone {
			return Result{}, ErrInvalidAction
		}
	} else {
		status := s.ReclaimBuilt(old.Foot, p.Confirm)
		if path && status != r.ReclaimRetiredPath || !path && status != r.ReclaimReturned {
			return Result{}, ErrInvalidAction
		}
	}
	if len(s.Objects) != count-1 || s.Stock[old.Kind] != stock+delta || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Building: &BuildingResult{Kind: p.Target.Kind, Ref: &p.Target, StockDelta: delta, RetiredPath: path}}, nil
}

func treeReach(s *r.State, p r.Cell) bool {
	_, _, ok := fieldAim(s, protocol.TilePayload{Row: p.Row, Col: p.Col}, 64)
	return ok
}
func commitTree(s *r.State, req r.TreeActionRequest) (Result, error) {
	t, err := s.BeginTreeAction(req)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	out, err := s.CommitTreeAction(t)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	q := out.Quote
	if !q.Ready || s.TreeStock(q.Species.ID) != q.StockAfter || s.Coins != q.CoinsAfter {
		return Result{}, ErrInvalidAction
	}
	switch req.Action {
	case r.TreeBuy:
		if q.StockAfter-q.StockBefore != req.Quantity || q.CoinsBefore-q.CoinsAfter != q.Total {
			return Result{}, ErrInvalidAction
		}
	case r.TreePlace, r.TreeMove:
		actual, ok := s.TreeView(out.Tree.ID)
		if !ok || actual.Cell != req.ToCell || actual.Species != q.Species.ID || req.Action == r.TreeMove && actual.ID != req.TreeID {
			return Result{}, ErrInvalidAction
		}
	case r.TreeReturn:
		if _, ok := s.TreeView(req.TreeID); ok || q.StockAfter-q.StockBefore != 1 {
			return Result{}, ErrInvalidAction
		}
	default:
		return Result{}, ErrInvalidAction
	}
	res := TreeResult{Species: q.Species.ID, TreeID: out.Tree.ID, Row: out.Tree.Cell.Row, Col: out.Tree.Cell.Col, StockDelta: q.StockAfter - q.StockBefore, CoinDelta: q.CoinsAfter - q.CoinsBefore}
	affected := 1
	if req.Action == r.TreeBuy {
		affected = req.Quantity
	}
	return Result{Affected: affected, Tree: &res}, nil
}
func applyTreeBuy(s *r.State, p protocol.TreeBuyPayload) (Result, error) {
	// Begin/Commit verifies actual Liên seed-house service and current stock,
	// owned funds and portable limits. No remote farm purchase.
	if s == nil || !r.IsPlantableTreeSpecies(p.Species) {
		return Result{}, ErrInvalidAction
	}
	return commitTree(s, r.TreeActionRequest{Action: r.TreeBuy, Species: p.Species, Quantity: p.Quantity})
}
func applyTreePlace(s *r.State, p protocol.TreePlacePayload) (Result, error) {
	cell := r.At(p.Row, p.Col)
	if !treeReach(s, cell) || !r.IsPlantableTreeSpecies(p.Species) {
		return Result{}, ErrInvalidAction
	}
	return commitTree(s, r.TreeActionRequest{Action: r.TreePlace, Species: p.Species, ToCell: cell})
}
func applyTreeMove(s *r.State, p protocol.TreeMovePayload) (Result, error) {
	from, to := r.At(p.From.Row, p.From.Col), r.At(p.To.Row, p.To.Col)
	if !treeReach(s, from) || !treeReach(s, to) {
		return Result{}, ErrInvalidAction
	}
	return commitTree(s, r.TreeActionRequest{Action: r.TreeMove, TreeID: p.TreeID, FromCell: from, ToCell: to})
}
func applyTreeReturn(s *r.State, p protocol.TreeReturnPayload) (Result, error) {
	cell := r.At(p.Row, p.Col)
	if !treeReach(s, cell) {
		return Result{}, ErrInvalidAction
	}
	return commitTree(s, r.TreeActionRequest{Action: r.TreeReturn, TreeID: p.TreeID, FromCell: cell})
}

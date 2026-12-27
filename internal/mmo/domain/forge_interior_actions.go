package domain

import (
	"errors"
	"maps"
	"reflect"
	"slices"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type ForgeMutationResult struct {
	Tool      string `json:"tool"`
	Tier      uint8  `json:"tier"`
	CoinDelta int    `json:"coin_delta"`
	WoodDelta int    `json:"wood_delta"`
	OreDelta  int    `json:"ore_delta"`
}
type FurnitureMutationResult struct {
	Decor      string                 `json:"decor"`
	Placement  *protocol.FurnitureRef `json:"placement,omitempty"`
	CoinDelta  int                    `json:"coin_delta"`
	StockDelta int                    `json:"stock_delta"`
}
type KitchenMutationResult struct {
	StationID string               `json:"station_id"`
	Job       *ServiceJobResult    `json:"job"`
	Bag       []InventoryItemDelta `json:"bag"`
}

func applyForgeUpgrade(s *r.State, p protocol.ForgeUpgradePayload) (Result, error) {
	if s == nil || !s.UnitEconomyActive() || !s.InTown() || s.InInterior() || !s.AtForge() {
		return Result{}, ErrInvalidAction
	}
	tool := r.UpgradeToolID(p.Tool)
	if tool != r.UpgradeAxe && tool != r.UpgradeHoe {
		return Result{}, ErrInvalidAction
	}
	progress := s.ToolUpgrades
	coins, wood, ore, seq := s.Coins, s.Wood, s.BagQty(r.OreItem), s.Economy.TransactionSeq
	t, err := s.PreviewForgeUpgrade(tool)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	q := t.Offer()
	ev, err := s.CommitForgeUpgrade(t)
	if err != nil || q.Tool != tool || q.Tier != 1 || s.ToolUpgrades.Tier(tool) != q.Tier || s.Coins-coins != -q.Price.Coins || s.Wood-wood != -q.Price.Wood || s.BagQty(r.OreItem)-ore != -q.Price.Ore ||
		ev.Sequence != seq+1 || s.Economy.TransactionSeq != seq+1 || ev.Transaction.EventKind != r.EventUpgrade || ev.Transaction.CoinDelta != -q.Price.Coins || ev.Transaction.WoodDelta != -q.Price.Wood ||
		!reflect.DeepEqual(ev.Transaction.Inputs, []r.ItemAmount{{Item: r.OreItem, Quantity: q.Price.Ore}}) || len(ev.Transaction.Outputs) != 0 {
		return Result{}, ErrInvalidAction
	}
	if tool == r.UpgradeAxe && s.ToolUpgrades.Hoe != progress.Hoe || tool == r.UpgradeHoe && s.ToolUpgrades.Axe != progress.Axe {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Forge: &ForgeMutationResult{Tool: p.Tool, Tier: q.Tier, CoinDelta: s.Coins - coins, WoodDelta: s.Wood - wood, OreDelta: s.BagQty(r.OreItem) - ore}}, nil
}

func interiorContext(s *r.State) bool {
	return s != nil && s.UnitEconomyActive() && s.InInterior() && !s.InTown() && r.ActiveInteriorRoom() != nil
}
func furnitureRef(o r.InteriorPlacement) protocol.FurnitureRef {
	return protocol.FurnitureRef{PlacementID: o.ID, Decor: o.Decor, X: o.X, Y: o.Y}
}
func exactFurniture(s *r.State, ref protocol.FurnitureRef) bool {
	if !interiorContext(s) || ref.PlacementID == 0 {
		return false
	}
	for _, o := range s.InteriorPlacements() {
		if furnitureRef(o) == ref {
			return true
		}
	}
	return false
}
func applyFurnitureBuy(s *r.State, p protocol.FurnitureBuyPayload) (Result, error) {
	return commitFurniture(s, r.InteriorRequest{Operation: r.InteriorBuy, Decor: p.Decor})
}
func applyFurniturePlace(s *r.State, p protocol.FurniturePlacePayload) (Result, error) {
	return commitFurniture(s, r.InteriorRequest{Operation: r.InteriorPlace, Decor: p.Decor, X: p.X, Y: p.Y})
}
func applyFurnitureMove(s *r.State, p protocol.FurnitureMovePayload) (Result, error) {
	if !exactFurniture(s, p.Target) {
		return Result{}, ErrInvalidAction
	}
	return commitFurniture(s, r.InteriorRequest{Operation: r.InteriorMove, PlacementID: p.Target.PlacementID, X: p.To.X, Y: p.To.Y})
}
func applyFurnitureReclaim(s *r.State, p protocol.FurnitureReclaimPayload) (Result, error) {
	if !p.Confirm || !exactFurniture(s, p.Target) {
		return Result{}, ErrInvalidAction
	}
	return commitFurniture(s, r.InteriorRequest{Operation: r.InteriorReclaim, PlacementID: p.Target.PlacementID})
}
func commitFurniture(s *r.State, req r.InteriorRequest) (Result, error) {
	// Offline furniture mode deliberately edits the full room. Require an
	// actual persisted interior visit: no client scene flag, player position or
	// portal mutation. PreviewInterior checks exact registry, bounds, overlap,
	// doorway clearance and reachable paths for the entire staged room.
	if !interiorContext(s) {
		return Result{}, ErrInvalidAction
	}
	coins, wood, seq, nextID := s.Coins, s.Wood, s.Economy.TransactionSeq, s.Interior.NextPlacementID
	before := s.InteriorPlacements()
	walletStock := maps.Clone(s.Interior.Stock)
	bag := maps.Clone(s.Economy.Bag)
	player, inside := s.Player, s.InteriorPosition()
	t, err := s.PreviewInterior(req)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	q := t.Quote()
	ev, err := s.CommitInterior(t)
	if err != nil || s.Coins != coins-q.Price || s.Wood != wood || !maps.Equal(s.Economy.Bag, bag) || ev.Sequence != seq+1 || s.Economy.TransactionSeq != seq+1 ||
		s.Player != player || s.InteriorPosition() != inside || !s.InInterior() {
		return Result{}, ErrInvalidAction
	}
	decor := req.Decor
	if decor == "" {
		decor = q.Placement.Decor
	}
	out := FurnitureMutationResult{Decor: decor, CoinDelta: s.Coins - coins, StockDelta: q.StockAfter - q.StockBefore}
	walletStock[decor] = q.StockAfter
	if !maps.Equal(s.Interior.Stock, walletStock) || s.InteriorStock(decor) != q.StockAfter {
		return Result{}, ErrInvalidAction
	}
	after := s.InteriorPlacements()
	switch req.Operation {
	case r.InteriorBuy:
		if q.Price <= 0 || out.StockDelta != 1 || s.Interior.NextPlacementID != nextID || !slices.Equal(before, after) || ev.Transaction.CoinDelta != -q.Price {
			return Result{}, ErrInvalidAction
		}
	case r.InteriorPlace:
		if out.StockDelta != -1 || q.Price != 0 || q.Placement.ID != nextID+1 || s.Interior.NextPlacementID != q.Placement.ID || len(after) != len(before)+1 || !slices.Equal(after[:len(before)], before) || after[len(before)] != q.Placement || q.Placement.X != req.X || q.Placement.Y != req.Y {
			return Result{}, ErrInvalidAction
		}
		ref := furnitureRef(q.Placement)
		out.Placement = &ref
	case r.InteriorMove:
		want := slices.Clone(before)
		i := slices.IndexFunc(want, func(o r.InteriorPlacement) bool { return o.ID == req.PlacementID })
		if i < 0 {
			return Result{}, ErrInvalidAction
		}
		want[i].X, want[i].Y = req.X, req.Y
		if q.Placement != want[i] || !slices.Equal(want, after) || out.StockDelta != 0 || q.Price != 0 || s.Interior.NextPlacementID != nextID {
			return Result{}, ErrInvalidAction
		}
		ref := furnitureRef(q.Placement)
		out.Placement = &ref
	case r.InteriorReclaim:
		i := slices.IndexFunc(before, func(o r.InteriorPlacement) bool { return o.ID == req.PlacementID })
		if i < 0 || before[i] != q.Placement || out.StockDelta != 1 || q.Price != 0 || s.Interior.NextPlacementID != nextID {
			return Result{}, ErrInvalidAction
		}
		want := slices.Delete(slices.Clone(before), i, i+1)
		if !slices.Equal(want, after) {
			return Result{}, ErrInvalidAction
		}
		ref := furnitureRef(q.Placement)
		out.Placement = &ref
	default:
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Furniture: &out}, nil
}

func applyKitchenStart(s *r.State, p protocol.KitchenStartPayload) (Result, error) {
	if s == nil || !s.UnitEconomyActive() || !s.InTown() || s.InInterior() || !s.AtKitchen() {
		return Result{}, ErrInvalidAction
	}
	id := r.CookingID(p.RecipeID)
	recipe, ok := r.CookingCandidateByID(id)
	if !ok || len(p.Choices) != len(recipe.Ingredients) || p.Batches < 1 || p.Batches > recipe.MaxBatch {
		return Result{}, ErrInvalidAction
	}
	if _, ok = r.KitchenProduct(id); !ok {
		return Result{}, ErrInvalidAction
	}
	choices := make([]r.FarmItem, len(p.Choices))
	for i, v := range p.Choices {
		choices[i] = r.FarmItem(v)
	}
	beforeJobs := s.KitchenJobs()
	ticket, err := s.PreviewKitchenStart(id, choices, p.Batches)
	if err != nil {
		if errors.Is(err, r.ErrEconomyCapacity) {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	job := ticket.Job()
	before := bagBefore(s, job.Inputs)
	coins, wood, seq := s.Coins, s.Wood, s.Economy.TransactionSeq
	ev, err := s.CommitKitchen(ticket)
	if err != nil || ev.Sequence != seq+1 || s.Economy.TransactionSeq != seq+1 || ev.Transaction.EventKind != r.EventEscrow || !reflect.DeepEqual(ev.Transaction.Inputs, job.Inputs) || len(ev.Transaction.Outputs) != 0 || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	jobs := s.KitchenJobs()
	if len(jobs) != len(beforeJobs)+1 || !slices.EqualFunc(jobs[:len(beforeJobs)], beforeJobs, func(a, b r.ProcessingJob) bool { return reflect.DeepEqual(a, b) }) || !reflect.DeepEqual(jobs[len(beforeJobs)], job) ||
		job.ID == 0 || job.Batch != p.Batches || job.RecipeID != p.RecipeID || job.ReadyMinute <= s.Minutes || s.Economy.Kitchen == nil || s.Economy.Kitchen.StationID != r.KitchenStationID {
		return Result{}, ErrInvalidAction
	}
	deltas, ok := verifiedBagDeltas(s, before, job.Inputs, -1)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: p.Batches, Kitchen: &KitchenMutationResult{StationID: r.KitchenStationID, Job: stationJobResult(job, true), Bag: deltas}}, nil
}
func applyKitchenCollect(s *r.State, p protocol.KitchenCollectPayload) (Result, error) {
	if s == nil || !s.UnitEconomyActive() || !s.InTown() || s.InInterior() || !s.AtKitchen() || p.JobID == 0 {
		return Result{}, ErrInvalidAction
	}
	jobs := s.KitchenJobs()
	i := slices.IndexFunc(jobs, func(j r.ProcessingJob) bool { return j.ID == p.JobID })
	if i < 0 || jobs[i].Phase(s.Minutes) != r.ProcessingReady {
		return Result{}, ErrInvalidAction
	}
	job := jobs[i]
	before := bagBefore(s, job.Outputs)
	coins, wood, seq := s.Coins, s.Wood, s.Economy.TransactionSeq
	t, err := s.PreviewKitchenCollect(p.JobID)
	if err != nil {
		if errors.Is(err, r.ErrEconomyCapacity) {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	ev, err := s.CommitKitchen(t)
	if err != nil || ev.Sequence != seq+1 || s.Economy.TransactionSeq != seq+1 || ev.Transaction.EventKind != r.EventItemProcessed || !reflect.DeepEqual(ev.Transaction.Outputs, job.Outputs) ||
		len(ev.Transaction.Inputs) != 0 || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	want := slices.Delete(slices.Clone(jobs), i, i+1)
	after := s.KitchenJobs()
	if !slices.EqualFunc(want, after, func(a, b r.ProcessingJob) bool { return reflect.DeepEqual(a, b) }) {
		return Result{}, ErrInvalidAction
	}
	deltas, ok := verifiedBagDeltas(s, before, job.Outputs, 1)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	res := Result{Affected: job.Batch, Kitchen: &KitchenMutationResult{StationID: r.KitchenStationID, Job: stationJobResult(job, false), Bag: deltas}}
	for _, line := range job.Outputs {
		res.Quantity += line.Quantity
	}
	if len(job.Outputs) == 1 {
		id := int(job.Outputs[0].Item)
		res.ItemID = &id
	}
	return res, nil
}

package domain

import (
	"errors"
	"reflect"
	"slices"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// Optional service-specific receipt. Bag deltas are actual committed V12
// amounts; a station job's pending outputs are separate from bag inventory.
type ServiceResult struct {
	Ref           *protocol.BuildingRef `json:"ref,omitempty"`
	Bag           []InventoryItemDelta  `json:"bag,omitempty"`
	Reserve       *int                  `json:"reserve,omitempty"`
	ReserveDelta  int                   `json:"reserve_delta,omitempty"`
	Auto          *bool                 `json:"auto,omitempty"`
	Job           *ServiceJobResult     `json:"job,omitempty"`
	CoinDelta     int                   `json:"coin_delta,omitempty"`
	Level         *int                  `json:"level,omitempty"`
	Water         *int                  `json:"water,omitempty"`
	WaterCapacity *int                  `json:"water_capacity,omitempty"`
}
type ServiceJobResult struct {
	ID             uint64       `json:"id"`
	RecipeID       string       `json:"recipe_id"`
	Batches        int          `json:"batches"`
	StartMinute    int          `json:"start_minute"`
	ReadyMinute    int          `json:"ready_minute"`
	PendingOutputs []ResultItem `json:"pending_outputs,omitempty"`
}

func exactService(s *r.State, ref protocol.BuildingRef, kinds ...r.Kind) (int, r.Object, bool) {
	if !farmInventoryContext(s) || !slices.Contains(kinds, r.Kind(ref.Kind)) {
		return -1, r.Object{}, false
	}
	i, o, ok := resolveBuildRef(s, ref)
	if !ok || !s.FarmServiceAtDoor(i) {
		return -1, r.Object{}, false
	}
	return i, o, true
}
func applySiloDeposit(s *r.State, p protocol.SiloTransferPayload) (Result, error) {
	return applySiloTransfer(s, p.Target, r.SiloDeposit, p.Quantity)
}
func applySiloWithdraw(s *r.State, p protocol.SiloTransferPayload) (Result, error) {
	return applySiloTransfer(s, p.Target, r.SiloWithdraw, p.Quantity)
}
func applySiloToggle(s *r.State, p protocol.SiloTogglePayload) (Result, error) {
	return applySiloTransfer(s, p.Target, r.SiloToggleAuto, 0)
}
func applySiloTransfer(s *r.State, ref protocol.BuildingRef, action r.SiloAction, n int) (Result, error) {
	i, _, ok := exactService(s, ref, r.Silo)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	q := s.QuoteSiloAction(i, action, n)
	if !q.Enabled {
		if action == r.SiloWithdraw && q.Reason == r.SiloActionBag {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	bag, reserve, auto, coins, wood := s.BagQty(r.RationItem), s.Silo.Rations, s.Silo.Auto, s.Coins, s.Wood
	ticket, err := s.BeginSiloAction(i, action, n)
	if err != nil {
		return Result{}, ErrInvalidAction
	}
	out, err := s.CommitSiloAction(ticket)
	if err != nil || out.Quantity != n || s.Coins != coins || s.Wood != wood || s.Silo == nil {
		return Result{}, ErrInvalidAction
	}
	bagDelta, reserveDelta := s.BagQty(r.RationItem)-bag, s.Silo.Rations-reserve
	want := n
	if action == r.SiloDeposit {
		want = -n
	}
	if bagDelta != want || reserveDelta != -want || action == r.SiloToggleAuto && s.Silo.Auto == auto || action != r.SiloToggleAuto && s.Silo.Auto != auto {
		return Result{}, ErrInvalidAction
	}
	nowReserve, nowAuto := s.Silo.Rations, s.Silo.Auto
	result := Result{Affected: 1, Quantity: n, Service: &ServiceResult{Ref: &ref, Reserve: &nowReserve, ReserveDelta: reserveDelta, Auto: &nowAuto}}
	if n > 0 {
		id := int(r.RationItem)
		result.ItemID = &id
		result.Service.Bag = []InventoryItemDelta{{ItemID: id, Delta: bagDelta}}
	}
	return result, nil
}

func applyGreenhouseSeed(s *r.State, p protocol.GreenhouseSeedPayload) (Result, error) {
	i, o, ok := exactService(s, p.Target, r.Glass)
	c := r.Crop(p.CropID)
	if !ok || !c.Valid() {
		return Result{}, ErrInvalidAction
	}
	plan := s.PlanGreenhouseSeed(i, c)
	if plan.Status == r.FarmBatchNoSpace {
		return Result{}, ErrBagFull
	}
	if plan.Status != r.FarmBatchReady || plan.Input != r.ProduceItem(c) || plan.Output != r.SeedItem(c) || plan.Need <= 0 || plan.Give <= 0 {
		return Result{}, ErrInvalidAction
	}
	beforeIn, beforeOut, coins, wood := s.BagQty(plan.Input), s.BagQty(plan.Output), s.Coins, s.Wood
	if !s.ExtractGreenhouseSeed(i, c) || s.BagQty(plan.Input) != beforeIn-plan.Need || s.BagQty(plan.Output) != beforeOut+plan.Give || s.Coins != coins || s.Wood != wood || s.Objects[i].Stored != o.Stored || s.Objects[i].Work != o.Work {
		return Result{}, ErrInvalidAction
	}
	id := int(plan.Output)
	return Result{Affected: 1, ItemID: &id, Quantity: plan.Give, Service: &ServiceResult{Ref: &p.Target, Bag: []InventoryItemDelta{{ItemID: int(plan.Input), Delta: -plan.Need}, {ItemID: id, Delta: plan.Give}}}}, nil
}
func bagBefore(s *r.State, lines []r.ItemAmount) map[r.FarmItem]int {
	out := make(map[r.FarmItem]int, len(lines))
	for _, line := range lines {
		out[line.Item] = s.BagQty(line.Item)
	}
	return out
}
func verifiedBagDeltas(s *r.State, before map[r.FarmItem]int, lines []r.ItemAmount, sign int) ([]InventoryItemDelta, bool) {
	if len(lines) == 0 {
		return nil, false
	}
	out := make([]InventoryItemDelta, 0, len(lines))
	for _, line := range lines {
		delta := s.BagQty(line.Item) - before[line.Item]
		if line.Quantity <= 0 || delta != sign*line.Quantity {
			return nil, false
		}
		out = append(out, InventoryItemDelta{ItemID: int(line.Item), Delta: delta})
	}
	return out, true
}
func stationJobResult(j r.ProcessingJob, pending bool) *ServiceJobResult {
	out := &ServiceJobResult{ID: j.ID, RecipeID: j.RecipeID, Batches: j.Batch, StartMinute: j.StartMinute, ReadyMinute: j.ReadyMinute}
	if pending {
		for _, line := range j.Outputs {
			out.PendingOutputs = append(out.PendingOutputs, ResultItem{ItemID: int(line.Item), Quantity: line.Quantity})
		}
	}
	return out
}

func applyStationStart(s *r.State, p protocol.StationStartPayload) (Result, error) {
	i, _, ok := exactService(s, p.Target, r.Mill, r.Windmill)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	c := r.Crop(p.CropID)
	recipe, ok := s.TimedRecipe(int(p.RecipeKind), c)
	if !ok || p.Batches < 1 || p.Batches > recipe.MaxBatch {
		return Result{}, ErrInvalidAction
	}
	beforeJobs := s.ProcessingJobs(i)
	ticket, err := s.PreviewStationStart(i, int(p.RecipeKind), c, p.Batches)
	if err != nil {
		if errors.Is(err, r.ErrEconomyCapacity) {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	job := ticket.Job()
	before := bagBefore(s, job.Inputs)
	coins, wood := s.Coins, s.Wood
	event, err := s.CommitStationStart(i, ticket)
	if err != nil || event.Transaction.EventKind != r.EventEscrow || !reflect.DeepEqual(event.Transaction.Inputs, job.Inputs) || len(event.Transaction.Outputs) != 0 || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	afterJobs := s.ProcessingJobs(i)
	if len(afterJobs) != len(beforeJobs)+1 || !slices.EqualFunc(afterJobs[:len(beforeJobs)], beforeJobs, func(a, b r.ProcessingJob) bool { return reflect.DeepEqual(a, b) }) || !reflect.DeepEqual(afterJobs[len(beforeJobs)], job) || job.Batch != p.Batches || job.RecipeID != recipe.ID || job.ReadyMinute <= s.Minutes {
		return Result{}, ErrInvalidAction
	}
	deltas, ok := verifiedBagDeltas(s, before, job.Inputs, -1)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	ref := buildingRef(s.Objects[i])
	if ref.StationID == "" || p.Target.StationID != "" && ref.StationID != p.Target.StationID {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: p.Batches, Service: &ServiceResult{Ref: &ref, Bag: deltas, Job: stationJobResult(job, true)}}, nil
}

func applyStationCollect(s *r.State, p protocol.StationCollectPayload) (Result, error) {
	i, _, ok := exactService(s, p.Target, r.Mill, r.Windmill)
	if !ok || p.Target.StationID == "" || p.JobID == 0 {
		return Result{}, ErrInvalidAction
	}
	jobs := s.ProcessingJobs(i)
	j := -1
	for k, v := range jobs {
		if v.ID == p.JobID {
			j = k
			break
		}
	}
	if j < 0 || jobs[j].Phase(s.Minutes) != r.ProcessingReady {
		return Result{}, ErrInvalidAction
	}
	job := jobs[j]
	before := bagBefore(s, job.Outputs)
	coins, wood := s.Coins, s.Wood
	ticket, err := s.PreviewStationCollect(i, p.JobID)
	if err != nil {
		if errors.Is(err, r.ErrEconomyCapacity) {
			return Result{}, ErrBagFull
		}
		return Result{}, ErrInvalidAction
	}
	event, err := s.CommitStationCollect(i, ticket)
	if err != nil || event.Transaction.EventKind != r.EventItemProcessed || !reflect.DeepEqual(event.Transaction.Outputs, job.Outputs) || len(event.Transaction.Inputs) != 0 || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	after := s.ProcessingJobs(i)
	expected := append(append([]r.ProcessingJob(nil), jobs[:j]...), jobs[j+1:]...)
	if !slices.EqualFunc(after, expected, func(a, b r.ProcessingJob) bool { return reflect.DeepEqual(a, b) }) || buildingRef(s.Objects[i]) != p.Target {
		return Result{}, ErrInvalidAction
	}
	deltas, ok := verifiedBagDeltas(s, before, job.Outputs, 1)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	out := Result{Affected: 1, Service: &ServiceResult{Ref: &p.Target, Bag: deltas, Job: stationJobResult(job, false)}}
	if len(job.Outputs) == 1 {
		id := int(job.Outputs[0].Item)
		out.ItemID = &id
		out.Quantity = job.Outputs[0].Quantity
	}
	return out, nil
}

func applyWateringUpgrade(s *r.State, _ protocol.WateringUpgradePayload) (Result, error) {
	if !farmInventoryContext(s) || s.Level < 0 || s.Level >= 4 {
		return Result{}, ErrInvalidAction
	}
	level, coins, wood := s.Level, s.Coins, s.Wood
	price := s.CoinScale(25)
	if coins < price {
		return Result{}, ErrInvalidAction
	}
	s.Upgrade()
	if s.Level != level+1 || s.Coins != coins-price || s.Wood != wood || s.Can != s.Capacity() {
		return Result{}, ErrInvalidAction
	}
	newLevel, water, capacity := s.Level, s.Can, s.Capacity()
	return Result{Affected: 1, Service: &ServiceResult{CoinDelta: -price, Level: &newLevel, Water: &water, WaterCapacity: &capacity}}, nil
}

package river

import (
	"errors"
	"fmt"
	"reflect"
)

const ProcessingQueueCapacity = 2
const TimedProcessingStationKind = "timed_processing"

var (
	ErrProcessingRecipe   = errors.New("invalid timed recipe or batch")
	ErrProcessingFull     = errors.New("processing queue full")
	ErrProcessingStale    = errors.New("processing preview expired")
	ErrProcessingNotReady = errors.New("processing output not ready")
)

// ProcessingQueue belongs to exactly one stable station. StationID is the
// integration owner's durable identity; the queue never uses a slice index.
// Inputs are consumed at start; outputs are held in immutable job snapshots.
type ProcessingQueue struct {
	StationID       string
	RealtimeRebased bool `json:"realtimeRebased,omitempty"`
	UnitEconomy     bool `json:"unitEconomy,omitempty"`
	NextID          uint64
	Jobs            []ProcessingJob
}
type ProcessingJob struct {
	ID                       uint64
	RecipeID                 string
	Batch                    int
	Inputs, Outputs          []ItemAmount
	StartMinute, ReadyMinute int
}
type ProcessingPhase uint8

const (
	ProcessingWaiting ProcessingPhase = iota
	ProcessingWorking
	ProcessingReady
)

func (j ProcessingJob) Phase(now int) ProcessingPhase {
	if now >= j.ReadyMinute {
		return ProcessingReady
	}
	if now < j.StartMinute {
		return ProcessingWaiting
	}
	return ProcessingWorking
}
func cloneProcessingJob(j ProcessingJob) ProcessingJob {
	j.Inputs = append([]ItemAmount(nil), j.Inputs...)
	j.Outputs = append([]ItemAmount(nil), j.Outputs...)
	return j
}
func cloneProcessingQueue(q *ProcessingQueue) ProcessingQueue {
	v := *q
	v.Jobs = make([]ProcessingJob, len(q.Jobs))
	for i, j := range q.Jobs {
		v.Jobs[i] = cloneProcessingJob(j)
	}
	return v
}
func (q *ProcessingQueue) Snapshot() []ProcessingJob {
	if q == nil {
		return nil
	}
	return cloneProcessingQueue(q).Jobs
}
func (q *ProcessingQueue) Valid(states ...*State) bool {
	s := recipeUnitState(states)
	if q == nil || q.UnitEconomy != (s != nil && s.UnitEconomyActive()) {
		return false
	}
	if len(q.StationID) == 0 || len(q.StationID) > 64 || len(q.Jobs) > ProcessingQueueCapacity {
		return false
	}
	var prior uint64
	prevReady := -1
	minStart := 0
	if q.RealtimeRebased {
		minStart = -Day
		prevReady = -Day
	}
	for _, j := range q.Jobs {
		if j.ID == 0 || j.ID <= prior || j.ID > q.NextID || len(j.RecipeID) == 0 || len(j.RecipeID) > 64 || j.Batch < 1 || j.Batch > MaxFarmBatchSize || j.StartMinute < minStart || j.ReadyMinute <= j.StartMinute || j.StartMinute < prevReady || !validJobAmounts(j.Inputs, s) || !validJobAmounts(j.Outputs, s) {
			return false
		}
		prior = j.ID
		prevReady = j.ReadyMinute
	}
	return true
}
func validJobAmounts(lines []ItemAmount, states ...*State) bool {
	v, err := recipeAggregateAmounts(recipeUnitState(states), lines)
	return err == nil && len(v) > 0 && reflect.DeepEqual(v, lines)
}
func batchProcessingAmounts(lines []ItemAmount, batch int, states ...*State) ([]ItemAmount, error) {
	s := recipeUnitState(states)
	if len(lines) == 0 {
		return nil, ErrProcessingRecipe
	}
	scaled := make([]ItemAmount, len(lines))
	for i, a := range lines {
		if a.Quantity <= 0 || batch <= 0 || int64(a.Quantity) > int64(BagSlots)*int64(recipeStackLimit(s, a.Item))/int64(batch) {
			return nil, ErrProcessingRecipe
		}
		scaled[i] = ItemAmount{a.Item, a.Quantity * batch}
	}
	return recipeAggregateAmounts(s, scaled)
}

// Start and collect tickets are one-shot through their underlying economy
// ticket. Integration must recheck range, station existence, and unlocks at
// confirm; the domain validates all queue and economy state before mutations.
type ProcessingStartTicket struct {
	queue   *ProcessingQueue
	before  ProcessingQueue
	job     ProcessingJob
	economy *EconomyTicket
}

func (t *ProcessingStartTicket) Job() ProcessingJob {
	if t == nil {
		return ProcessingJob{}
	}
	return cloneProcessingJob(t.job)
}
func (t *ProcessingStartTicket) Cancel() {
	if t != nil {
		t.economy.Cancel()
	}
}
func (q *ProcessingQueue) PreviewStart(s *State, r RecipeDefinition, batch int) (*ProcessingStartTicket, error) {
	for _, parts := range [][]ItemAmount{r.Inputs, r.Outputs} {
		for _, p := range parts {
			if p.Item == HoneyItem {
				return nil, ErrProcessingRecipe
			}
		}
	}
	if q == nil || !q.Valid(s) || s == nil || !q.processingContextOK(s) || s.Minutes < 0 || q.NextID == ^uint64(0) {
		return nil, ErrProcessingStale
	}
	if len(q.Jobs) >= ProcessingQueueCapacity {
		return nil, ErrProcessingFull
	}
	if r.UnitEconomy != s.UnitEconomyActive() || r.StationKind != TimedProcessingStationKind || len(r.ID) == 0 || len(r.ID) > 64 || r.IconKey == "" || r.DurationMinutes <= 0 || r.MaxBatch < 1 || r.MaxBatch > MaxFarmBatchSize || batch < 1 || batch > r.MaxBatch {
		return nil, ErrProcessingRecipe
	}
	const maxInt = int(^uint(0) >> 1)
	start := s.Minutes
	if s.RealtimeRules != nil {
		start++
	} // next complete real minute, never mature early
	if len(q.Jobs) > 0 {
		start = max(start, q.Jobs[len(q.Jobs)-1].ReadyMinute)
	}
	if r.DurationMinutes > (maxInt-start)/batch {
		return nil, ErrProcessingRecipe
	}
	in, err := batchProcessingAmounts(r.Inputs, batch, s)
	if err != nil {
		return nil, err
	}
	out, err := batchProcessingAmounts(r.Outputs, batch, s)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrProcessingRecipe
	}
	slots := 0
	for _, a := range out {
		slots += recipeSlotCount(s, a.Item, a.Quantity)
	}
	if slots > BagSlots {
		return nil, ErrEconomyCapacity
	}
	j := ProcessingJob{ID: q.NextID + 1, RecipeID: r.ID, Batch: batch, Inputs: in, Outputs: out, StartMinute: start, ReadyMinute: start + r.DurationMinutes*batch}
	tx := EconomyTransaction{Inputs: in, EventKind: EventEscrow, SourceID: fmt.Sprintf("process:%s:%d:start", q.StationID, j.ID)}
	ticket, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return nil, err
	}
	return &ProcessingStartTicket{q, cloneProcessingQueue(q), j, ticket}, nil
}
func (q *ProcessingQueue) CommitStart(s *State, t *ProcessingStartTicket) (EconomyEvent, error) {
	if t == nil || t.queue != q || !q.Valid(s) || !reflect.DeepEqual(cloneProcessingQueue(q), t.before) || s == nil || !q.processingContextOK(s) || s.Minutes > t.job.StartMinute {
		return EconomyEvent{}, ErrProcessingStale
	}
	e, err := s.CommitEconomyTransaction(t.economy)
	if err != nil {
		return EconomyEvent{}, err
	}
	q.NextID = t.job.ID
	q.Jobs = append(q.Jobs, cloneProcessingJob(t.job))
	return e, nil
}

type ProcessingCollectTicket struct {
	queue   *ProcessingQueue
	before  ProcessingQueue
	jobID   uint64
	economy *EconomyTicket
}

func (t *ProcessingCollectTicket) Cancel() {
	if t != nil {
		t.economy.Cancel()
	}
}
func (q *ProcessingQueue) PreviewCollect(s *State, jobID uint64) (*ProcessingCollectTicket, error) {
	if q == nil || !q.Valid(s) || s == nil || !q.processingContextOK(s) {
		return nil, ErrProcessingStale
	}
	for _, j := range q.Jobs {
		if j.ID == jobID {
			if j.Phase(s.Minutes) != ProcessingReady {
				return nil, ErrProcessingNotReady
			}
			tx := EconomyTransaction{Outputs: j.Outputs, EventKind: EventItemProcessed, SourceID: fmt.Sprintf("process:%s:%d:collect", q.StationID, j.ID)}
			ticket, err := s.PreviewEconomyTransaction(tx)
			if err != nil {
				return nil, err
			}
			return &ProcessingCollectTicket{q, cloneProcessingQueue(q), j.ID, ticket}, nil
		}
	}
	return nil, ErrProcessingStale
}
func (q *ProcessingQueue) CommitCollect(s *State, t *ProcessingCollectTicket) (EconomyEvent, error) {
	if t == nil || t.queue != q || !q.Valid(s) || s == nil || !q.processingContextOK(s) || !reflect.DeepEqual(cloneProcessingQueue(q), t.before) {
		return EconomyEvent{}, ErrProcessingStale
	}
	for i, j := range q.Jobs {
		if j.ID == t.jobID {
			if j.Phase(s.Minutes) != ProcessingReady {
				return EconomyEvent{}, ErrProcessingNotReady
			}
			e, err := s.CommitEconomyTransaction(t.economy)
			if err != nil {
				return EconomyEvent{}, err
			}
			q.Jobs = append(q.Jobs[:i], q.Jobs[i+1:]...)
			// The job retains its validated input batch count. A completed
			// atomic collect is equivalent to collecting those batches singly.
			s.AwardXP(int64(j.Batch) * XPFor(XPProcess, processingXPCycleMinutes(j)))
			return e, nil
		}
	}
	return EconomyEvent{}, ErrProcessingStale
}

// Only the fixed, reachable town kitchen may use this same queue in town.
// Existing farm station wrappers keep their original reach/identity checks.
func (q *ProcessingQueue) processingContextOK(s *State) bool {
	if s == nil || q == nil {
		return false
	}
	if q.StationID == KitchenStationID {
		return s.AtKitchen()
	}
	return !s.InTown()
}

// processingXPCycleMinutes derives normal duration per recipe batch from the
// catalog. Do not use elapsed/ready-minus-start: migrations and QA clocks can
// shift those timestamps. Unknown historical or test recipes get H=0.
func processingXPCycleMinutes(j ProcessingJob) int64 {
	if c, ok := CookingCandidateByID(CookingID(j.RecipeID)); ok {
		return int64(c.DurationMinutes)
	}
	for kind := 0; kind < 2; kind++ {
		for _, crop := range TimedRecipeCrops(kind) {
			d, ok := TimedRecipe(kind, crop)
			if ok && d.ID == j.RecipeID {
				return int64(d.DurationMinutes)
			}
		}
	}
	return 0
}

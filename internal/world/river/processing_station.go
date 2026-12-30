package river

import (
	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"strconv"
	"strings"
)

// The verified Food Icons atlas supplies a generic berry jar and fruit bottle.
// Only purple/red berries share the fixed 8-coin raw input price, making the
// two products exactly a 25% premium. Strawberry remains a separate crop.
func TimedRecipeCrops(kind int) []Crop {
	if kind == 0 {
		return []Crop{CropPurpleBerry, CropRedBerry}
	}
	if kind == 1 {
		return []Crop{CropApple, CropCherry, CropPeach, CropPear}
	}
	return nil
}
func TimedRecipe(kind int, c Crop) (RecipeDefinition, bool) {
	valid := false
	for _, x := range TimedRecipeCrops(kind) {
		if c == x {
			valid = true
		}
	}
	if !valid {
		return RecipeDefinition{}, false
	}
	prefix, out, duration := "preserve_berry", BerryJamItem, 60
	if kind == 1 {
		prefix, out, duration = "juice_orchard", FruitJuiceItem, 45
	}
	info, _ := FarmItemInfo(out)
	return RecipeDefinition{ID: fmt.Sprintf("%s:%d", prefix, c), StationKind: TimedProcessingStationKind, IconKey: info.IconKey, Inputs: []ItemAmount{{ProduceItem(c), 2}}, Outputs: []ItemAmount{{out, 1}}, DurationMinutes: duration, MaxBatch: MaxFarmBatchSize}, true
}
func (s *State) TimedRecipe(kind int, c Crop) (RecipeDefinition, bool) {
	d, ok := TimedRecipe(kind, c)
	if !ok {
		return d, false
	}
	return s.unitRecipeDefinition(d), true
}
func (o Object) timedProcessingStation() bool { return o.Kind == Mill || o.Kind == Windmill }
func (s *State) ProcessingStationNear(i int) bool {
	if s == nil || s.InTown() || i < 0 || i >= len(s.Objects) || !s.Objects[i].timedProcessingStation() {
		return false
	}
	o := s.Objects[i]
	door := o.Door()
	return door.Valid() && world.Dist2(door.Center(), s.Player) <= 25*25
}
func (s *State) ProcessingJobs(i int) []ProcessingJob {
	if s == nil || i < 0 || i >= len(s.Objects) || !s.Objects[i].timedProcessingStation() {
		return nil
	}
	return s.Objects[i].Processing.Snapshot()
}

type StationStartTicket struct {
	owner   *State
	foot    Cell
	kind    Kind
	counter uint64
	epoch   uint64 // transient structural generation; rebuilt stations expire old quotes
	queue   *ProcessingQueue
	new     bool
	ticket  *ProcessingStartTicket
}

func (t *StationStartTicket) Job() ProcessingJob {
	if t == nil {
		return ProcessingJob{}
	}
	return t.ticket.Job()
}
func (t *StationStartTicket) Cancel() {
	if t != nil {
		t.ticket.Cancel()
	}
}
func (s *State) PreviewStationStart(i, kind int, c Crop, batch int) (*StationStartTicket, error) {
	if !s.ProcessingStationNear(i) {
		return nil, ErrProcessingStale
	}
	def, ok := s.TimedRecipe(kind, c)
	if !ok {
		return nil, ErrProcessingRecipe
	}
	o := s.Objects[i]
	q := o.Processing
	isNew := q == nil
	if isNew {
		if s.NextProcessingStationID == ^uint64(0) {
			return nil, ErrProcessingStale
		}
		q = &ProcessingQueue{StationID: fmt.Sprintf("station:%d", s.NextProcessingStationID+1), UnitEconomy: s.UnitEconomyActive()}
	}
	t, err := q.PreviewStart(s, def, batch)
	if err != nil {
		return nil, err
	}
	return &StationStartTicket{owner: s, foot: o.Foot, kind: o.Kind, counter: s.NextProcessingStationID, epoch: s.structureEpoch, queue: q, new: isNew, ticket: t}, nil
}
func (s *State) CommitStationStart(i int, t *StationStartTicket) (EconomyEvent, error) {
	if t == nil || t.owner != s || !s.ProcessingStationNear(i) || t.epoch != s.structureEpoch {
		return EconomyEvent{}, ErrProcessingStale
	}
	o := &s.Objects[i]
	if o.Foot != t.foot || o.Kind != t.kind || t.new && (o.Processing != nil || s.NextProcessingStationID != t.counter) || !t.new && o.Processing != t.queue {
		return EconomyEvent{}, ErrProcessingStale
	}
	e, err := t.queue.CommitStart(s, t.ticket)
	if err != nil {
		return EconomyEvent{}, err
	}
	if t.new {
		s.NextProcessingStationID++
		o.Processing = t.queue
	}
	s.markObjectDirty(i)
	return e, nil
}

type StationCollectTicket struct {
	owner  *State
	foot   Cell
	kind   Kind
	epoch  uint64
	queue  *ProcessingQueue
	ticket *ProcessingCollectTicket
}

func (t *StationCollectTicket) Cancel() {
	if t != nil {
		t.ticket.Cancel()
	}
}
func (s *State) PreviewStationCollect(i int, id uint64) (*StationCollectTicket, error) {
	if !s.ProcessingStationNear(i) {
		return nil, ErrProcessingStale
	}
	o := s.Objects[i]
	if o.Processing == nil {
		return nil, ErrProcessingStale
	}
	t, err := o.Processing.PreviewCollect(s, id)
	if err != nil {
		return nil, err
	}
	return &StationCollectTicket{owner: s, foot: o.Foot, kind: o.Kind, epoch: s.structureEpoch, queue: o.Processing, ticket: t}, nil
}
func (s *State) CommitStationCollect(i int, t *StationCollectTicket) (EconomyEvent, error) {
	if t == nil || t.owner != s || !s.ProcessingStationNear(i) || t.epoch != s.structureEpoch {
		return EconomyEvent{}, ErrProcessingStale
	}
	o := s.Objects[i]
	if o.Foot != t.foot || o.Kind != t.kind || o.Processing != t.queue {
		return EconomyEvent{}, ErrProcessingStale
	}
	if t.ticket == nil || t.ticket.economy == nil {
		return EconomyEvent{}, ErrProcessingStale
	}
	tx := t.ticket.economy.Quote().Transaction
	if tx.EventKind != EventItemProcessed {
		return EconomyEvent{}, ErrProcessingStale
	}
	next, err := s.planCollectionAcquisition(collection.Processing, tx.Outputs)
	if err != nil {
		return EconomyEvent{}, err
	}
	event, err := t.queue.CommitCollect(s, t.ticket)
	if err != nil {
		return EconomyEvent{}, err
	}
	s.markObjectDirty(i)
	s.installCollection(next)
	return event, nil
}
func (s *State) validateProcessingStations() error {
	seen := map[uint64]bool{}
	for _, o := range s.Objects {
		q := o.Processing
		if q == nil {
			continue
		}
		id, err := strconv.ParseUint(strings.TrimPrefix(q.StationID, "station:"), 10, 64)
		if !o.timedProcessingStation() || !q.Valid(s) || err != nil || id == 0 || id > s.NextProcessingStationID || q.StationID != fmt.Sprintf("station:%d", id) || seen[id] {
			return fmt.Errorf("invalid processing station")
		}
		seen[id] = true
		for _, j := range q.Jobs {
			// Validate identity and item kinds, never recompute historical
			// quantities/deadlines from a newer recipe balance.
			matched := false
			for kind := 0; kind < 2; kind++ {
				for _, crop := range TimedRecipeCrops(kind) {
					d, _ := s.TimedRecipe(kind, crop)
					if j.RecipeID == d.ID && len(j.Inputs) == 1 && len(j.Outputs) == 1 && j.Inputs[0].Item == d.Inputs[0].Item && j.Outputs[0].Item == d.Outputs[0].Item {
						matched = !s.UnitEconomyActive() || (j.Inputs[0].Quantity%s.ItemYield(j.Inputs[0].Item) == 0 && j.Outputs[0].Quantity%s.ItemYield(j.Outputs[0].Item) == 0)
					}
				}
			}
			if !matched {
				return fmt.Errorf("invalid processing recipe snapshot")
			}
		}
	}
	return nil
}

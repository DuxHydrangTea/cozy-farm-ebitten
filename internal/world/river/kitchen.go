package river

import (
	"fmt"
	"reflect"

	"cozyfarm.local/golang/internal/collection"
)

const KitchenVenue = "inn-at-the-crossing"
const KitchenStationID = "kitchen:inn"
const KitchenChef = "hoa" // Existing Chef Chloe look, stable Vietnamese resident identity.

func (s *State) AtKitchen() bool {
	return s != nil && s.InTown() && !s.NearTravel() && s.NearbyVenue() == KitchenVenue
}

// Only the five audited products are executable.
func KitchenProduct(id CookingID) (FarmItem, bool) {
	switch id {
	case CookingOmelette:
		return OmeletteItem, true
	case CookingBread:
		return BreadItem, true
	case CookingSalad:
		return SaladItem, true
	case CookingFishDish:
		return CookedFishItem, true
	case CookingFruitTart:
		return FruitTartItem, true
	}
	return -1, false
}
func KitchenRecipes() []CookingCandidate {
	var out []CookingCandidate
	for _, c := range CookingCandidates() {
		if _, ok := KitchenProduct(c.ID); ok {
			out = append(out, c)
		}
	}
	return out
}
func (s *State) KitchenUnlocks() CookingUnlocks {
	u := CookingUnlocks{MetChef: s.ResidentMet(KitchenChef), FlourRecipeKnown: true, RestaurantMilestone: s.KitchenChefOrderCount() >= 2}
	if s != nil {
		f, err := s.FishingSnapshot()
		if err == nil && f != nil {
			u.FishClaimed = f.Progress.Discovered["common"] || f.Progress.Discovered["river"] || f.Progress.Discovered["rare"]
		}
	}
	return u
}
func (s *State) KitchenChefOrderCount() int {
	if s == nil || s.Economy == nil || s.Economy.ResidentOrders == nil {
		return 0
	}
	return int(s.Economy.ResidentOrders.ChefOrders)
}
func (s *State) KitchenJobs() []ProcessingJob {
	if s == nil || s.Economy == nil {
		return nil
	}
	return s.Economy.Kitchen.Snapshot()
}
func kitchenDefinition(s *State, id CookingID, choices []FarmItem, batch int) (RecipeDefinition, error) {
	item, ok := KitchenProduct(id)
	if !ok {
		return RecipeDefinition{}, ErrCookingCandidate
	}
	p, err := PlanCookingCandidate(s, id, choices, batch, s.KitchenUnlocks())
	if err != nil {
		return RecipeDefinition{}, err
	}
	c, _ := CookingCandidateByID(id)
	info, ok := FarmItemInfo(item)
	if !ok || info.BasePrice != c.ProposedUnitPrice || p.RawValue >= p.ProposedSaleValue || p.ProposedSaleValue >= 2*p.RawValue {
		return RecipeDefinition{}, ErrProcessingRecipe
	}
	var inputs []ItemAmount
	for _, v := range p.Inputs {
		inputs = append(inputs, ItemAmount{v.Item, v.Need / batch})
	}
	return RecipeDefinition{ID: string(id), StationKind: TimedProcessingStationKind, IconKey: info.IconKey, Inputs: inputs, Outputs: []ItemAmount{s.AmountUnits(ItemAmount{item, c.OutputUnits})}, DurationMinutes: c.DurationMinutes, MaxBatch: c.MaxBatch, UnitEconomy: s.UnitEconomyActive()}, nil
}

type KitchenTicket struct {
	owner   *State
	minute  int
	queue   *ProcessingQueue
	fresh   bool
	start   *ProcessingStartTicket
	collect *ProcessingCollectTicket
	job     ProcessingJob
}

func (t *KitchenTicket) Job() ProcessingJob {
	if t == nil {
		return ProcessingJob{}
	}
	return cloneProcessingJob(t.job)
}
func (t *KitchenTicket) Collecting() bool { return t != nil && t.collect != nil }
func (t *KitchenTicket) Cancel() {
	if t != nil {
		t.start.Cancel()
		t.collect.Cancel()
	}
}

func (s *State) PreviewKitchenStart(id CookingID, choices []FarmItem, batch int) (*KitchenTicket, error) {
	if !s.AtKitchen() || s.Economy == nil {
		return nil, ErrProcessingStale
	}
	def, err := kitchenDefinition(s, id, choices, batch)
	if err != nil {
		return nil, err
	}
	q := s.Economy.Kitchen
	fresh := q == nil
	if fresh {
		q = &ProcessingQueue{StationID: KitchenStationID, UnitEconomy: s.UnitEconomyActive()}
	} else if !validKitchenQueue(q, s) {
		return nil, ErrProcessingStale
	}
	t, err := q.PreviewStart(s, def, batch)
	if err != nil {
		return nil, err
	}
	return &KitchenTicket{owner: s, minute: s.Minutes, queue: q, fresh: fresh, start: t, job: t.Job()}, nil
}
func (s *State) PreviewKitchenCollect(id uint64) (*KitchenTicket, error) {
	if !s.AtKitchen() || s.Economy == nil || !validKitchenQueue(s.Economy.Kitchen, s) {
		return nil, ErrProcessingStale
	}
	q := s.Economy.Kitchen
	t, err := q.PreviewCollect(s, id)
	if err != nil {
		return nil, err
	}
	for _, j := range q.Jobs {
		if j.ID == id {
			return &KitchenTicket{owner: s, minute: s.Minutes, queue: q, collect: t, job: cloneProcessingJob(j)}, nil
		}
	}
	return nil, ErrProcessingStale
}
func (s *State) CommitKitchen(t *KitchenTicket) (EconomyEvent, error) {
	if t == nil || t.owner != s || !s.AtKitchen() || s.Economy == nil || s.Minutes != t.minute {
		return EconomyEvent{}, ErrProcessingStale
	}
	if t.fresh {
		if s.Economy.Kitchen != nil {
			return EconomyEvent{}, ErrProcessingStale
		}
	} else if s.Economy.Kitchen != t.queue || !validKitchenQueue(t.queue, s) {
		return EconomyEvent{}, ErrProcessingStale
	}
	if t.start != nil {
		c, ok := CookingCandidateByID(CookingID(t.job.RecipeID))
		if !ok || !s.KitchenUnlocks().Allows(c.Unlock) || !validKitchenJob(t.job, s) {
			return EconomyEvent{}, ErrCookingLocked
		}
		e, err := t.queue.CommitStart(s, t.start)
		if err == nil && t.fresh {
			s.Economy.Kitchen = t.queue
		}
		return e, err
	}
	if t.collect != nil {
		if t.collect.economy == nil {
			return EconomyEvent{}, ErrProcessingStale
		}
		tx := t.collect.economy.Quote().Transaction
		if tx.EventKind != EventItemProcessed {
			return EconomyEvent{}, ErrProcessingStale
		}
		next, err := s.planCollectionAcquisition(collection.Processing, tx.Outputs)
		if err != nil {
			return EconomyEvent{}, err
		}
		event, err := t.queue.CommitCollect(s, t.collect)
		if err == nil {
			s.installCollection(next)
		}
		return event, err
	}
	return EconomyEvent{}, ErrProcessingStale
}

// Saved snapshots must identify a real audited product and a possible
// aggregated ingredient selection. Quantities cannot be forged on reload.
func validKitchenJob(j ProcessingJob, states ...*State) bool {
	s := recipeUnitState(states)
	id := CookingID(j.RecipeID)
	out, ok := KitchenProduct(id)
	if !ok {
		return false
	}
	c, ok := CookingCandidateByID(id)
	if !ok || j.Batch < 1 || j.Batch > c.MaxBatch || j.StartMinute < 0 || j.ReadyMinute-j.StartMinute != c.DurationMinutes*j.Batch || !reflect.DeepEqual(j.Outputs, []ItemAmount{{out, c.OutputUnits * j.Batch * recipeItemFactor(s, out)}}) {
		return false
	}
	var match func(int, []ItemAmount) bool
	match = func(i int, lines []ItemAmount) bool {
		if i == len(c.Ingredients) {
			agg, e := recipeAggregateAmounts(s, lines)
			return e == nil && reflect.DeepEqual(agg, j.Inputs)
		}
		for _, item := range c.Ingredients[i].Allowed {
			if match(i+1, append(lines, ItemAmount{item, c.Ingredients[i].Units * j.Batch * recipeItemFactor(s, item)})) {
				return true
			}
		}
		return false
	}
	return match(0, nil)
}
func validKitchenQueue(q *ProcessingQueue, states ...*State) bool {
	s := recipeUnitState(states)
	if q == nil || q.StationID != KitchenStationID || !q.Valid(s) {
		return false
	}
	for _, j := range q.Jobs {
		if !validKitchenJob(j, s) {
			return false
		}
	}
	return true
}
func KitchenJobName(j ProcessingJob) string {
	if c, ok := CookingCandidateByID(CookingID(j.RecipeID)); ok {
		return c.Name
	}
	return fmt.Sprintf("Mẻ %d", j.ID)
}

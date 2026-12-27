package river

// MaxPenHerd is the absolute herd limit (tier 3). An enclosure can be
// temporarily smaller than its existing herd; dawn care and collection must
// continue for every owned animal, independently of the current purchase cap.
const MaxPenHerd = PenMaxAnimals

// PenGoodsYield returns one successful feeding cycle's complete product lot.
func (s *State) PenGoodsYield(kind Kind) int {
	switch kind {
	case Coop:
		return s.ItemYield(EggItem)
	case Barn:
		return s.ItemYield(MilkItem)
	}
	return 0
}

// PenGoodsCapacity is three complete feeding cycles per individual animal.
func (s *State) PenGoodsCapacity(kind Kind) int { return 3 * s.PenGoodsYield(kind) }

// PenDawnStatus describes what will happen to an animal at the next 06:00
// settlement if its pen has the same feed and stored products.
type PenDawnStatus uint8

const (
	PenNeedsFeed PenDawnStatus = iota
	PenWillProduce
	PenStorageFull
	PenNotDue
	PenWillGrow
	PenWillMature
	PenWillRetire
	PenRetired
)

// PenDawnForecast follows the herd's stable ordering; a full stall is
// excluded from feeding, so a ration can be used by another animal.
type PenDawnForecast struct {
	Status                           [MaxPenHerd]PenDawnStatus
	Producing, NeedsFeed, Full       int
	Minute, Due                      int // realtime only; zero for legacy
	Fed, Growing, Maturing, Retiring int // realtime only; Growing includes Maturing
}

func (s *State) NextPenDawn(i int) PenDawnForecast {
	if o := s.pen(i); o != nil {
		if s.RealtimeRules != nil {
			f, _ := s.realtimePenForecast(i)
			return f
		}
		next := *o
		if s.Silo != nil && s.Silo.Auto && s.Silo.Rations > 0 {
			next.Feed += s.PenSiloForecast(i).Delivery
		}
		return planPenDawn(next, careDay(s.Minutes)+1)
	}
	return PenDawnForecast{}
}

func planPenDawn(o Object, day int) PenDawnForecast {
	var result PenDawnForecast
	n := len(o.Herd)
	if !o.Kind.Pen() || n == 0 || n > len(result.Status) {
		return result
	}
	// Rotate the first eligible animal so shortages do not always favor
	// the same stall. This exact plan is also applied by settlement.
	for j := 0; j < n; j++ {
		i := (day + j) % n
		switch {
		case o.Herd[i].Goods >= 3:
			result.Status[i] = PenStorageFull
			result.Full++
		case result.Producing < o.Feed:
			result.Status[i] = PenWillProduce
			result.Producing++
		default:
			result.Status[i] = PenNeedsFeed
			result.NeedsFeed++
		}
	}
	return result
}

func (o *Object) settlePenDawn(day int) {
	forecast := planPenDawn(*o, day)
	if forecast.Producing == 0 {
		return
	}
	for i := range o.Herd {
		if forecast.Status[i] == PenWillProduce {
			o.Herd[i].Goods++
		}
	}
	o.Feed -= forecast.Producing
}

package river

// PenRetireQuote describes one specific animal and the current pen. Only
// an expired animal whose own stored goods have been collected may leave.
// Surplus feed stays in the trough (tier capacity, not herd count, is the
// durable storage bound); reducing the herd never destroys a ration.
type PenRetireQuote struct {
	Ref                              PenRef
	AnimalID                         int
	Enabled                          bool
	Reason                           PenActionReason
	Goods, HerdCount, Capacity, Feed int
}
type PenRetireTicket struct{ intent *penRetireIntent }
type penRetireIntent struct {
	owner    *State
	economy  *FarmEconomy
	quote    PenRetireQuote
	sequence uint64
	used     bool
}

func (t *PenRetireTicket) Quote() PenRetireQuote {
	if t == nil || t.intent == nil {
		return PenRetireQuote{Reason: PenActionInvalid}
	}
	return t.intent.quote
}
func (t *PenRetireTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
	}
}

func (s *State) QuotePenRetire(ref PenRef, animalID int) PenRetireQuote {
	q := PenRetireQuote{Ref: ref, AnimalID: animalID, Reason: PenActionInvalid}
	if s == nil || s.Version < LivestockSaveVersion || s.Realtime == nil || s.Economy == nil || s.InTown() || s.InInterior() {
		return q
	}
	i, ok := s.ResolvePenRef(ref)
	if !ok {
		q.Reason = PenActionStale
		return q
	}
	p, ok := s.PenStatusAt(i)
	if !ok {
		return q
	}
	o := s.Objects[i]
	q.HerdCount, q.Capacity, q.Feed = len(o.Herd), p.Capacity, o.Feed
	if s.Economy.TransactionSeq == ^uint64(0) {
		q.Reason = PenActionCounterLimit
		return q
	}
	for _, a := range o.Herd {
		if a.ID != animalID {
			continue
		}
		q.Goods = a.Goods
		if a.LifeStage != AnimalRetired {
			q.Reason = PenActionNotRetired
			return q
		}
		if a.Goods != 0 {
			q.Reason = PenActionGoodsRemaining
			return q
		}
		q.Enabled, q.Reason = true, PenActionAvailable
		return q
	}
	q.Reason = PenActionStale
	return q
}
func (s *State) BeginPenRetire(ref PenRef, animalID int) (*PenRetireTicket, error) {
	q := s.QuotePenRetire(ref, animalID)
	if !q.Enabled {
		return nil, ErrPenActionUnavailable
	}
	return &PenRetireTicket{&penRetireIntent{owner: s, economy: s.Economy, quote: q, sequence: s.Economy.TransactionSeq}}, nil
}
func (s *State) CommitPenRetire(t *PenRetireTicket) (PenRetireQuote, error) {
	var zero PenRetireQuote
	if t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return zero, ErrPenActionStale
	}
	p := t.intent
	p.used = true
	if s.Economy == nil || s.Economy != p.economy || s.Economy.TransactionSeq != p.sequence {
		return zero, ErrPenActionStale
	}
	q := s.QuotePenRetire(p.quote.Ref, p.quote.AnimalID)
	if !q.Enabled || q != p.quote {
		return zero, ErrPenActionStale
	}
	i, ok := s.ResolvePenRef(q.Ref)
	if !ok {
		return zero, ErrPenActionStale
	}
	o := &s.Objects[i]
	for j, a := range o.Herd {
		if a.ID != q.AnimalID {
			continue
		}
		copy(o.Herd[j:], o.Herd[j+1:])
		o.Herd[len(o.Herd)-1] = Animal{}
		o.Herd = o.Herd[:len(o.Herd)-1]
		s.markObjectDirty(i)
		s.Economy.TransactionSeq++
		s.InvalidatePenLayout()
		s.setZoneVersion()
		return q, nil
	}
	return zero, ErrPenActionStale
}

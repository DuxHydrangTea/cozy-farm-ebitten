package river

import (
	"encoding/json"
	"slices"
	"testing"
)

func conversionFixture(t *testing.T, kind Kind) (*State, int) {
	t.Helper()
	s := New()
	s.surfaceNodesEnabled = false
	col := 80
	if kind == Coop {
		col = 105
	}
	old := At(65, col)
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if !o.Kind.Interactive() && abs(o.Foot.Row-62) <= 11 && abs(o.Foot.Col-col) <= 11 {
			s.detachObject(i)
		}
	}
	i := s.Index(old)
	for len(s.Objects[i].Herd) < 4 {
		s.NextAnimal++
		s.Objects[i].Herd = append(s.Objects[i].Herd, Animal{ID: s.NextAnimal, Goods: 2})
	}
	s.Objects[i].Feed = 9
	return s, i
}
func TestPenConversionQuoteAndAtomicPreservation(t *testing.T) {
	for _, kind := range []Kind{Barn, Coop} {
		t.Run(Catalog[kind].Name, func(t *testing.T) {
			s, i := conversionFixture(t, kind)
			old := s.Objects[i]
			ref, _ := s.PenRefAt(i)
			s.Stock[Fence] = 0
			s.Stock[Gate] = 0
			before, _ := json.Marshal(s)
			plan, reason := s.PreviewPenConversion(ref)
			if reason != PenInsufficientMaterials || plan.RequiredFence < 1 || plan.RequiredGate != 1 || plan.Prospective.Capacity != 4 {
				t.Fatalf("quote reason %v footprint %v needs %d/%d cap %d", reason, plan.ProposedFoot, plan.RequiredFence, plan.RequiredGate, plan.Prospective.Capacity)
			}
			after, _ := json.Marshal(s)
			if !slices.Equal(before, after) {
				t.Fatal("conversion quote mutated save")
			}
			if s.CommitPenConversion(plan, PenMeta{ID: 1, Schema: 1, Mode: PenCustom, Level: 1}) {
				t.Fatal("committed without stock")
			}
			s.Stock[Fence] = plan.RequiredFence
			s.Stock[Gate] = plan.RequiredGate
			plan, reason = s.PreviewPenConversion(ref)
			if reason != PenReady {
				t.Fatal(reason)
			}
			q := plan
			q.RequiredFence--
			if s.CommitPenConversion(q, PenMeta{ID: 1, Schema: 1, Mode: PenCustom, Level: 1}) {
				t.Fatal("tampered quote committed")
			}
			oldCoins, oldWood := s.Coins, s.Wood
			if !s.CommitPenConversion(plan, PenMeta{ID: 1, Schema: 1, Mode: PenCustom, Level: 1}) {
				t.Fatal("valid quote failed")
			}
			j := s.Index(old.Foot.Add(-4, 0))
			o := s.Objects[j]
			if !o.IsCustomPen() || o.Pen.ID != 1 || s.NextPenID != 1 || o.Feed != old.Feed || !slices.Equal(old.Herd, o.Herd) || s.Coins != oldCoins || s.Wood != oldWood || s.Stock[Fence] != 0 || s.Stock[Gate] != 0 {
				t.Fatalf("conversion lost payload %+v", o)
			}
			if s.CommitPenConversion(plan, PenMeta{ID: 1, Schema: 1, Mode: PenCustom, Level: 1}) {
				t.Fatal("replayed quote")
			}
			if _, ok := s.ResolvePenRef(ref); ok {
				t.Fatal("legacy ref survived conversion")
			}
			if p, ok := s.PenStatusAt(j); !ok || p.Capacity != 4 || p.HerdCount != 4 {
				t.Fatalf("converted cap %+v", p)
			}
			if err := s.Validate(); err != nil {
				t.Fatal("converted world invalid", err)
			}
		})
	}
}
func TestPenPlacementPreviewUsesIsolatedTrial(t *testing.T) {
	s, i, _ := customPastureFixture(t)
	before, _ := json.Marshal(s)
	status, _ := s.PenStatusAt(i)
	gap := At(72, 118)
	preview := s.PreviewPenReclaim(gap)
	if preview.Reason != "" {
		t.Fatal(preview.Reason)
	}
	var found bool
	for _, p := range preview.After {
		if p.Ref.ID == status.Ref.ID {
			found = true
			if p.Capacity != 0 || p.Reason != PenOpenBoundary {
				t.Fatal("preview cap not changed")
			}
		}
	}
	if !found {
		t.Fatal("preview missing custom pen")
	}
	after, _ := json.Marshal(s)
	if !slices.Equal(before, after) {
		t.Fatal("preview modified live world")
	}
	if _, ok := s.ResolvePenRef(status.Ref); !ok {
		t.Fatal("preview invalidated live ref")
	}
}
func TestNewCustomPenAllocationIsAtomic(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Stock[Coop] = 1
	o, ok := s.NewCustomPenObject(Coop, At(76, 120))
	if !ok || o.Pen.ID != 1 || s.NextPenID != 0 {
		t.Fatal("new proposal allocated id")
	}
	if e := s.Place(o, -1, false); e != "" {
		t.Fatal(e)
	}
	if s.NextPenID != 0 || s.Stock[Coop] != 1 {
		t.Fatal("preview allocated id")
	}
	if e := s.Place(o, -1, true); e != "" {
		t.Fatal(e)
	}
	if s.NextPenID != 1 || s.Stock[Coop] != 0 {
		t.Fatal("commit did not allocate")
	}
	s.Stock[Coop] = 1
	o.Foot = At(80, 120)
	if e := s.Place(o, -1, true); e == "" {
		t.Fatal("duplicate id accepted")
	}
}

func TestPenConversionRetainsPreviouslyAllocatedStandardID(t *testing.T) {
	s, i := conversionFixture(t, Coop)
	other := s.Index(At(65, 80))
	s.Objects[i].Pen = &PenMeta{ID: 9, Schema: 1, Mode: PenStandard, Level: 1}
	s.Objects[other].Pen = &PenMeta{ID: 8, Schema: 1, Mode: PenStandard, Level: 1}
	s.NextPenID = 9
	s.Stock[Fence] = 100
	s.Stock[Gate] = 10
	ref, _ := s.PenRefAt(i)
	plan, reason := s.PreviewPenConversion(ref)
	if reason != PenReady {
		t.Fatal(reason)
	}
	if !s.CommitPenConversion(plan, PenMeta{ID: 9, Schema: 1, Mode: PenCustom, Level: 1}) {
		t.Fatal("conversion failed")
	}
	j := s.Index(plan.ProposedFoot)
	if s.NextPenID != 9 || s.Objects[j].Pen.ID != 9 || s.Objects[other].Pen.ID != 8 || s.Objects[other].IsCustomPen() {
		t.Fatal("existing IDs or separate pen changed")
	}
}

func TestConversionTrialChecksNewPreparedPlotClearance(t *testing.T) {
	s, i := conversionFixture(t, Coop)
	old := s.Objects[i]
	// Exercise the trial validator directly with a proposed compact house
	// shifted outside the original reservation; normal conversion uses H.
	foot := old.Foot.Add(3, 0)
	plot := foot.Add(1, 0)
	if !s.CanCultivate(plot) {
		t.Fatalf("test plot invalid %v", plot)
	}
	s.Fields[plot.ID()] = Plot{Moist: 80}
	meta := PenMeta{ID: 1, Schema: 1, Mode: PenCustom, Level: 1}
	o := old
	o.Foot = foot
	o.Pen = &meta
	if o.Covers(plot) || !s.blocksPreparedPlot(o) {
		t.Fatal("fixture must test adjacency, not overlap")
	}
	bounds := penConversionBounds{old.Foot.Row - 7, old.Foot.Row + 6, old.Foot.Col - 5, old.Foot.Col + 5}
	before, _ := json.Marshal(s)
	if trial, _, _, _, _ := s.buildPenConversionTrial(i, foot, meta, bounds); trial != nil {
		t.Fatal("trial blocked a newly prepared neighboring plot")
	}
	after, _ := json.Marshal(s)
	if !slices.Equal(before, after) {
		t.Fatal("failed trial changed save")
	}
}

package river

import (
	"errors"
	"testing"
)

func TestTimedStationRealTransactionsAndMovement(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropPurpleBerry): 4}
	o := s.Objects[i]
	door := s.Player
	ticket, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.NextProcessingStationID != 0 || s.Objects[i].Processing != nil || s.BagQty(ProduceItem(CropPurpleBerry)) != 4 {
		t.Fatal("preview mutated station")
	}
	s.Player = At(1, 1).Center()
	if _, err = s.CommitStationStart(i, ticket); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("remote start", err)
	}
	s.Player = door
	ticket, err = s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationStart(i, ticket); err != nil {
		t.Fatal(err)
	}
	if s.NextProcessingStationID != 1 || len(s.ProcessingJobs(i)) != 1 || s.BagQty(ProduceItem(CropPurpleBerry)) != 2 {
		t.Fatal("real start")
	}
	if _, err = s.CommitStationStart(i, ticket); err == nil {
		t.Fatal("double start")
	}
	if _, status := s.PreviewBuildingReturn(o.Foot); status != BuildingReturnHasPayload {
		t.Fatal("busy return", status)
	}
	if s.Place(o, i, false) != "" || s.Place(o, i, true) != "" {
		t.Fatal("busy station should allow valid placement")
	}
	s.Advance(59)
	if _, err = s.PreviewStationCollect(i, 1); !errors.Is(err, ErrProcessingNotReady) {
		t.Fatal("early collect", err)
	}
	s.Advance(1)
	collect, err := s.PreviewStationCollect(i, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(i, collect); err != nil || s.BagQty(BerryJamItem) != 1 || len(s.ProcessingJobs(i)) != 0 {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(i, collect); err == nil {
		t.Fatal("double collect")
	}
	if s.Place(s.Objects[i], i, false) != "" {
		t.Fatal("empty station should allow placement preview")
	}
	if err = s.Validate(); err != nil {
		t.Fatal(err)
	}
	if s.Objects[i].Stored != o.Stored || s.Objects[i].Work != o.Work {
		t.Fatal("legacy batch changed")
	}
	quote, status := s.PreviewBuildingReturn(o.Foot)
	if status != BuildingReturnReady || s.CommitBuildingReturn(quote) != BuildingReturnDone || s.NextProcessingStationID != 1 {
		t.Fatal("idle station reclaim or counter", status)
	}
}
func TestTimedRecipePriceAndArtContract(t *testing.T) {
	if BerryJamItem != 72 || FruitJuiceItem != 73 {
		t.Fatal("stable IDs")
	}
	for kind := 0; kind <= 1; kind++ {
		for _, c := range TimedRecipeCrops(kind) {
			d, ok := TimedRecipe(kind, c)
			if !ok || d.IconKey == "" || d.Inputs[0].Quantity != 2 || d.Outputs[0].Quantity != 1 || d.Outputs[0].Item.Price()*4 != d.Inputs[0].Item.Price()*2*5 {
				t.Fatal(d)
			}
		}
	}
	if _, ok := TimedRecipe(0, CropWheat); ok {
		t.Fatal("unsupported ingredient")
	}
	if _, ok := TimedRecipe(2, CropApple); ok {
		t.Fatal("unverified recipe")
	}
}

func TestStationStartTicketCannotSurviveRebuild(t *testing.T) {
	for _, previouslyUsed := range []bool{false, true} {
		s, i := legacyBatchTestStation(t, Mill)
		berry := ProduceItem(CropPurpleBerry)
		s.Economy.Bag[berry] = 6
		if previouslyUsed {
			start, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitStationStart(i, start); err != nil {
				t.Fatal(err)
			}
			s.Advance(60)
			claim, err := s.PreviewStationCollect(i, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitStationCollect(i, claim); err != nil {
				t.Fatal(err)
			}
		}
		o := s.Objects[i]
		old, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
		if err != nil {
			t.Fatal(err)
		}
		quote, status := s.PreviewBuildingReturn(o.Foot)
		if status != BuildingReturnReady || s.CommitBuildingReturn(quote) != BuildingReturnDone {
			t.Fatal("reclaim", status)
		}
		if why := s.Place(Object{Kind: o.Kind, Foot: o.Foot}, -1, true); why != "" {
			t.Fatal("rebuild", why)
		}
		i = s.Index(o.Foot)
		before, seq, counter := s.BagQty(berry), s.Economy.TransactionSeq, s.NextProcessingStationID
		if _, err = s.CommitStationStart(i, old); !errors.Is(err, ErrProcessingStale) {
			t.Fatalf("rebuilt station accepted stale ticket: %v", err)
		}
		if s.BagQty(berry) != before || s.Economy.TransactionSeq != seq || s.NextProcessingStationID != counter || len(s.ProcessingJobs(i)) != 0 {
			t.Fatal("stale start changed bag, sequence, queue or counter")
		}
		fresh, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitStationStart(i, fresh); err != nil {
			t.Fatal(err)
		}
		if s.BagQty(berry) != before-2 || s.Economy.TransactionSeq != seq+1 || len(s.ProcessingJobs(i)) != 1 {
			t.Fatal("fresh start failed")
		}
	}
}

func TestStationCollectTicketExpiresAfterStructureEdit(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.Economy.Bag[ProduceItem(CropPurpleBerry)] = 2
	start, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationStart(i, start); err != nil {
		t.Fatal(err)
	}
	s.Advance(60)
	old, err := s.PreviewStationCollect(i, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Place from existing stock; no B0 balance changes can explain rejection.
	foot, wood, coins := s.Objects[i].Foot, s.Wood, s.Coins
	s.Stock[Fence] = 1
	placed := false
	for row := 53; row <= 76 && !placed; row++ {
		for col := 72; col <= 121; col++ {
			if s.Place(Object{Kind: Fence, Foot: At(row, col)}, -1, true) == "" {
				placed = true
				break
			}
		}
	}
	if !placed || s.Wood != wood || s.Coins != coins {
		t.Fatal("fixture needs structural edit without economy change")
	}
	i = s.Index(foot)
	seq := s.Economy.TransactionSeq
	if _, err = s.CommitStationCollect(i, old); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("stale collect after edit", err)
	}
	if s.Economy.TransactionSeq != seq || s.BagQty(BerryJamItem) != 0 || len(s.ProcessingJobs(i)) != 1 {
		t.Fatal("stale collect mutated state")
	}
	fresh, err := s.PreviewStationCollect(i, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(i, fresh); err != nil {
		t.Fatal(err)
	}
	if s.Economy.TransactionSeq != seq+1 || s.BagQty(BerryJamItem) != 1 || len(s.ProcessingJobs(i)) != 0 {
		t.Fatal("fresh collect failed")
	}
}

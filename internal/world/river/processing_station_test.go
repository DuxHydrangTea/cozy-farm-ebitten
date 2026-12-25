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
	if s.Place(o, i, false) == "" || s.Place(o, i, true) == "" {
		t.Fatal("moving busy station accepted")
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

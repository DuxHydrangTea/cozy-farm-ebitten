package save

import (
	"errors"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverKitchenVariantsObservedAcrossV4AndChefUnlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "variants.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Minutes = 360
	s.Economy.Bag[r.FlourItem] = 10
	s.Economy.Bag[r.ProduceItem(r.CropCarrot)] = 10
	s.Economy.Bag[r.EggItem] = 10
	s.Economy.Bag[r.ProduceItem(r.CropApple)] = 10
	// Legacy owned products must not create history or count.
	s.Economy.Bag[r.OmeletteItem] = 3
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Collection != nil || s.KitchenChefOrderCount() != 0 {
		t.Fatal("legacy", err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town")
	}
	s.Player = r.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != r.KitchenChef {
		t.Fatal("chef", id)
	}
	s.Player = r.At(13, 24).Center()
	if _, err = s.PreviewKitchenStart(r.CookingFruitTart, []r.FarmItem{r.FlourItem, r.EggItem, r.ProduceItem(r.CropApple)}, 1); !errors.Is(err, r.ErrCookingLocked) {
		t.Fatal("premature tart", err)
	}
	for _, tc := range []struct {
		id    r.CookingID
		items []r.FarmItem
	}{
		{r.CookingBread, []r.FarmItem{r.FlourItem}},
		{r.CookingSalad, []r.FarmItem{r.ProduceItem(r.CropCarrot), r.ProduceItem(r.CropCarrot)}},
	} {
		ticket, err := s.PreviewKitchenStart(tc.id, tc.items, 2)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitKitchen(ticket); err != nil {
			t.Fatal(err)
		}
	}
	if s.Collection != nil || s.Economy.TransactionSeq != 2 || len(s.KitchenJobs()) != 2 {
		t.Fatal("escrow")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	stale, staleRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Version != r.AffinitySaveVersion || len(s.KitchenJobs()) != 2 || s.Collection != nil {
		t.Fatal("v4 in town", err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("farm")
	}
	s.Advance(r.Day)
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	if err = SaveRiverObserved(path, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatal("stale observed save", err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Version != r.AffinitySaveVersion || len(s.KitchenJobs()) != 2 || s.Collection != nil {
		t.Fatal("v4 on farm", err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("return")
	}
	s.Player = r.At(13, 24).Center()
	for _, job := range s.KitchenJobs() {
		ticket, err := s.PreviewKitchenCollect(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitKitchen(ticket); err != nil {
			t.Fatal(err)
		}
	}
	if s.BagQty(r.BreadItem) != 2 || s.BagQty(r.SaladItem) != 2 || s.Collection.Cursor != 2 || s.Economy.TransactionSeq != 4 {
		t.Fatal("real collect")
	}
	for day := 0; day < 30 && s.KitchenChefOrderCount() < 2; day++ {
		s.Advance(r.Day)
		if err = s.RefreshResidentOrders(); err != nil {
			t.Fatal(err)
		}
		for _, o := range s.ResidentOffers() {
			if o.Fulfilled || o.TemplateID != "hoa-bread" && o.TemplateID != "hoa-salad" && o.TemplateID != "hoa-omelette" {
				continue
			}
			ticket := s.BeginResidentDelivery(o.ID)
			if ticket == nil {
				continue
			}
			old := s.KitchenChefOrderCount()
			beforeAffinity := s.ResidentAffinityScore(r.KitchenChef)
			if _, err = s.CommitResidentDelivery(ticket); err != nil {
				t.Fatal(err)
			}
			if s.KitchenChefOrderCount() != old+1 || s.Collection.Cursor != 2 || s.ResidentAffinityScore(r.KitchenChef) != beforeAffinity+3 || s.Economy.Affinity.LastOrderSequence != s.Economy.TransactionSeq {
				t.Fatal("count/discovery")
			}
			if _, err = s.CommitResidentDelivery(ticket); err == nil || s.KitchenChefOrderCount() != old+1 || s.ResidentAffinityScore(r.KitchenChef) != beforeAffinity+3 {
				t.Fatal("replay", err)
			}
			if err = SaveRiverObserved(path, s, &rev); err != nil {
				t.Fatal(err)
			}
			s, rev, err = OpenRiverObserved(path)
			if err != nil || s.KitchenChefOrderCount() != old+1 || s.ResidentAffinityScore(r.KitchenChef) != beforeAffinity+3 || s.Version != r.AffinitySaveVersion {
				t.Fatal("count reload", err)
			}
			break
		}
	}
	if s.KitchenChefOrderCount() != 2 || !s.KitchenUnlocks().RestaurantMilestone {
		t.Fatal("tart unlock")
	}
	ticket, err := s.PreviewKitchenStart(r.CookingFruitTart, []r.FarmItem{r.FlourItem, r.EggItem, r.ProduceItem(r.CropApple)}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(ticket); err != nil {
		t.Fatal(err)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.KitchenChefOrderCount() != 2 || len(s.KitchenJobs()) != 1 {
		t.Fatal("tart pending reload", err)
	}
	s.Advance(s.KitchenJobs()[0].ReadyMinute - s.Minutes)
	ticket, err = s.PreviewKitchenCollect(s.KitchenJobs()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(ticket); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(r.FruitTartItem) != 1 || s.Collection.Cursor != 3 {
		t.Fatal("tart collection")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, _, err = OpenRiverObserved(path)
	if err != nil || s.BagQty(r.FruitTartItem) != 1 || s.Collection.Cursor != 3 || len(s.KitchenJobs()) != 0 {
		t.Fatal("final durable", err)
	}
}

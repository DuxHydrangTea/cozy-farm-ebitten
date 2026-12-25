package save

import (
	r "cozyfarm.local/golang/internal/world/river"
	"path/filepath"
	"testing"
)

func TestRiverKitchenSameSaveDawnOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kitchen.json")
	s := r.New()
	s.Minutes = 360
	s.Economy.Bag[r.EggItem] = 10
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err := OpenRiver(path)
	if err != nil || s.Economy.Kitchen != nil {
		t.Fatal("legacy", err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("travel")
	}
	s.Player = r.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != r.KitchenChef {
		t.Fatal("chef", id)
	}
	s.Player = r.At(13, 24).Center()
	p, err := s.PreviewKitchenStart(r.CookingOmelette, []r.FarmItem{r.EggItem}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(p); err != nil {
		t.Fatal(err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.BagQty(r.EggItem) != 0 || len(s.KitchenJobs()) != 1 || s.Economy.TransactionSeq != 1 {
		t.Fatal("town save", err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("return")
	}
	s.Advance(r.Day)
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.InTown() || len(s.KitchenJobs()) != 1 {
		t.Fatal("v1 kitchen", err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town")
	}
	s.Player = r.At(13, 24).Center()
	p, err = s.PreviewKitchenCollect(s.KitchenJobs()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(p); err != nil || s.BagQty(r.OmeletteItem) != 5 {
		t.Fatal("collect", err)
	}
	if err = s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	var order r.ResidentOrderOffer
	for _, o := range s.ResidentOffers() {
		if o.TemplateID == "hoa-omelette" {
			order = o
			break
		}
	}
	// Shared resident board rotates; no new independent guaranteed-order deck.
	for day := 0; order.ID == "" && day < 10; day++ {
		s.Advance(r.Day)
		if err = s.RefreshResidentOrders(); err != nil {
			t.Fatal(err)
		}
		for _, o := range s.ResidentOffers() {
			if o.TemplateID == "hoa-omelette" {
				order = o
				break
			}
		}
	}
	if order.ID == "" {
		t.Fatal("restaurant offer")
	}
	before := s.Coins
	ticket := s.BeginResidentDelivery(order.ID)
	if ticket == nil {
		t.Fatal("quote")
	}
	if _, err = s.CommitResidentDelivery(ticket); err != nil || s.BagQty(r.OmeletteItem) != 4 || s.Coins != before+order.RewardCoins {
		t.Fatal("restaurant order", err)
	}
	if _, err = s.CommitResidentDelivery(ticket); err == nil {
		t.Fatal("replay")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.BagQty(r.OmeletteItem) != 4 || s.Economy.TransactionSeq != 3 || len(s.KitchenJobs()) != 0 || s.Coins != before+order.RewardCoins || s.BeginResidentDelivery(order.ID) != nil {
		t.Fatal("reload", err)
	}
}

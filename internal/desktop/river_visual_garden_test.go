package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestOriginalFXGardenV5NoFalseDiscovery(t *testing.T) {
	activateGardenBoardForTest(t)
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("affinity-receipt"); err != nil {
		t.Fatal(err)
	}
	if g.s.Version != r.AffinitySaveVersion || g.s.ResidentAffinityScore("lien") == 0 {
		t.Fatal("real affinity V4 fixture")
	}
	g.closeAffinity(false)
	s := g.s
	s.Player = r.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != r.KitchenChef {
		t.Fatal("meet Chef", id)
	}
	s.Player = r.At(13, 24).Center()
	if !g.openKitchen() {
		t.Fatal("open kitchen")
	}
	if s.BagQty(r.EggItem) < 2 {
		s.Economy.Bag[r.EggItem] = 2
	}
	g.kitchenActivate(kitchenStart)
	g.kitchenActivate(kitchenConfirm)
	job := s.KitchenJobs()[0]
	s.Advance(job.ReadyMinute - s.Minutes)
	b := g.beginOriginalFX(true)
	g.kitchenActivate(kitchenCollect)
	g.endOriginalFX(b, true)
	b = g.beginOriginalFX(true)
	g.kitchenActivate(kitchenConfirm)
	g.endOriginalFX(b, true)
	if s.Collection == nil || s.Collection.Discoveries["food.omelette"].Quantity != 1 || g.originalFX.discoveryLife != 30 {
		t.Fatal("genuine meal discovery didn't trigger")
	}
	g.closeKitchen()
	s.Wood = 30
	s.Coins = 200
	s.Economy.Bag[r.StoneItem] = 10
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 8
	if err := g.gardenQABoard(); err != nil {
		t.Fatal(err)
	}
	b = g.beginOriginalFX(true)
	if g.originalFX.discoveryLife != 0 || g.originalFXScope() != "" || g.originalSteamActive() {
		t.Fatal("garden overlay retained previous meal cue")
	}
	g.endOriginalFX(b, true)
	affinity, _ := json.Marshal(s.Economy.Affinity)
	journal, _ := json.Marshal(s.Collection)
	seq := s.Economy.TransactionSeq
	for i := 0; i < 4; i++ {
		b = g.beginOriginalFX(true)
		if err := g.gardenQADonate(i, true); err != nil {
			t.Fatal(err)
		}
		g.endOriginalFX(b, true)
		if g.originalFX.discoveryLife != 0 || s.Version != r.GardenSaveVersion || s.Economy.TransactionSeq != seq+uint64(i+1) {
			t.Fatal("gift or donation mistaken for discovery", i)
		}
	}
	g.closeGardenBoard()
	s.Advance(s.CommunityGardenView().ReadyMinute - s.Minutes)
	if err := g.gardenQABoard(); err != nil {
		t.Fatal(err)
	}
	b = g.beginOriginalFX(true)
	if err := g.gardenQAClick(gardenClaim); err != nil {
		t.Fatal(err)
	}
	g.endOriginalFX(b, true)
	beforeSeeds := s.BagQty(r.SeedItem(r.CropWheat))
	b = g.beginOriginalFX(true)
	if err := g.gardenQAClick(gardenConfirm); err != nil {
		t.Fatal(err)
	}
	g.endOriginalFX(b, true)
	if g.originalFX.discoveryLife != 0 || s.BagQty(r.SeedItem(r.CropWheat)) <= beforeSeeds || s.Version != r.GardenSaveVersion || s.Economy.TransactionSeq != seq+5 || s.CommunityGardenView().ClaimReady {
		t.Fatal("actual V5 reward claim")
	}
	g.closeGardenBoard()
	p := filepath.Join(t.TempDir(), "garden-v5.json")
	if err := save.SaveRiver(p, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := save.OpenRiver(p)
	if err != nil {
		t.Fatal(err)
	}
	b = g.beginOriginalFX(true)
	g.s = loaded
	g.endOriginalFX(b, true)
	a2, _ := json.Marshal(loaded.Economy.Affinity)
	j2, _ := json.Marshal(loaded.Collection)
	if !bytes.Equal(affinity, a2) || !bytes.Equal(journal, j2) || loaded.Version != r.GardenSaveVersion || loaded.CommunityGardenView().ClaimReady || g.originalFX.discoveryLife != 0 {
		t.Fatal("V5 reload changed affinity/journal or replayed cue")
	}
}

package save

import (
	"bytes"
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func gardenTown(t testing.TB, s *r.State) {
	t.Helper()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town entry")
	}
	s.Player = r.At(12, 13).Center()
	if s.NearbyVenue() != r.GardenBoardID {
		t.Fatal("synthetic board missing")
	}
}
func gardenLeave(t testing.TB, s *r.State) {
	t.Helper()
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("town exit")
	}
}
func gardenDonate(t testing.TB, s *r.State, k r.GardenMaterial, n int) {
	t.Helper()
	q, e := s.PreviewGardenDonate(k, n)
	if e != nil {
		t.Fatal(k, e)
	}
	if _, e = s.CommitGardenDonate(q); e != nil {
		t.Fatal(k, e)
	}
}

func TestRiverRecordCommunityGardenDesktopV1V2V3CAS(t *testing.T) {
	fx.Activate(t)
	path := filepath.Join(t.TempDir(), "garden.json")
	s, rev, e := OpenRiverObserved(path)
	if e != nil || s.Version != 1 || s.CommunityGarden != nil {
		t.Fatal(e)
	}
	s.Wood = 20
	s.Coins = 120
	s.Economy.Bag[r.StoneItem] = 8
	// Preserve a real harvest discovery, independent shipment and kitchen job.
	p := r.At(59, 94)
	s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1, Moist: 90}
	if s.Use(r.Reap, p, r.At(0, 1), 0) != 1 || s.Collection == nil || s.Collection.Cursor != 1 {
		t.Fatal("actual harvest journal")
	}
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 6
	s.Economy.Bag[r.EggItem] = 3
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("shipping")
	}
	journal, _ := json.Marshal(s.Collection)
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || s.Version != 1 || s.CommunityGarden != nil {
		t.Fatal("legacy invented project", e)
	}
	gardenTown(t, s)
	s.Player = r.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != r.KitchenChef {
		t.Fatal("chef", id)
	}
	s.Player = r.At(13, 24).Center()
	kitchen, e := s.PreviewKitchenStart(r.CookingOmelette, []r.FarmItem{r.EggItem}, 1)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitKitchen(kitchen); e != nil {
		t.Fatal(e)
	}
	s.Player = r.At(12, 13).Center()
	gardenDonate(t, s, r.GardenWood, 7)
	if s.Version != 2 || s.CommunityGarden.Donated.Wood != 7 {
		t.Fatal("partial v2")
	}
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || s.CommunityGarden.Phase != r.GardenFunding || s.CommunityGarden.Donated.Wood != 7 || s.Wood != 13 {
		t.Fatal("partial didn't reopen", e)
	}
	gardenDonate(t, s, r.GardenWood, 13)
	gardenDonate(t, s, r.GardenStone, 8)
	gardenDonate(t, s, r.GardenWheat, 6)
	gardenDonate(t, s, r.GardenCoins, 120)
	ready := s.CommunityGarden.ReadyMinute
	seq := s.Economy.TransactionSeq
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || s.CommunityGarden.Phase != r.GardenConstruction || s.CommunityGarden.ReadyMinute != ready || s.Economy.TransactionSeq != seq {
		t.Fatal("construction didn't reopen", e)
	}
	gardenLeave(t, s)
	s.Advance(ready - s.Minutes - 1)
	if s.CommunityGarden.Phase != r.GardenConstruction {
		t.Fatal("completed early")
	}
	s.Advance(1)
	if s.CommunityGarden.Phase != r.GardenCompleted || s.Economy.TransactionSeq != seq || s.CommunityGarden.InaugurationSeen || s.ShipQty(r.EggItem) != 0 || s.Coins != 5 || len(s.KitchenJobs()) != 1 {
		t.Fatal("completion emitted transaction or ceremony or changed shipping/kitchen")
	}
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || s.Version != 1 || !s.CommunityGardenView().InaugurationPending {
		t.Fatal("v1 completed save lost state", e)
	}
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() || s.Version != 3 || len(s.InteriorPlacements()) != 1 {
		t.Fatal("actual interior save")
	}
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || !s.InInterior() || s.Version != 3 || s.CommunityGarden.Phase != r.GardenCompleted {
		t.Fatal("v3 coexistence", e)
	}
	raw, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	store := &memoryRiverRecord{primary: raw}
	a, write, e := OpenRiverRecord(store)
	if e != nil {
		t.Fatal(e)
	}
	stale, staleWrite, e := OpenRiverRecord(store)
	if e != nil {
		t.Fatal(e)
	}
	if !a.LeaveInterior() {
		t.Fatal("exit interior")
	}
	gardenTown(t, a)
	if !a.MarkGardenInaugurationSeen() {
		t.Fatal("live marker")
	}
	q, e := a.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.CommitGardenClaim(q); e != nil {
		t.Fatal(e)
	}
	if e = write(a); e != nil {
		t.Fatal(e)
	}
	if e = staleWrite(stale); !errors.Is(e, ErrRiverSaveConflict) {
		t.Fatal("stale browser overwrite", e)
	}
	b, writeB, e := OpenRiverRecord(store)
	if e != nil || b.Version != 3 || b.InInterior() || !b.InTown() || !reflect.DeepEqual(a.CommunityGarden, b.CommunityGarden) || b.Economy.TransactionSeq != seq+1 || b.BagQty(r.SeedItem(r.CropWheat)) != 15 || b.CommunityGardenView().InaugurationPending || b.MarkGardenInaugurationSeen() {
		t.Fatal("browser v3 claim reload", e)
	}
	after, _ := json.Marshal(b.Collection)
	if !bytes.Equal(journal, after) {
		t.Fatal("garden changed journal")
	}
	if _, e = b.PreviewGardenClaim(); r.GardenReason(e) != r.GardenCooldown {
		t.Fatal("claim reloaded early", e)
	}
	if _, e = b.CommitGardenClaim(q); r.GardenReason(e) != r.GardenStale {
		t.Fatal("transient quote survived reload", e)
	}
	b.Advance(3 * r.Day)
	q, e = b.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.CommitGardenClaim(q); e != nil {
		t.Fatal(e)
	}
	if e = writeB(b); e != nil {
		t.Fatal(e)
	}
	c, _, e := OpenRiverRecord(store)
	if e != nil || c.BagQty(r.SeedItem(r.CropWheat)) != 18 || c.Economy.TransactionSeq != seq+2 {
		t.Fatal("second reward incorrect", e)
	}
	// The escrowed kitchen job can still be collected exactly once after
	// both garden claims, with only its own real journal event.
	c.Player = r.At(13, 24).Center()
	collect, e := c.PreviewKitchenCollect(c.KitchenJobs()[0].ID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.CommitKitchen(collect); e != nil || c.BagQty(r.OmeletteItem) != 1 || len(c.KitchenJobs()) != 0 {
		t.Fatal("kitchen collect", e)
	}
	if _, e = c.CommitKitchen(collect); e == nil {
		t.Fatal("kitchen duplicate")
	}
	if e = SaveRiverObserved(path, c, &rev); e != nil {
		t.Fatal(e)
	}
	d, e := OpenRiver(path)
	if e != nil || !reflect.DeepEqual(c.CommunityGarden, d.CommunityGarden) || d.Version != 3 || len(d.InteriorPlacements()) != 1 {
		t.Fatal("desktop roundtrip", e)
	}
}

func TestRiverRecordCommunityGardenMalformedProtected(t *testing.T) {
	fx.Activate(t)
	s := r.New()
	s.Wood = 20
	gardenTown(t, s)
	gardenDonate(t, s, r.GardenWood, 1)
	s.CommunityGarden.Donated.Wood = 21
	raw, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	store := &memoryRiverRecord{primary: raw}
	if a, w, e := OpenRiverRecord(store); a != nil || w != nil || !errors.Is(e, ErrProtected) || !bytes.Equal(raw, store.primary) {
		t.Fatal("malformed save overwritten", e)
	}
}

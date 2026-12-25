package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverRecordCommunityGardenV4CoexistenceAndStrictMax(t *testing.T) {
	fx.Activate(t)
	// Legacy v3 room with actual starter placement; then an actual v4
	// merchant gift + resident order through the same production seam.
	s := r.New()
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() || s.Version != r.InteriorSaveVersion || !s.LeaveInterior() {
		t.Fatal("real v3 room")
	}
	affinitySavePlay(t, s)
	if s.Version != r.AffinitySaveVersion || s.ResidentAffinityScore("lien") != 9 || s.CommunityGarden != nil {
		t.Fatal("v4 before garden")
	}
	s.Wood = 20
	s.Coins = 120
	s.Economy.Bag[r.StoneItem] = 8
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 6
	gardenLeave(t, s)
	if s.Version != r.AffinitySaveVersion {
		t.Fatal("farm downgrade")
	}
	gardenTown(t, s)
	beforeAffinity, e := json.Marshal(s.Economy.Affinity)
	if e != nil {
		t.Fatal(e)
	}
	seq := s.Economy.TransactionSeq
	legacy, _ := json.Marshal(s)
	store := &memoryRiverRecord{primary: legacy}
	live, write, e := OpenRiverRecord(store)
	if e != nil {
		t.Fatal(e)
	}
	stale, staleWrite, e := OpenRiverRecord(store)
	if e != nil {
		t.Fatal(e)
	}
	q, e := live.PreviewGardenDonate(r.GardenWood, 1)
	if e != nil || live.CommunityGarden != nil || live.Version != r.AffinitySaveVersion {
		t.Fatal("v4 preview", e)
	}
	q.Cancel()
	if _, e = live.CommitGardenDonate(q); r.GardenReason(e) != r.GardenStale || live.Version != r.AffinitySaveVersion || live.CommunityGarden != nil {
		t.Fatal("v4 cancel", e)
	}
	if v := live.CommunityGardenView(); v.Phase != r.GardenFunding || live.Version != r.AffinitySaveVersion {
		t.Fatal("board view changed version")
	}
	gardenDonate(t, live, r.GardenWood, 20)
	if live.Version != r.GardenSaveVersion || live.ResidentAffinityScore("lien") != 9 || live.Economy.TransactionSeq != seq+1 {
		t.Fatal("actual commit v5")
	}
	if e = write(live); e != nil {
		t.Fatal(e)
	}
	v5 := bytes.Clone(store.primary)
	if e = staleWrite(stale); !errors.Is(e, ErrRiverSaveConflict) || !bytes.Equal(v5, store.primary) {
		t.Fatal("stale v4 CAS", e)
	}
	for _, k := range []struct {
		material r.GardenMaterial
		n        int
	}{{r.GardenStone, 8}, {r.GardenWheat, 6}, {r.GardenCoins, 120}} {
		gardenDonate(t, live, k.material, k.n)
	}
	ready := live.CommunityGardenView().ReadyMinute
	gardenLeave(t, live)
	live.Advance(ready - live.Minutes)
	if live.Version != r.GardenSaveVersion || live.CommunityGardenView().Phase != r.GardenCompleted {
		t.Fatal("farm dawn v5")
	}
	live.Player = live.Objects[0].Door().Center()
	if !live.EnterInterior() || live.Version != r.GardenSaveVersion || !live.LeaveInterior() {
		t.Fatal("room v5")
	}
	gardenTown(t, live)
	if live.Version != r.GardenSaveVersion || live.ResidentAffinityScore("lien") != 9 {
		t.Fatal("town v5")
	}
	live.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
	if q, e := live.PreviewGardenClaim(); q != nil || r.GardenReason(e) != r.GardenBagFull {
		t.Fatal("full bag consumed claim", e)
	}
	live.Economy.Bag = map[r.FarmItem]int{r.StoneItem: (r.BagSlots - 1) * r.StackLimit}
	claim, e := live.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = live.CommitGardenClaim(claim); e != nil {
		t.Fatal(e)
	}
	afterAffinity, _ := json.Marshal(live.Economy.Affinity)
	if !bytes.Equal(beforeAffinity, afterAffinity) || live.Economy.TransactionSeq != seq+5 || live.BagQty(r.SeedItem(r.CropWheat)) != 3 {
		t.Fatal("garden changed affinity/duplicate receipt")
	}
	// A real talk after v5 must never downgrade to v4.
	affinitySaveCounter(t, live, "seed_shop")
	live.MeetResidentAtCounter()
	if live.Version != r.GardenSaveVersion || live.ResidentAffinityScore("lien") != 10 {
		t.Fatal("v5 talk downgrade")
	}
	if e = write(live); e != nil {
		t.Fatal(e)
	}
	final, _, e := OpenRiverRecord(store)
	if e != nil || final.Version != r.GardenSaveVersion || final.ResidentAffinityScore("lien") != 10 || final.CommunityGardenView().ClaimReady || len(final.InteriorPlacements()) != 1 {
		t.Fatal("v5 reopen", e)
	}
	for _, v := range []int{1, 2, 3, 4, 6} {
		final.Version = v
		bad, e := json.Marshal(final)
		if e != nil {
			t.Fatal(e)
		}
		m := &memoryRiverRecord{primary: bad}
		if a, w, e := OpenRiverRecord(m); a != nil || w != nil || !errors.Is(e, ErrProtected) || !bytes.Equal(bad, m.primary) {
			t.Fatal("mislabeled v5", v, e)
		}
	}
}

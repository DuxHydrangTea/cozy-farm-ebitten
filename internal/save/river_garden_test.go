package save

import (
	"bytes"
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	for i, p := range fx.RouteFromArrival {
		goal := r.At(p[0], p[1]).Center()
		if i == 0 && s.Player != goal {
			t.Fatal("unexpected arrival", s.Player)
		}
		for s.Player != goal {
			dx, dy := goal.X-s.Player.X, goal.Y-s.Player.Y
			dx = max(-2., min(2., dx))
			dy = max(-2., min(2., dy))
			old := s.Player
			s.Move(dx, dy)
			if s.Player == old {
				t.Fatal("garden walk blocked", p, s.Player)
			}
		}
	}
	if s.NearbyVenue() != r.GardenBoardID {
		t.Fatal("authored board missing")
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

func TestRiverRecordCommunityGardenDesktopV1V4V5CAS(t *testing.T) {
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
	s.Player = r.At(4, 43).Center()
	if s.Version != r.AffinitySaveVersion || s.CommunityGarden != nil || s.ResidentAffinityScore(r.KitchenChef) != 1 {
		t.Fatal("v4 kitchen state before garden")
	}
	affinity, err := json.Marshal(s.Economy.Affinity)
	if err != nil {
		t.Fatal(err)
	}
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || s.Version != r.AffinitySaveVersion || s.CommunityGarden != nil {
		t.Fatal("v4 reload", e)
	}
	gardenDonate(t, s, r.GardenWood, 7)
	if s.Version != r.GardenSaveVersion || s.CommunityGarden.Donated.Wood != 7 {
		t.Fatal("first contribution must protect v5")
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
	if e != nil || s.Version != r.GardenSaveVersion || !s.CommunityGardenView().InaugurationPending {
		t.Fatal("v5 farm completed save lost state", e)
	}
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() || s.Version != r.GardenSaveVersion || len(s.InteriorPlacements()) != 1 {
		t.Fatal("actual interior save")
	}
	if e = SaveRiverObserved(path, s, &rev); e != nil {
		t.Fatal(e)
	}
	s, rev, e = OpenRiverObserved(path)
	if e != nil || !s.InInterior() || s.Version != r.GardenSaveVersion || s.CommunityGarden.Phase != r.GardenCompleted {
		t.Fatal("v5 interior coexistence", e)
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
	if e != nil || b.Version != r.GardenSaveVersion || b.InInterior() || !b.InTown() || !reflect.DeepEqual(a.CommunityGarden, b.CommunityGarden) || b.Economy.TransactionSeq != seq+1 || b.BagQty(r.SeedItem(r.CropWheat)) != 15 || b.CommunityGardenView().InaugurationPending || b.MarkGardenInaugurationSeen() {
		t.Fatal("browser v5 claim reload", e)
	}
	after, _ := json.Marshal(b.Collection)
	if !bytes.Equal(journal, after) {
		t.Fatal("garden changed journal")
	}
	afterAffinity, _ := json.Marshal(b.Economy.Affinity)
	if !bytes.Equal(affinity, afterAffinity) {
		t.Fatal("garden modified prior affinity")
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
	if e != nil || !reflect.DeepEqual(c.CommunityGarden, d.CommunityGarden) || d.Version != r.GardenSaveVersion || len(d.InteriorPlacements()) != 1 {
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

func TestRiverRecordCommunityGardenUpgradeOnlyOnCommitAndDowngradeGate(t *testing.T) {
	fx.Activate(t)
	for _, version := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			s := r.New()
			s.Wood = 20
			switch version {
			case 2:
				gardenTown(t, s)
			case 3:
				s.Player = s.Objects[0].Door().Center()
				if !s.EnterInterior() {
					t.Fatal("new room")
				}
			}
			if s.Version != version || s.CommunityGarden != nil {
				t.Fatal("old version altered before admission")
			}
			raw, e := json.Marshal(s)
			if e != nil {
				t.Fatal(e)
			}
			store := &memoryRiverRecord{primary: raw}
			first, write, e := OpenRiverRecord(store)
			if e != nil {
				t.Fatal(e)
			}
			stale, oldWrite, e := OpenRiverRecord(store)
			if e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(t.TempDir(), "garden-version.json")
			if e = SaveRiver(path, s); e != nil {
				t.Fatal(e)
			}
			oldDesk, oldRev, e := OpenRiverObserved(path)
			if e != nil {
				t.Fatal(e)
			}
			desk, deskRev, e := OpenRiverObserved(path)
			if e != nil {
				t.Fatal(e)
			}
			toBoard := func(x *r.State) {
				if x.InInterior() {
					if !x.LeaveInterior() {
						t.Fatal("leave room")
					}
				}
				if !x.InTown() {
					gardenTown(t, x)
				}
				x.Player = r.At(4, 43).Center()
			}
			toBoard(first)
			expected := 2
			if version == 3 {
				expected = 3
			}
			for range 5 {
				first.CommunityGardenView()
			}
			if first.MarkGardenInaugurationSeen() || first.Version != expected || first.CommunityGarden != nil {
				t.Fatal("render or ceremony changed old version")
			}
			q, e := first.PreviewGardenDonate(r.GardenWood, 1)
			if e != nil || first.CommunityGarden != nil || first.Version != expected {
				t.Fatal("preview upgraded", e)
			}
			q.Cancel()
			if _, e = first.CommitGardenDonate(q); r.GardenReason(e) != r.GardenStale || first.Version != expected || first.CommunityGarden != nil {
				t.Fatal("cancel upgraded", e)
			}
			if _, e = first.PreviewGardenDonate(r.GardenWood, 21); r.GardenReason(e) != r.GardenOverNeed || first.Version != expected || first.CommunityGarden != nil {
				t.Fatal("rejected action upgraded", e)
			}
			gardenDonate(t, first, r.GardenWood, 1)
			if first.Version != r.GardenSaveVersion || first.Wood != 19 {
				t.Fatal("did not select v5 on real first contribution")
			}
			if e = write(first); e != nil {
				t.Fatal(e)
			}
			before := bytes.Clone(store.primary)
			if e = oldWrite(stale); !errors.Is(e, ErrRiverSaveConflict) || !bytes.Equal(before, store.primary) {
				t.Fatal("stale older tab overwrote v5", e)
			}
			toBoard(desk)
			gardenDonate(t, desk, r.GardenWood, 1)
			if e = SaveRiverObserved(path, desk, &deskRev); e != nil {
				t.Fatal(e)
			}
			beforeDesk, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			if e = SaveRiverObserved(path, oldDesk, &oldRev); !errors.Is(e, ErrRiverSaveConflict) {
				t.Fatal("old desktop writer overwrote v5", e)
			}
			afterDesk, e := os.ReadFile(path)
			if e != nil || !bytes.Equal(beforeDesk, afterDesk) {
				t.Fatal("stale disk write altered bytes", e)
			}
			// Strict v5 iff durable progress; reject unknown future and mislabeled
			// older formats. Never grant a writer or overwrite malformed bytes.
			var fields map[string]json.RawMessage
			if e = json.Unmarshal(before, &fields); e != nil {
				t.Fatal(e)
			}
			for _, invalid := range []int{1, 2, 3, 4, 6, 99} {
				fields["Version"], _ = json.Marshal(invalid)
				bad, _ := json.Marshal(fields)
				m := &memoryRiverRecord{primary: bad}
				if a, w, e := OpenRiverRecord(m); a != nil || w != nil || !errors.Is(e, ErrProtected) || !bytes.Equal(bad, m.primary) {
					t.Fatal("garden mislabeled as", invalid, e)
				}
			}
			fields["Version"], _ = json.Marshal(r.GardenSaveVersion)
			delete(fields, "communityGarden")
			bad, _ := json.Marshal(fields)
			m := &memoryRiverRecord{primary: bad}
			if a, w, e := OpenRiverRecord(m); a != nil || w != nil || !errors.Is(e, ErrProtected) || !bytes.Equal(bad, m.primary) {
				t.Fatal("v5 falsely claims durable garden", e)
			}
			// Travel both ways and indoor visit never discard v5, even before
			// funding has completed. Next valid save/reopen remains v5.
			live, w, e := OpenRiverRecord(store)
			if e != nil {
				t.Fatal(e)
			}
			gardenLeave(t, live)
			if live.Version != r.GardenSaveVersion {
				t.Fatal("farm exit downgraded")
			}
			live.Player = live.Objects[0].Door().Center()
			if !live.EnterInterior() || live.Version != r.GardenSaveVersion || !live.LeaveInterior() || live.Version != r.GardenSaveVersion {
				t.Fatal("interior visit downgraded")
			}
			gardenTown(t, live)
			if live.Version != r.GardenSaveVersion {
				t.Fatal("town reentry downgraded")
			}
			if e = w(live); e != nil {
				t.Fatal(e)
			}
			live, _, e = OpenRiverRecord(store)
			if e != nil || live.Version != r.GardenSaveVersion || live.CommunityGarden.Donated.Wood != 1 {
				t.Fatal("v5 roundtrip", e)
			}
		})
	}
}

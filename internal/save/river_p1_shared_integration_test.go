package save

import (
	"path/filepath"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// All three P1 features must share one durable wallet and serialized state.
func TestRiverP1SharedSaveAcrossDawn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p1-shared.json")
	s := r.New()
	mill := r.Object{Kind: r.Mill, Foot: r.At(58, 104)}
	s.Stock[r.Mill] = 1
	if why := s.Place(mill, -1, true); why != "" {
		t.Fatal(why)
	}
	i := s.Index(mill.Foot)
	s.Player = mill.Door().Center()
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 2
	s.Economy.Bag[r.ProduceItem(r.CropApple)] = 2
	for kind, crop := range []r.Crop{r.CropPurpleBerry, r.CropApple} {
		ticket, err := s.PreviewStationStart(i, kind, crop, 1)
		if err != nil {
			t.Fatal(err)
		}
		ev, err := s.CommitStationStart(i, ticket)
		if err != nil || ev.Sequence != uint64(kind+1) {
			t.Fatal(ev, err)
		}
	}
	jobs := s.ProcessingJobs(i)
	ore := r.At(59, 103)
	n, ok := s.SurfaceResourceAt(ore)
	if !ok {
		t.Fatal("ore")
	}
	for k := 0; k < 3; k++ {
		hit, ev := s.StrikeSurface(n)
		if k < 2 && (hit != r.ResourceHitDamaged || ev.Sequence != 0) || k == 2 && (hit != r.ResourceHitDepleted || ev.Sequence != 3) {
			t.Fatal(hit, ev)
		}
		n, _ = s.SurfaceResourceAt(ore)
	}
	south := r.At(64, 98)
	s.Player = south.Add(1, 0).Center()
	n, ok = s.SurfaceResourceAt(south)
	if !ok {
		t.Fatal("south ore")
	}
	if hit, ev := s.StrikeSurface(n); hit != r.ResourceHitDamaged || ev.Sequence != 0 {
		t.Fatal(hit, ev)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town entry")
	}
	residentSaveCounter(t, s, "seed_shop")
	if who, first := s.MeetResidentAtCounter(); who != "lien" || !first {
		t.Fatal(who, first)
	}
	if err := s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	o := s.ResidentOffers()[0]
	if !s.PinResidentOffer(o.ID, true) {
		t.Fatal("pin")
	}
	for _, need := range o.Needs {
		s.Economy.Bag[need.Item] += need.Quantity
	}
	residentSaveCounter(t, s, "produce_market")
	coins := s.Coins
	cancel := s.BeginResidentDelivery(o.ID)
	if cancel == nil {
		t.Fatal("delivery preview")
	}
	cancel.Cancel()
	if _, err := s.CommitResidentDelivery(cancel); err == nil || s.Economy.TransactionSeq != 3 || s.Coins != coins {
		t.Fatal("cancel paid")
	}
	deliver := s.BeginResidentDelivery(o.ID)
	ev, err := s.CommitResidentDelivery(deliver)
	if err != nil || ev.Sequence != 4 || s.Coins != coins+o.RewardCoins {
		t.Fatal(ev, err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(mill.Foot)
	if !s.InTown() || !reflect.DeepEqual(s.ProcessingJobs(i), jobs) || !s.ResidentOffers()[0].Fulfilled ||
		len(s.ResourceNodeDeltas) != 2 || s.BagQty(r.OreItem) != 2 || s.Economy.TransactionSeq != 4 {
		t.Fatal("away save lost P1 state")
	}
	if _, err = s.CommitResidentDelivery(deliver); err == nil {
		t.Fatal("replayed fulfilled order")
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("farm return")
	}
	s.Player = mill.Door().Center()
	dawn := 360 + 2*r.Day
	s.Advance(dawn - 1 - s.Minutes)
	if _, active := s.SurfaceResourceAt(ore); active {
		t.Fatal("early respawn")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(mill.Foot)
	if s.InTown() || s.Minutes != dawn-1 || !reflect.DeepEqual(s.ProcessingJobs(i), jobs) || len(s.ResourceNodeDeltas) != 2 {
		t.Fatal("farm reload lost pending state")
	}
	s.Advance(1)
	if n, active := s.SurfaceResourceAt(ore); !active || n.Remaining != 3 {
		t.Fatal("ore did not respawn at dawn", n)
	}
	if n, active := s.SurfaceResourceAt(south); !active || n.Remaining != 2 {
		t.Fatal("partial damage lost", n)
	}
	for k, item := range []r.FarmItem{r.BerryJamItem, r.FruitJuiceItem} {
		collect, err := s.PreviewStationCollect(i, jobs[k].ID)
		if err != nil {
			t.Fatal(err)
		}
		ev, err := s.CommitStationCollect(i, collect)
		if err != nil || ev.Sequence != uint64(5+k) || s.BagQty(item) != 1 {
			t.Fatal(ev, err)
		}
		if _, err = s.CommitStationCollect(i, collect); err == nil {
			t.Fatal("duplicate output")
		}
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("return to board")
	}
	residentSaveCounter(t, s, "produce_market")
	if s.BeginResidentDelivery(o.ID) != nil {
		t.Fatal("old fulfilled ID became payable")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.BagQty(r.BerryJamItem) != 1 || s.BagQty(r.FruitJuiceItem) != 1 || s.BagQty(r.OreItem) != 2 ||
		s.Coins != coins+o.RewardCoins || s.Economy.TransactionSeq != 6 || len(s.ProcessingJobs(s.Index(mill.Foot))) != 0 || len(s.ResourceNodeDeltas) != 1 {
		t.Fatal("P1 replay or lost state")
	}
}

// Exactly one free slot: the first successful output wins; the other remains
// pending until a slot really exists, including a reload between attempts.
func TestRiverP1MiningProcessingLastBagSlot(t *testing.T) {
	for _, jamFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "jam first", false: "ore first"}[jamFirst], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "slot.json")
			s := r.New()
			mill := r.Object{Kind: r.Mill, Foot: r.At(58, 104)}
			s.Stock[r.Mill] = 1
			if why := s.Place(mill, -1, true); why != "" {
				t.Fatal(why)
			}
			i := s.Index(mill.Foot)
			s.Player = mill.Door().Center()
			s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 2
			start, err := s.PreviewStationStart(i, 0, r.CropPurpleBerry, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitStationStart(i, start); err != nil {
				t.Fatal(err)
			}
			s.Advance(60)
			p := r.At(59, 103)
			n, _ := s.SurfaceResourceAt(p)
			for k := 0; k < 2; k++ {
				if hit, _ := s.StrikeSurface(n); hit != r.ResourceHitDamaged {
					t.Fatal(hit)
				}
				n, _ = s.SurfaceResourceAt(p)
			}
			s.Economy.Bag = map[r.FarmItem]int{r.RationItem: (r.BagSlots - 1) * r.StackLimit}
			if !s.CanCarry(r.BerryJamItem, 1) || !s.CanCarry(r.OreItem, 2) {
				t.Fatal("capacity fixture")
			}
			collect := func() bool {
				t.Helper()
				q, e := s.PreviewStationCollect(i, 1)
				if e != nil {
					return false
				}
				_, e = s.CommitStationCollect(i, q)
				return e == nil
			}
			mine := func() bool {
				n, ok := s.SurfaceResourceAt(p)
				if !ok {
					return false
				}
				hit, ev := s.StrikeSurface(n)
				if hit == r.ResourceHitRewardBlocked && ev.Sequence != 0 {
					t.Fatal("blocked mining emitted")
				}
				return hit == r.ResourceHitDepleted
			}
			first, second := mine, collect
			if jamFirst {
				first, second = collect, mine
			}
			if !first() {
				t.Fatal("first output blocked")
			}
			seq, coin, wood := s.Economy.TransactionSeq, s.Coins, s.Wood
			bag := map[r.FarmItem]int{}
			for item, n := range s.Economy.Bag {
				bag[item] = n
			}
			deltas := append([]r.ResourceNodeState(nil), s.ResourceNodeDeltas...)
			jobs := s.ProcessingJobs(i)
			if second() || s.Economy.TransactionSeq != seq || s.Coins != coin || s.Wood != wood ||
				!reflect.DeepEqual(bag, s.Economy.Bag) || !reflect.DeepEqual(deltas, s.ResourceNodeDeltas) || !reflect.DeepEqual(jobs, s.ProcessingJobs(i)) {
				t.Fatal("loser mutated state")
			}
			s.Economy.Bag[r.RationItem] -= r.StackLimit
			if err = SaveRiver(path, s); err != nil {
				t.Fatal(err)
			}
			s, err = OpenRiver(path)
			if err != nil {
				t.Fatal(err)
			}
			i = s.Index(mill.Foot)
			if !second() || second() || s.Economy.TransactionSeq != seq+1 || s.BagQty(r.OreItem) != 2 || s.BagQty(r.BerryJamItem) != 1 || len(s.ProcessingJobs(i)) != 0 {
				t.Fatal("retry lost or duplicated output")
			}
		})
	}
}

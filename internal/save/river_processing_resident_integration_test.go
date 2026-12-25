package save

import (
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// Exercise a single durable wallet, offer book and station queue across both
// map versions. A canceled/reloaded ticket must never spend or pay twice.
func TestResidentDeliveryAndProcessingSharedSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integrated.json")
	s := r.New()
	s.Stock[r.Mill] = 1
	i := -1
	for row := 53; row <= 76 && i < 0; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: r.Mill, Foot: r.At(row, col)}
			if s.Fits(o.Door().Center()) && s.Place(o, -1, false) == "" && s.Place(o, -1, true) == "" {
				i = s.Index(o.Foot)
				s.Player = o.Door().Center()
				break
			}
		}
	}
	if i < 0 {
		t.Fatal("no valid mill")
	}
	foot, door := s.Objects[i].Foot, s.Player
	apple := r.ProduceItem(r.CropApple)
	s.Economy.Bag[apple] = 4
	start, err := s.PreviewStationStart(i, 1, r.CropApple, 1)
	if err != nil {
		t.Fatal(err)
	}
	start.Cancel()
	if _, err = s.CommitStationStart(i, start); err == nil {
		t.Fatal("canceled start committed")
	}
	for j := 0; j < 2; j++ {
		start, err = s.PreviewStationStart(i, 1, r.CropApple, 1)
		if err != nil {
			t.Fatal(err)
		}
		ev, err := s.CommitStationStart(i, start)
		if err != nil || ev.Sequence != uint64(j+1) {
			t.Fatal("station start", ev, err)
		}
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("portal")
	}
	residentSaveCounter(t, s, "seed_shop")
	if id, first := s.MeetResidentAtCounter(); id != "lien" || !first {
		t.Fatal("meeting")
	}
	if err = s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	offers := s.ResidentOffers()
	if len(offers) != 1 {
		t.Fatal("offer", offers)
	}
	o := offers[0]
	if !s.PinResidentOffer(o.ID, true) {
		t.Fatal("pin")
	}
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] += n.Quantity
	}
	residentSaveCounter(t, s, "produce_market")
	coins := s.Coins
	canceled := s.BeginResidentDelivery(o.ID)
	if canceled == nil {
		t.Fatal("ready delivery")
	}
	canceled.Cancel()
	if _, err = s.CommitResidentDelivery(canceled); err == nil || s.Coins != coins || s.Economy.TransactionSeq != 2 {
		t.Fatal("canceled delivery mutated state", err)
	}
	deliver := s.BeginResidentDelivery(o.ID)
	ev, err := s.CommitResidentDelivery(deliver)
	if err != nil || ev.Sequence != 3 || s.Coins != coins+o.RewardCoins {
		t.Fatal("delivery", ev, err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(foot)
	jobs := s.ProcessingJobs(i)
	if !s.InTown() || len(jobs) != 2 || !s.ResidentOffers()[0].Fulfilled || s.BeginResidentDelivery(o.ID) != nil || s.Economy.TransactionSeq != 3 {
		t.Fatal("town reload lost queue or order", jobs)
	}
	if _, err = s.CommitResidentDelivery(deliver); err == nil {
		t.Fatal("delivery replay")
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("farm return")
	}
	s.Player = door
	s.Advance(90)
	collect, err := s.PreviewStationCollect(i, jobs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	ev, err = s.CommitStationCollect(i, collect)
	if err != nil || ev.Sequence != 4 || s.BagQty(r.FruitJuiceItem) != 1 {
		t.Fatal("collect", ev, err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(foot)
	if s.InTown() || len(s.ProcessingJobs(i)) != 1 || s.ProcessingJobs(i)[0].ID != jobs[1].ID ||
		!s.ResidentOffers()[0].Fulfilled || s.BagQty(r.FruitJuiceItem) != 1 || s.Coins != coins+o.RewardCoins || s.Economy.TransactionSeq != 4 {
		t.Fatal("farm reload lost fulfilled order, queue or claimed output")
	}
	if _, err = s.CommitStationCollect(i, collect); err == nil {
		t.Fatal("collect replay")
	}
	fresh, err := s.PreviewStationCollect(i, jobs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	ev, err = s.CommitStationCollect(i, fresh)
	if err != nil || ev.Sequence != 5 || len(s.ProcessingJobs(i)) != 0 || s.BagQty(r.FruitJuiceItem) != 2 || s.Coins != coins+o.RewardCoins {
		t.Fatal("second collect", ev, err)
	}
}

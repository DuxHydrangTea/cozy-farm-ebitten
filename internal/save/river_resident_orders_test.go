package save

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func residentSaveCounter(t *testing.T, s *r.State, service string) {
	t.Helper()
	for _, f := range rc.Active().Town.Fixtures {
		if f.Service == service && f.Approach != nil {
			s.Player = r.At(f.Approach[0], f.Approach[1]).Center()
			if s.NearbyTownService() != service {
				t.Fatal("counter")
			}
			return
		}
	}
	t.Fatal("missing counter")
}
func TestResidentOrdersSaveV1V2PinDawnAndReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resident-v1.json")
	s := r.New()
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("residentOrders")) {
		t.Fatal("old optional record present", err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Economy.ResidentOrders != nil || s.Coins != 100 {
		t.Fatal("legacy default", err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("portal")
	}
	residentSaveCounter(t, s, "seed_shop")
	if id, first := s.MeetResidentAtCounter(); id != "lien" || !first {
		t.Fatal("actual meeting")
	}
	if err := s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	offers := s.ResidentOffers()
	if len(offers) != 1 {
		t.Fatal("no offer")
	}
	o := offers[0]
	if !s.PinResidentOffer(o.ID, true) {
		t.Fatal("pin")
	}
	pin := s.ResidentOffers()[0]
	for _, n := range o.Needs {
		s.Economy.Bag[n.Item] = n.Quantity
	}
	residentSaveCounter(t, s, "produce_market")
	s.Advance(r.Day - 1)
	oldTicket := s.BeginResidentDelivery(o.ID)
	if oldTicket == nil {
		t.Fatal("ticket before save")
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || !s.InTown() || s.Version != r.AffinitySaveVersion || !s.ResidentMet("lien") || !reflect.DeepEqual(s.ResidentOffers()[0], pin) {
		t.Fatal("town pinned reload", err)
	}
	if _, err := s.CommitResidentDelivery(oldTicket); err == nil {
		t.Fatal("ticket survived reload")
	}
	s.Advance(1)
	if !reflect.DeepEqual(s.ResidentOffers()[0], pin) {
		t.Fatal("pin rotated at dawn")
	}
	coins := s.Coins
	d := s.BeginResidentDelivery(o.ID)
	if d == nil {
		t.Fatal("pinned quote after dawn")
	}
	ev, err := s.CommitResidentDelivery(d)
	if err != nil || ev.Sequence != 1 || ev.Transaction.SourceID != o.ID || s.Coins != coins+o.RewardCoins || !s.ResidentOffers()[0].Fulfilled {
		t.Fatal(ev, err)
	}
	// Persist after actual transaction + fulfilled flag and reload in town.
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Economy.TransactionSeq != 1 || s.BeginResidentDelivery(o.ID) != nil || s.Coins != coins+o.RewardCoins {
		t.Fatal("replayed town delivery", err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("return")
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Version != r.AffinitySaveVersion || s.InTown() || !s.ResidentMet("lien") || !s.ResidentOffers()[0].Fulfilled || s.Economy.TransactionSeq != 1 {
		t.Fatal("farm roundtrip", err)
	}
	if !s.LocalOrder().Available {
		t.Fatal("legacy order changed")
	}
}

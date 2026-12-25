package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func affinitySaveCounter(t *testing.T, s *r.State, service string) {
	t.Helper()
	for _, f := range rc.Active().Town.Fixtures {
		if f.Service == service && f.Approach != nil {
			s.Player = r.At(f.Approach[0], f.Approach[1]).Center()
			if s.NearbyTownService() != service {
				t.Fatal("wrong counter")
			}
			return
		}
	}
	t.Fatal("missing counter")
}
func affinitySavePlay(t *testing.T, s *r.State) {
	t.Helper()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("travel")
	}
	affinitySaveCounter(t, s, "seed_shop")
	if id, _ := s.MeetResidentAtCounter(); id != "lien" {
		t.Fatal("real merchant", id)
	}
	if err := s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	o := s.ResidentOffers()[0]
	item := r.ProduceItem(r.CropCarrot)
	s.Economy.Bag[item] = 3
	ticket, err := s.PreviewAffinityGift("lien", item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rec, err := s.CommitAffinityGift(ticket, 0); err != nil || rec.After != 6 {
		t.Fatal(rec, err)
	}
	affinitySaveCounter(t, s, "produce_market")
	for _, need := range o.Needs {
		s.Economy.Bag[need.Item] += need.Quantity
	}
	d := s.BeginResidentDelivery(o.ID)
	if _, err = s.CommitResidentDelivery(d); err != nil {
		t.Fatal(err)
	}
	if v := s.ResidentAffinity("lien", 0); v.Score != 9 || !v.GiftToday || !v.TalkToday {
		t.Fatal(v)
	}
}
func TestRiverAffinityDesktopLegacyDawnV4(t *testing.T) {
	path := filepath.Join(t.TempDir(), "affinity.json")
	s := r.New()
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err := OpenRiver(path)
	if err != nil || s.Economy.Affinity != nil {
		t.Fatal("legacy", err)
	}
	affinitySavePlay(t, s)
	seq := s.Economy.TransactionSeq
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Version != r.AffinitySaveVersion || s.ResidentAffinity("lien", 0).Score != 9 || s.Economy.TransactionSeq != seq {
		t.Fatal("v4 town reload", err)
	}
	affinitySaveCounter(t, s, "seed_shop")
	s.MeetResidentAtCounter()
	if _, err = s.PreviewAffinityGift("lien", r.ProduceItem(r.CropCarrot), 0); !errors.Is(err, r.ErrAffinityDaily) {
		t.Fatal(err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("exit")
	}
	s.Advance(r.Day)
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() {
		t.Fatal("room")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.Version != r.AffinitySaveVersion || !s.InInterior() || s.ResidentAffinity("lien", 0).Score != 9 || s.ResidentAffinity("lien", 0).GiftToday {
		t.Fatal("v4 interior dawn reload", err)
	}
	if s.Economy.TransactionSeq != seq {
		t.Fatal("reload replayed event")
	}
	if !s.LeaveInterior() {
		t.Fatal("leave")
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town")
	}
	affinitySaveCounter(t, s, "seed_shop")
	s.MeetResidentAtCounter()
	if v := s.ResidentAffinity("lien", 0); v.Score != 10 || !v.TalkToday || v.GiftToday {
		t.Fatal(v)
	}
}
func TestRiverAffinityBrowserCAS(t *testing.T) {
	m := &memoryRiverRecord{}
	s, write, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	old, stale, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	affinitySavePlay(t, s)
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	observed := bytes.Clone(m.primary)
	if err = stale(old); !errors.Is(err, ErrRiverSaveConflict) || !bytes.Equal(observed, m.primary) {
		t.Fatal("stale tab overrode gift", err)
	}
	s, _, err = OpenRiverRecord(m)
	if err != nil || s.ResidentAffinity("lien", 0).Score != 9 || s.Economy.Affinity.LastOrderSequence != s.Economy.TransactionSeq {
		t.Fatal("browser re-open", err)
	}
}

// Old versions remain intentionally openable with no affinity history.
// No action may manufacture v4 just by decoding, inspecting or previewing.
func TestRiverAffinityLegacyZoneVersionsAndStrictGuard(t *testing.T) {
	for _, version := range []int{1, 2, 3} {
		s := r.New()
		if version == 2 {
			s.Player = r.FarmTownGate().Center()
			if !s.TryTravel() {
				t.Fatal("town")
			}
		}
		if version == 3 {
			s.Player = s.Objects[0].Door().Center()
			if !s.EnterInterior() {
				t.Fatal("interior")
			}
		}
		path := filepath.Join(t.TempDir(), "legacy.json")
		if s.Version != version || s.Economy.Affinity != nil {
			t.Fatal("legacy fixture", s.Version)
		}
		if err := SaveRiver(path, s); err != nil {
			t.Fatal(err)
		}
		s, err := OpenRiver(path)
		if err != nil || s.Version != version || s.Economy.Affinity != nil || s.ResidentAffinity("lien", 0).Score != 0 {
			t.Fatal("legacy read", version, err)
		}
		if _, err = s.PreviewAffinityGift("lien", r.EggItem, 0); err == nil || s.Version != version || s.Economy.Affinity != nil {
			t.Fatal("preview bumped version")
		}
		s.Version = r.AffinitySaveVersion
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = OpenRiver(path); err == nil {
			t.Fatal("v4 without state", version)
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(raw, after) {
			t.Fatal("read overwrote invalid save")
		}
	}
	s := r.New()
	affinitySavePlay(t, s)
	for _, badVersion := range []int{1, 2, 3, 5} {
		s.Version = badVersion
		path := filepath.Join(t.TempDir(), "affinity-bad.json")
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = OpenRiver(path); err == nil {
			t.Fatal("durable affinity accepted at wrong version", badVersion)
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(raw, after) {
			t.Fatal("rewrote invalid version")
		}
	}
}

// A genuine legacy known resident does not imply past affection; the first
// actual order in the upgraded game awards only +3 and bumps version once.
func TestRiverAffinityLegacyMetDoesNotBackfillOrderBumpsV4(t *testing.T) {
	s := r.New()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town")
	}
	affinitySaveCounter(t, s, "seed_shop")
	s.MeetResidentAtCounter()
	// Recreate the prior version's actual meeting record, which never contained affinity.
	s.Economy.Affinity = nil
	s.Version = 2
	path := filepath.Join(t.TempDir(), "legacy-met.json")
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err := OpenRiver(path)
	if err != nil || s.Version != 2 || !s.ResidentMet("lien") || s.ResidentAffinity("lien", 0).Score != 0 {
		t.Fatal(err)
	}
	if err = s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	o := s.ResidentOffers()[0]
	for _, need := range o.Needs {
		s.Economy.Bag[need.Item] = need.Quantity
	}
	affinitySaveCounter(t, s, "produce_market")
	d := s.BeginResidentDelivery(o.ID)
	if d == nil || s.Version != 2 || s.Economy.Affinity != nil {
		t.Fatal("preview created affinity")
	}
	if _, err = s.CommitResidentDelivery(d); err != nil {
		t.Fatal(err)
	}
	if s.Version != r.AffinitySaveVersion || s.ResidentAffinity("lien", 0).Score != 3 {
		t.Fatal("real order failed to bump")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.ResidentAffinity("lien", 0).Score != 3 {
		t.Fatal("reload replay", err)
	}
}

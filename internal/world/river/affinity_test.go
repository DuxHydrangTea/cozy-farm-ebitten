package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func affinityAtCounter(t *testing.T, s *State, id string) {
	t.Helper()
	service := "seed_shop"
	if id == "hai" {
		service = "produce_market"
	}
	residentCounter(t, s, service)
	if got := s.NearbyAffinityResident(0); got != id {
		t.Fatalf("counter got %s want %s", got, id)
	}
}
func affinityAtActor(t *testing.T, s *State, id string) {
	t.Helper()
	pos, ok := s.AffinityResidentPosition(id, 0)
	if !ok {
		t.Fatalf("actor %s not present", id)
	}
	cell := Locate(pos)
	for _, d := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		s.Player = cell.Add(d[0], d[1]).Center()
		if s.NearbyAffinityResident(0) == id {
			return
		}
	}
	t.Fatalf("no accessible stance for %s", id)
}
func affinitySnapshot(t *testing.T, s *State) []byte {
	t.Helper()
	b, err := json.Marshal(s.Economy)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestAffinityAllEightRealActorsNoViewMutation(t *testing.T) {
	s := lifeTown(t)
	s.Minutes = 720
	for _, p := range AffinityProfiles() {
		if p.ID == "lien" || p.ID == "hai" {
			affinityAtCounter(t, s, p.ID)
		} else {
			affinityAtActor(t, s, p.ID)
		}
		before := affinitySnapshot(t, s)
		v := s.ResidentAffinity(p.ID, 0)
		if v.ID != p.ID || v.Met || v.Score != 0 || len(v.Likes) != 0 || !v.Nearby {
			t.Fatal("unmet view", v)
		}
		if !bytes.Equal(before, affinitySnapshot(t, s)) {
			t.Fatal("view mutated")
		}
		var got string
		if p.ID == "lien" || p.ID == "hai" {
			got, _ = s.MeetResidentAtCounter()
		} else {
			got, _ = s.GreetResident(0)
		}
		if got != p.ID {
			t.Fatal("wrong real greeting", got, p.ID)
		}
		v = s.ResidentAffinity(p.ID, 0)
		if v.Score != 1 || !v.Met || !v.TalkToday || len(v.Likes) != 2 {
			t.Fatal(v)
		}
		for _, item := range v.Likes {
			if AffinityGiftValue(p.ID, item) != 5 {
				t.Fatal("invalid liked item", item)
			}
		}
		v.Likes[0] = RationItem
		if AffinityGiftValue(p.ID, p.Likes[0]) != 5 {
			t.Fatal("mutated profile")
		}
		if p.ID == "lien" || p.ID == "hai" {
			s.MeetResidentAtCounter()
		} else {
			s.GreetResident(0)
		}
		if s.ResidentAffinity(p.ID, 0).Score != 1 {
			t.Fatal("duplicate talk", p.ID)
		}
	}
	if len(s.Economy.Affinity.Residents) != 8 || s.Economy.TransactionSeq != 0 {
		t.Fatal("greeting consumed economic event")
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}
func TestAffinityGiftPreviewCancelStaleAndDawn(t *testing.T) {
	s := lifeTown(t)
	s.Minutes = 5*60 + 59
	affinityAtCounter(t, s, "lien")
	s.MeetResidentAtCounter()
	item := ProduceItem(CropCarrot)
	s.Economy.Bag[item] = 5
	coins := s.Coins
	before := affinitySnapshot(t, s)
	for _, item := range []FarmItem{RationItem, StoneItem, LegacyItem, SeedItem(CropWheat), FarmItem(-1)} {
		if _, err := s.PreviewAffinityGift("lien", item, 0); !errors.Is(err, ErrAffinityInvalid) {
			t.Fatal("invalid gift", item, err)
		}
	}
	if _, err := s.PreviewAffinityGift("hai", item, 0); !errors.Is(err, ErrAffinityUnmet) {
		t.Fatal("unmet", err)
	}
	if _, err := s.PreviewAffinityGift("lien", EggItem, 0); !errors.Is(err, ErrEconomyInput) {
		t.Fatal("missing", err)
	}
	ticket, err := s.PreviewAffinityGift("lien", item, 0)
	if err != nil {
		t.Fatal(err)
	}
	q := ticket.Quote()
	if q.Gain != 5 || q.Before != 1 || q.After != 6 || q.Owned != 5 || !q.Liked {
		t.Fatal(q)
	}
	ticket.Cancel()
	if _, err = s.CommitAffinityGift(ticket, 0); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("canceled", err)
	}
	if !bytes.Equal(before, affinitySnapshot(t, s)) {
		t.Fatal("preview/cancel mutated")
	}
	ticket, _ = s.PreviewAffinityGift("lien", item, 0)
	s.Player = TownExit().Center()
	if _, err = s.CommitAffinityGift(ticket, 0); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("moved out", err)
	}
	affinityAtCounter(t, s, "lien")
	ticket, _ = s.PreviewAffinityGift("lien", item, 0)
	copyTicket := *ticket
	receipt, err := s.CommitAffinityGift(ticket, 0)
	if err != nil || receipt.After != 6 || receipt.Event.Sequence != 1 || receipt.Event.Transaction.SourceID != "gift:lien:-1" || s.BagQty(item) != 4 || s.Coins != coins {
		t.Fatal(receipt, err)
	}
	if _, err = s.CommitAffinityGift(&copyTicket, 0); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("duplicate ticket", err)
	}
	if _, err = s.PreviewAffinityGift("lien", item, 0); !errors.Is(err, ErrAffinityDaily) {
		t.Fatal("daily gift", err)
	}
	s.Advance(1)
	affinityAtCounter(t, s, "lien")
	s.MeetResidentAtCounter()
	if v := s.ResidentAffinity("lien", 0); v.Score != 7 || !v.TalkToday || v.GiftToday {
		t.Fatal("dawn boundary", v)
	}
	s.Economy.Bag[EggItem] = 1
	ticket, err = s.PreviewAffinityGift("lien", EggItem, 0)
	if err != nil || ticket.Quote().Gain != 2 {
		t.Fatal("neutral", err)
	}
	s.Advance(1)
	if _, err = s.CommitAffinityGift(ticket, 0); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("old minute", err)
	}
	affinityAtCounter(t, s, "lien")
	ticket, err = s.PreviewAffinityGift("lien", EggItem, 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Economy.Bag[RationItem]++
	if _, err = s.CommitAffinityGift(ticket, 0); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("changed bag", err)
	}
	ticket, err = s.PreviewAffinityGift("lien", EggItem, 0)
	if err != nil {
		t.Fatal(err)
	}
	other := lifeTown(t)
	if _, err = other.CommitAffinityGift(ticket, 0); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("wrong owner", err)
	}
	ticket, _ = s.PreviewAffinityGift("lien", EggItem, 0)
	receipt, err = s.CommitAffinityGift(ticket, 0)
	if err != nil || receipt.After != 9 || s.BagQty(EggItem) != 0 {
		t.Fatal(receipt, err)
	}
	if err = s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}
func TestAffinityActualOrderCursorAndStories(t *testing.T) {
	s, o := residentStateOffer(t)
	// Fixture at one point under first threshold; actual order triggers first story.
	p := s.Economy.Affinity.Residents[o.ResidentID]
	p.Score = 24
	s.putAffinityRecord(o.ResidentID, p)
	if s.ReadAffinityStory(o.ResidentID, 0) || s.ResidentAffinity(o.ResidentID, 0).Stories[0].Text != "" {
		t.Fatal("locked story")
	}
	d := s.BeginResidentDelivery(o.ID)
	ev, err := s.CommitResidentDelivery(d)
	if err != nil {
		t.Fatal(err)
	}
	v := s.ResidentAffinity(o.ResidentID, 0)
	if v.Score != 27 || !v.Stories[0].Unlocked || v.Stories[0].Seen || v.Stories[0].Text == "" || s.Economy.Affinity.LastOrderSequence != ev.Sequence {
		t.Fatal(v)
	}
	s.applyAffinityOrder(ResidentOrderFulfilled{OfferID: o.ID, ResidentID: o.ResidentID}, ev)
	if s.ResidentAffinity(o.ResidentID, 0).Score != 27 {
		t.Fatal("duplicate event")
	}
	if !s.ReadAffinityStory(o.ResidentID, 0) || !s.ResidentAffinity(o.ResidentID, 0).Stories[0].Seen || s.ReadAffinityStory(o.ResidentID, 1) {
		t.Fatal("story view state")
	}
	if s.Economy.TransactionSeq != ev.Sequence {
		t.Fatal("story awarded economy")
	}
	p = s.affinityRecord(o.ResidentID)
	p.Score = 99
	s.putAffinityRecord(o.ResidentID, p)
	affinityAtCounter(t, s, o.ResidentID)
	item := ProduceItem(CropCarrot)
	s.Economy.Bag[item] = 2
	ticket, err := s.PreviewAffinityGift(o.ResidentID, item, 0)
	if err != nil || ticket.Quote().Gain != 1 {
		t.Fatal(err)
	}
	receipt, err := s.CommitAffinityGift(ticket, 0)
	if err != nil || receipt.After != 100 || receipt.NewStories != 8 {
		t.Fatal(receipt, err)
	}
	if _, err = s.PreviewAffinityGift(o.ResidentID, item, 0); !errors.Is(err, ErrAffinityMax) || s.BagQty(item) != 1 {
		t.Fatal("cap waste", err)
	}
	if err = s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}
func TestAffinityInvalidSnapshotAndLegacy(t *testing.T) {
	s := lifeTown(t)
	s.Minutes = 720
	affinityAtCounter(t, s, "lien")
	s.MeetResidentAtCounter()
	s.Economy.Affinity = nil // older save knew the resident, not affinity
	v := s.ResidentAffinity("lien", 0)
	if !v.Met || v.Score != 0 || s.Economy.Affinity != nil {
		t.Fatal("retroactive history", v)
	}
	for _, rec := range []AffinityRecord{{Score: -1}, {Score: 101}, {Score: 24, StoriesSeen: 1}, {Talked: true, LastTalkDay: 3}, {Gifted: true, LastGiftDay: -2}, {LastGiftDay: 1}} {
		s.Economy.Affinity = &AffinityProgress{Residents: map[string]AffinityRecord{"lien": rec}}
		if err := s.ValidateEconomy(); err == nil {
			t.Fatal("accepted", rec)
		}
	}
	s.Economy.Affinity = &AffinityProgress{Residents: map[string]AffinityRecord{"wrong": {Score: 1}}}
	if s.ValidateEconomy() == nil {
		t.Fatal("unknown resident")
	}
	s.Economy.Affinity = &AffinityProgress{Residents: map[string]AffinityRecord{"lien": {Score: 1}}, LastOrderSequence: 1}
	if s.ValidateEconomy() == nil {
		t.Fatal("future event cursor")
	}
}

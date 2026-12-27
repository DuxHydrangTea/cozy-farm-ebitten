package domain

import (
	"bytes"
	"context"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func socialTown(t *testing.T, s *r.State) {
	t.Helper()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town entry")
	}
}
func TestM2SocialGardenV12(t *testing.T) {
	s := decoded(t, fresh(t))
	s.Coins = 12000
	s.Wood = 20
	s.Economy.Bag[r.StoneItem] = 8
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 600
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "garden_donate", `{"material":"wheat","quantity":600}`, ErrInvalidAction)
	socialTown(t, s)
	s.Player = r.At(4, 43).Center()
	if !s.AtGardenCeremony() {
		t.Fatal("board fixture")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "garden_donate", `{"material":"wheat","quantity":601}`, ErrInvalidAction)
	rejectField(t, f, epoch, "garden_claim", "{}", ErrInvalidAction)
	for _, p := range []protocol.GardenDonatePayload{{Material: "wheat", Quantity: 600}, {Material: "stone", Quantity: 8}, {Material: "wood", Quantity: 20}, {Material: "coins", Quantity: 12000}} {
		var res Result
		f, res = action(t, f, epoch, "garden_donate", buildJSON(t, p))
		if res.Quantity != p.Quantity || res.Social.Material != p.Material {
			t.Fatal(res)
		}
	}
	s = decoded(t, f)
	if s.CommunityGarden.Phase != r.GardenConstruction || s.Coins != 0 || s.Wood != 0 || s.BagQty(r.StoneItem) != 0 || s.BagQty(r.ProduceItem(r.CropWheat)) != 0 {
		t.Fatal("donate", s.CommunityGarden)
	}
	rejectField(t, f, epoch, "garden_inauguration", "{}", ErrInvalidAction)
	ready := epoch.Add(time.Duration(s.CommunityGarden.ReadyMinute-s.Minutes) * time.Minute)
	for f.LastSimulatedAt.Before(ready) {
		next := f.LastSimulatedAt.Add(720 * time.Minute)
		if next.After(ready) {
			next = ready
		}
		sr, e := Sync(context.Background(), f, next)
		if e != nil {
			t.Fatal(e)
		}
		f = sr.Farm
	}
	s = decoded(t, f)
	if s.CommunityGarden.Phase != r.GardenCompleted {
		t.Fatal("not complete")
	}
	oldSeed := s.BagQty(r.SeedItem(r.CropWheat))
	far := decoded(t, f)
	far.Player = r.TownExit().Center()
	rejectField(t, fieldSnapshot(t, far), ready, "garden_inauguration", "{}", ErrInvalidAction)
	f, res := action(t, f, ready, "garden_inauguration", "{}")
	if !*res.Social.InaugurationSeen {
		t.Fatal(res)
	}
	rejectField(t, f, ready, "garden_inauguration", "{}", ErrInvalidAction)
	f, res = action(t, f, ready, "garden_claim", "{}")
	if res.Quantity != 3 || decoded(t, f).BagQty(r.SeedItem(r.CropWheat)) != oldSeed+3 {
		t.Fatal(res)
	}
	rejectField(t, f, ready, "garden_claim", "{}", ErrInvalidAction)
}
func TestM2SocialResidentGiftAndStory(t *testing.T) {
	s := decoded(t, fresh(t))
	socialTown(t, s)
	clock := socialClock(s)
	// Find a real public reachable actor pose, not a fabricated NPC.
	var id string
	for _, a := range r.AffinityProfiles() {
		if a.ID != "thao" && a.ID != "tu" && a.ID != "hoa" && a.ID != "lien" {
			continue
		}
		pos, ok := s.AffinityResidentPositionAt(a.ID, clock)
		if !ok {
			continue
		}
		for _, d := range []r.Cell{{Row: 0, Col: 1}, {Row: 0, Col: -1}, {Row: 1, Col: 0}, {Row: -1, Col: 0}} {
			s.Player = r.At(r.Locate(pos).Row+d.Row, r.Locate(pos).Col+d.Col).Center()
			if s.Fits(s.Player) && s.NearbyResidentGreetingAt(clock) == a.ID {
				id = a.ID
				break
			}
		}
		if id != "" {
			break
		}
	}
	if id == "" {
		t.Fatal("no reachable actor")
	}
	p, _ := r.AffinityProfile(id)
	item := p.Likes[0]
	s.Economy.Bag[item] = s.ItemYield(item)
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "resident_gift", buildJSON(t, protocol.ResidentGiftPayload{ResidentID: id, ItemID: int(item)}), ErrInvalidAction)
	raw := buildJSON(t, protocol.ResidentGreetPayload{ResidentID: id})
	f, res := action(t, f, epoch, "resident_greet", raw)
	if res.Social == nil || !*res.Social.FirstMeeting || *res.Social.Score != 1 {
		t.Fatal(res)
	}
	f, res = action(t, f, epoch, "resident_greet", raw)
	if *res.Social.FirstMeeting || res.Affected != 0 {
		t.Fatal(res)
	}
	s = decoded(t, f)
	if e := s.RefreshResidentOrders(); e != nil {
		t.Fatal(e)
	}
	offers := s.ResidentOffers()
	if len(offers) == 0 {
		t.Fatal("no offer after real greeting")
	}
	pin := buildJSON(t, protocol.ResidentPinPayload{OfferID: offers[0].ID, Pinned: true})
	f, res = action(t, f, epoch, "resident_pin", pin)
	if res.Social.Pinned == nil || !*res.Social.Pinned {
		t.Fatal(res)
	}
	rejectField(t, f, epoch, "resident_pin", pin, ErrInvalidAction)
	gift := buildJSON(t, protocol.ResidentGiftPayload{ResidentID: id, ItemID: int(item)})
	prev := decoded(t, f).BagQty(item)
	f, res = action(t, f, epoch, "resident_gift", gift)
	if res.Quantity != 1 || decoded(t, f).BagQty(item) != prev-1 || *res.Social.Score != 6 {
		t.Fatal(res)
	}
	rejectField(t, f, epoch, "resident_gift", gift, ErrInvalidAction)
	story := buildJSON(t, protocol.ResidentStoryPayload{ResidentID: id, Milestone: 0})
	rejectField(t, f, epoch, "resident_story", story, ErrInvalidAction)
	s = decoded(t, f)
	record := s.Economy.Affinity.Residents[id]
	record.Score = 25
	s.Economy.Affinity.Residents[id] = record
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("exit")
	}
	f = fieldSnapshot(t, s)
	f, res = action(t, f, epoch, "resident_story", story)
	if res.Social.StoryIndex == nil || *res.Social.StoryIndex != 0 {
		t.Fatal(res)
	}
	rejectField(t, f, epoch, "resident_story", story, ErrInvalidAction)
}
func TestM2SocialRejectNatureAndConcurrentReplay(t *testing.T) {
	f := fresh(t)
	rejectField(t, f, epoch, "collection_claim", `{"milestone_id":"nature:25"}`, ErrInvalidAction)
	rejectField(t, f, epoch, "collection_observe", `{"fixture_id":"garden-butterfly","nature_ready":true}`, ErrInvalidAction)
	s := decoded(t, f)
	socialTown(t, s)
	s.Player = r.At(4, 43).Center()
	s.Wood = 20
	f = fieldSnapshot(t, s)
	cmd := Command{"garden_donate", json.RawMessage(`{"material":"wood","quantity":3}`)}
	prepared, e := compileCommand(cmd)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	out := make(chan []byte, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next, _, e := executePrepared(context.Background(), f, epoch, prepared)
			errs <- e
			out <- next.Data
		}()
	}
	wg.Wait()
	if e := <-errs; e != nil {
		t.Fatal(e)
	}
	if e := <-errs; e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(<-out, <-out) {
		t.Fatal("replay mismatch")
	}
}

func TestM2SocialCollectionActualProductionClaim(t *testing.T) {
	s, i, ref := starterPenFixture(t, r.Coop)
	s.Objects[i].Herd[0].Goods = 10
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "collection_claim", `{"milestone_id":"animals:25"}`, ErrInvalidAction)
	f, _ = action(t, f, epoch, "pen_collect", penPayload(ref.Foot, ref.ID))
	s = decoded(t, f)
	coins := s.Coins
	f, res := action(t, f, epoch, "collection_claim", `{"milestone_id":"animals:25"}`)
	s = decoded(t, f)
	if res.Social == nil || res.Social.CoinDelta != 500 || s.Coins != coins+500 {
		t.Fatal("claim not scaled", res)
	}
	rejectField(t, f, epoch, "collection_claim", `{"milestone_id":"animals:25"}`, ErrInvalidAction)
	rejectField(t, f, epoch, "collection_claim", `{"milestone_id":"animals:25","coins":500}`, ErrInvalidAction)
}

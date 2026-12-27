//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOTownKitchenAndOrderQuotesAreReadOnly(t *testing.T) {
	ctx := context.Background()
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	f, err := domain.NewFarm(ctx, epoch)
	if err != nil {
		t.Fatal(err)
	}
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	gate := r.FarmTownGate().Center()
	s.Player = gate
	if !s.TryTravel() {
		t.Fatal("portal")
	}
	// Synthetic fixture records the legal chef greeting at authored actor pose.
	frame := s.TownLifeRealtime(0, false)
	met := false
	for i := 0; i < frame.Count; i++ {
		a := frame.Actors[i]
		if a.ID != r.KitchenChef {
			continue
		}
		cell := r.Locate(a.Pos)
		for y := cell.Row - 2; y <= cell.Row+2 && !met; y++ {
			for x := cell.Col - 2; x <= cell.Col+2; x++ {
				p := r.At(y, x).Center()
				if !s.Fits(p) || world.Dist2(p, a.Pos) > 22*22 {
					continue
				}
				s.Player = p
				if id, _ := s.GreetResidentAt(r.RealtimeTownPoseTime(0)); id == r.KitchenChef {
					met = true
					break
				}
			}
		}
	}
	if !met {
		t.Fatal("authored chef not reachable")
	}
	s.Economy.Bag[r.EggItem] = 80
	s.Economy.Bag[r.ProduceItem(r.CropTomato)] = 100
	s.Player, s.TownVisit = gate, nil
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	pose := r.At(13, 24).Center()
	project := func(s *r.State, pos world.Vec) *r.State {
		p, ok := mmoTownProjection(s, client.TownFrame{Self: protocol.TownPeer{PublicActorID: "qa-self", X: pos.X, Y: pos.Y}})
		if !ok {
			t.Fatal("projection")
		}
		return p
	}
	p := project(s, pose)
	raw, _ := json.Marshal(p)
	q := quoteMMOTownService(p, "kitchen", 0, 2)
	if !q.ready || q.kind != protocol.CommandKitchenStart || q.choiceCount != 1 || !validateMMOKitchenQuote(p, q) || q.limit != 4 {
		t.Fatal(q)
	}
	salad := quoteMMOTownServiceChoices(p, "kitchen", 2, 1, [3]int{})
	if !salad.ready || salad.choices[0] != salad.choices[1] || !validateMMOKitchenQuote(p, salad) {
		t.Fatal("duplicate ingredient aggregation", salad)
	}
	after, _ := json.Marshal(p)
	if !bytes.Equal(raw, after) {
		t.Fatal("review modified detached projection")
	}
	payload, _ := json.Marshal(protocol.KitchenStartPayload{RecipeID: q.id, Choices: q.choices[:q.choiceCount], Batches: q.qty})
	prepared, e := domain.PrepareCommand(ctx, epoch, 0, domain.Command{Type: string(q.kind), Payload: payload})
	if e != nil {
		t.Fatal(e)
	}
	f, _, e = prepared.MutateTownAt(f, domain.TownCommandPose{Position: pose, Facing: protocol.DirectionUp})
	if e != nil {
		t.Fatal(e)
	}
	s, e = domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	jobs := s.KitchenJobs()
	if len(jobs) != 1 || s.BagQty(r.EggItem) != 40 || s.InTown() || s.Player != gate {
		t.Fatal("escrow/state")
	}
	p = project(s, pose)
	if quoteMMOTownService(p, "kitchen_collect", 0, 1).ready {
		t.Fatal("not ready")
	}
	when := epoch.Add(time.Duration(jobs[0].ReadyMinute-s.Minutes) * time.Minute)
	synced, e := domain.Sync(ctx, f, when)
	if e != nil {
		t.Fatal(e)
	}
	f = synced.Farm
	s, e = domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	p = project(s, pose)
	q = quoteMMOTownService(p, "kitchen_collect", 0, 1)
	if !q.ready || q.jobID != jobs[0].ID || !validateMMOKitchenQuote(p, q) {
		t.Fatal(q)
	}
	payload, _ = json.Marshal(protocol.KitchenCollectPayload{JobID: q.jobID})
	prepared, e = domain.PrepareCommand(ctx, when, 1, domain.Command{Type: string(q.kind), Payload: payload})
	if e != nil {
		t.Fatal(e)
	}
	f, _, e = prepared.MutateTownAt(f, domain.TownCommandPose{Position: pose, Facing: protocol.DirectionUp})
	if e != nil {
		t.Fatal(e)
	}
	s, e = domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	if s.BagQty(r.OmeletteItem) != 2 || len(s.KitchenJobs()) != 0 || s.Player != gate {
		t.Fatal("collect")
	}
	// Independent real counter introduction + current offer terms.
	if !s.TryTravel() {
		t.Fatal("travel")
	}
	s.Player = r.At(12, 8).Center()
	id, _ := s.MeetResidentAtCounter()
	if id != "lien" {
		t.Fatal(id)
	}
	if e = s.RefreshResidentOrders(); e != nil {
		t.Fatal(e)
	}
	s.Player = r.At(25, 44).Center()
	offers := mmoResidentOrderRows(s)
	if len(offers) == 0 {
		t.Fatal("no order")
	}
	for _, n := range offers[0].Needs {
		s.Economy.Bag[n.Item] = n.Quantity
	}
	raw, _ = json.Marshal(s)
	q = quoteMMOTownService(s, "orders", 0, 1)
	if !q.ready || q.id != offers[0].ID || q.kind != protocol.CommandResidentDelivery {
		t.Fatal(q)
	}
	after, _ = json.Marshal(s)
	if !bytes.Equal(raw, after) {
		t.Fatal("quote modified order state")
	}
	s.Economy.Bag[offers[0].Needs[0].Item] = 0
	if quoteMMOTownService(s, "orders", 0, 1).ready {
		t.Fatal("missing inputs admitted")
	}
}

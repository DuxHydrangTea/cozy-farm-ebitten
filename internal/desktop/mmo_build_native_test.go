//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/clientreceipt"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// All preview decisions are source-only. Execute on synthetic server-owned
// data; only its committed result can change the snapshot.
func TestMMOBuildReadOnlyTypedRoundTrip(t *testing.T) {
	f := mmoTestSnapshot(t)
	s, err := decodeMMOFarm(f)
	if err != nil {
		t.Fatal(err)
	}
	// Find two legal, near cells for a lightweight existing decor.
	s.Stock[r.Bloom] = 0
	s.Coins = 100000
	s.Wood = 100000
	save := func() []byte {
		b, e := json.Marshal(s)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	view := func() mmoFarmActionView { return mmoFarmActionView{state: s, position: s.Player} }
	run := func(p mmoBuildReview) {
		t.Helper()
		before := save()
		q, e := client.NewNonToolCommand(1, p.action, p.payload)
		if e != nil {
			t.Fatal(e)
		}
		next, res, e := domain.Execute(context.Background(), domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.LastSimulatedAt, Data: before}, f.ServerTime, domain.Command{Type: string(q.Type), Payload: q.Payload})
		if e != nil {
			t.Fatalf("server denied %s: %v", p.action, e)
		}
		raw, _ := json.Marshal(res)
		if _, e = clientreceipt.Validate(q.Type, q.Payload, raw); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(before, save()) {
			t.Fatal("local state changed")
		}
		f.Snapshot = next.Data
		s, e = decodeMMOFarm(f)
		if e != nil {
			t.Fatal(e)
		}
	}
	before := save()
	if craft, reason := mmoBuildAcquireReview(view(), r.Bloom, true); reason != "" || !craft.payload.(protocol.BuildAcquirePayload).Craft {
		t.Fatal("craft preview", reason)
	}
	acquire, reason := mmoBuildAcquireReview(view(), r.Bloom, false)
	if reason != "" || !bytes.Equal(before, save()) {
		t.Fatal("bad acquire preview", reason)
	}
	run(acquire)
	if s.Stock[r.Bloom] != 1 {
		t.Fatal("stock incorrect")
	}
	var place mmoBuildReview
	var dest protocol.BuildingDestination
	found := false
	for dr := -3; dr <= 3 && !found; dr++ {
		for dc := -3; dc <= 3; dc++ {
			cell := r.Locate(s.Player).Add(dr, dc)
			dest = protocol.BuildingDestination{Row: cell.Row, Col: cell.Col, SubRow: 1, SubCol: 2}
			before = save()
			place, reason = mmoBuildPlacementReview(view(), r.Bloom, false, dest, nil)
			if !bytes.Equal(before, save()) {
				t.Fatal("placement preview mutated")
			}
			if reason == "" {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no real legal placement")
	}
	run(place)
	if s.Stock[r.Bloom] != 0 {
		t.Fatal("placement did not consume stock")
	}
	i, o, ok := mmoBuildTarget(view(), r.At(dest.Row, dest.Col))
	if !ok || i < 0 || o.Kind != r.Bloom {
		t.Fatal("building missing")
	}
	ref := mmoBuildRef(o)
	if ref.SubRow != 1 || ref.SubCol != 2 {
		t.Fatal("lost offset")
	}
	wrong := ref
	wrong.SubCol = 3
	if _, reason = mmoBuildPlacementReview(view(), r.Bloom, false, dest, &wrong); reason == "" {
		t.Fatal("stale ref accepted")
	}
	found = false
	var move mmoBuildReview
	for dr := -2; dr <= 2 && !found; dr++ {
		for dc := -2; dc <= 2; dc++ {
			cell := r.Locate(s.Player).Add(dr, dc)
			to := protocol.BuildingDestination{Row: cell.Row, Col: cell.Col, SubRow: 0, SubCol: 1}
			before = save()
			move, reason = mmoBuildPlacementReview(view(), r.Bloom, false, to, &ref)
			if !bytes.Equal(before, save()) {
				t.Fatal("move preview mutated")
			}
			if reason == "" {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal move")
	}
	run(move)
	foot := move.object.Foot
	before = save()
	reclaim, reason := mmoBuildReturnReview(view(), foot)
	if reason != "" || !bytes.Equal(before, save()) {
		t.Fatal("reclaim preview invalid", reason)
	}
	run(reclaim)
	if s.Stock[r.Bloom] != 1 || s.Index(foot) >= 0 {
		t.Fatal("return mismatch")
	}
	for _, o := range s.Objects {
		if o.Kind == r.House {
			if _, reason = mmoBuildReturnReview(mmoFarmActionView{state: s, position: o.Anchor()}, o.Foot); reason == "" {
				t.Fatal("protected house reclaim")
			}
		}
	}
	if _, reason = mmoBuildAcquireReview(view(), r.Hive, false); reason == "" {
		t.Fatal("generic hive acquire permitted")
	}
}

func TestMMOBuildReducedCapacityReviewRequiresDeliberateConfirmation(t *testing.T) {
	f := mmoTestSnapshot(t)
	s, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	// Same real pen geometry as M2 domain witness. Fixture only; no client action uses mutators.
	objects := s.Objects[:0]
	for _, o := range s.Objects {
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			continue
		}
		objects = append(objects, o)
	}
	s.Objects = objects
	if e = s.Validate(); e != nil {
		t.Fatal(e)
	}
	s.Stock[r.Barn] = 1
	s.Stock[r.Fence] = 100
	s.Stock[r.Gate] = 10
	foot := r.At(76, 122)
	barn, ok := s.NewCustomPenObject(r.Barn, foot)
	if !ok || s.Place(barn, -1, true) != "" {
		t.Fatal("pen fixture")
	}
	gate := r.At(87, 122)
	if why := s.Place(r.Object{Kind: r.Gate, Foot: gate}, -1, true); why != "" {
		t.Fatal(why)
	}
	for row := 72; row <= 87; row++ {
		for col := 112; col <= 132; col++ {
			p := r.At(row, col)
			if (row == 72 || row == 87 || col == 112 || col == 132) && p != gate {
				if why := s.Place(r.Object{Kind: r.Fence, Foot: p}, -1, true); why != "" {
					t.Fatal(p, why)
				}
			}
		}
	}
	gap := r.At(72, 118)
	s.Player = r.At(71, 118).Center()
	if !s.Fits(s.Player) {
		t.Fatal("invalid standing fixture")
	}
	before, _ := json.Marshal(s)
	view := mmoFarmActionView{state: s, position: s.Player}
	review, reason := mmoBuildReturnReview(view, gap)
	if reason != "" || !review.reduced || len(review.impacts) == 0 || !review.payload.(protocol.BuildReclaimPayload).Confirm || review.action != protocol.CommandBuildReclaim {
		t.Fatalf("missing reduction review: %v %s", review, reason)
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("review changed fence or pen")
	}
	// No fresh action is ever submitted simply by creating the review.
	g := mmoShell{
		mmoPanels: mmoPanels{building: mmoBuildUI{review: &review}},
	}
	if g.pending != nil {
		t.Fatal("review sent command")
	}
	denied := review.payload.(protocol.BuildReclaimPayload)
	denied.Confirm = false
	raw, _ := json.Marshal(denied)
	if _, _, e = domain.Execute(context.Background(), domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.LastSimulatedAt, Data: before}, f.ServerTime, domain.Command{Type: string(review.action), Payload: raw}); e == nil {
		t.Fatal("unconfirmed reduction accepted")
	}
}

func TestMMOBuildGhostDoorAndAllImpacts(t *testing.T) {
	o := r.Object{Kind: r.Barn, Foot: r.At(76, 122)}
	door, ok := mmoBuildGhostDoor(o)
	if !ok || door != o.Door() {
		t.Fatal("native door projection differs")
	}
	cells := mmoBuildGhostCells(o)
	n := 0
	for c := range o.Cells {
		n++
		if !slices.Contains(cells, c) {
			t.Fatal("native ghost cell missing")
		}
	}
	if len(cells) != n {
		t.Fatal("ghost cell count mismatch")
	}
	p := r.PenLayoutChange{}
	for j := 0; j < 10; j++ {
		a := r.PenStatus{Ref: r.PenRef{Kind: r.Barn, Foot: r.At(76, 122+j), ID: uint64(j + 1)}, Capacity: 4, HerdCount: 3}
		p.Before = append(p.Before, a)
		a.Capacity = 2
		p.After = append(p.After, a)
	}
	impacts, reduced := mmoBuildImpacts(p)
	if !reduced || len(impacts) != 10 || impacts[9].id != 10 || impacts[9].herd != 3 {
		t.Fatal("missing impacted pens")
	}
	review := mmoBuildReview{impacts: impacts, reduced: true}
	if mmoImpactPages(&review) != 2 {
		t.Fatal("impacts pagination")
	}
	g := mmoShell{
		mmoPanels: mmoPanels{building: mmoBuildUI{review: &review}},
	}
	g.confirmMMOBuild()
	if g.building.review == nil || g.pending != nil {
		t.Fatal("unseen impact page allowed confirm")
	}
}

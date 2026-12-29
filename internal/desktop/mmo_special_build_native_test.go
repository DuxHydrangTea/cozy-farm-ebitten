//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/clientreceipt"
	"cozyfarm.local/golang/internal/mmo/domain"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOBuildTreeHiveSpecialRoundTrip(t *testing.T) {
	f := mmoTestSnapshot(t)
	s, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	s.Coins = 100000
	// Seed one legitimate typed sapling stock only in this synthetic test;
	// purchase itself is the separate real Liên town service, never farm.
	s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 1}}
	snap := func() []byte {
		b, e := json.Marshal(s)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	view := func() mmoFarmActionView { return mmoFarmActionView{state: s, position: s.Player} }
	run := func(p mmoBuildReview) {
		t.Helper()
		before := snap()
		q, e := client.NewNonToolCommand(1, p.action, p.payload)
		if e != nil {
			t.Fatal(e)
		}
		next, res, e := domain.Execute(context.Background(), domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.LastSimulatedAt, Data: before}, f.ServerTime, domain.Command{Type: string(q.Type), Payload: q.Payload})
		if e != nil {
			t.Fatalf("%s: %v", q.Type, e)
		}
		raw, _ := json.Marshal(res)
		if _, e = clientreceipt.Validate(q.Type, q.Payload, raw); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(before, snap()) {
			t.Fatal("optimistic mutation")
		}
		f.Snapshot = next.Data
		s, e = decodeMMOFarm(f)
		if e != nil {
			t.Fatal(e)
		}
	}
	if _, reason := mmoSpecialAcquire(view(), r.Oak, false); reason == "" {
		t.Fatal("farm remote tree purchase")
	}
	if _, reason := mmoSpecialAcquire(view(), r.Hive, true); reason == "" {
		t.Fatal("hive craft permitted")
	}
	before := snap()
	buy, reason := mmoSpecialAcquire(view(), r.Hive, false)
	if reason != "" || !bytes.Equal(before, snap()) {
		t.Fatal("hive quote", reason)
	}
	run(buy)
	if s.HiveStock() != 1 {
		t.Fatal("hive stock missing")
	}
	find := func(k r.Kind, mode mmoBuildMode, source *mmoSpecialBuildRef) mmoBuildReview {
		t.Helper()
		for dr := -4; dr <= 4; dr++ {
			for dc := -4; dc <= 4; dc++ {
				cell := r.Locate(s.Player).Add(dr, dc)
				before := snap()
				p, reason := mmoSpecialReview(view(), k, mode, cell, source)
				if !bytes.Equal(before, snap()) {
					t.Fatal("special preview mutated snapshot")
				}
				if reason == "" {
					return p
				}
			}
		}
		t.Fatalf("no legal special placement kind=%d mode=%d", k, mode)
		return mmoBuildReview{}
	}
	for _, k := range []r.Kind{r.Oak, r.Hive} {
		p := find(k, mmoBuildPlace, nil)
		run(p)
		if mmoSpecialStock(s, k) != 0 {
			t.Fatal("stock not consumed")
		}
		ref, ok := mmoSpecialTarget(view(), p.object.Foot)
		if !ok || ref.id == 0 || ref.kind != k {
			t.Fatal("missing stable placed ref")
		}
		wrong := ref
		wrong.id++
		if _, reason := mmoSpecialReview(view(), k, mmoBuildMove, ref.cell.Add(0, 1), &wrong); reason == "" {
			t.Fatal("wrong stable ID accepted")
		}
		moved := find(k, mmoBuildMove, &ref)
		run(moved)
		actual, ok := mmoSpecialTarget(view(), moved.object.Foot)
		if !ok || actual.id != ref.id {
			t.Fatal("lost ID on move")
		}
		before := snap()
		ret, reason := mmoSpecialReview(view(), k, mmoBuildReturn, actual.cell, nil)
		if reason != "" || !bytes.Equal(before, snap()) {
			t.Fatal("return quote", reason)
		}
		run(ret)
		if mmoSpecialStock(s, k) != 1 {
			t.Fatal("stock not restored")
		}
		if _, ok = mmoSpecialTarget(view(), actual.cell); ok {
			t.Fatal("returned object remains")
		}
	}
}

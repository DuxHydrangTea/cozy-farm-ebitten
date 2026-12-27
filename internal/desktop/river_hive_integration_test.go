package desktop

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"testing"
)

func TestHiveIntegratedBeeSourcesAndStaticExport(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Coins = 500
	do := func(req r.HiveActionRequest) r.HiveActionResult {
		t.Helper()
		tk, err := s.BeginHiveAction(req)
		if err != nil {
			q, _ := s.QuoteHiveAction(req)
			t.Fatal(q, err)
		}
		out, err := s.CommitHiveAction(tk)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	do(r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
	var v r.HiveView
	found := false
	for row := 70; row <= 93 && !found; row++ {
		for col := 108; col <= 136; col++ {
			req := r.HiveActionRequest{Action: r.HivePlace, ToCell: r.At(row, col)}
			if _, err := s.QuoteHiveAction(req); err == nil {
				v = do(req).Hive
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal hive")
	}
	before, _ := json.Marshal(s)
	g.frame++
	g.updateHiveBeeState()
	if g.hiveBees.n != 3 {
		t.Fatal("runtime source missing", g.hiveBees.n)
	}
	g.hiveBees.visit(s, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, false, true, func(p riverHiveBeePose) { t.Fatal("export included bee") })
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("cosmetic bees mutated durable world")
	}
	s.Player = v.Cell.Add(1, 0).Center()
	v = do(r.HiveActionRequest{Action: r.HiveUpgrade, HiveID: v.ID, FromCell: v.Cell}).Hive
	g.frame++
	g.updateHiveBeeState()
	if g.hiveBees.n != 5 {
		t.Fatal("upgrade did not change bee count")
	}
	g.settleHiveBeeState(false)
	if g.hiveBees.n != 0 {
		t.Fatal("focus loss retained bees")
	}
}

func TestHiveReadySpriteKeyReadOnly(t *testing.T) {
	o := r.Object{Kind: r.Hive, Foot: r.At(70, 120)}
	anchor := o.Anchor()
	for _, n := range []int{-1, 0, 3, 8} {
		if n >= 0 {
			o.Hive = &r.HiveMeta{ID: 1, Level: 1, Honey: n, NextReadyMinute: 1440}
		} else {
			o.Hive = nil
		}
		before, _ := json.Marshal(o)
		want := "hive"
		if n > 0 {
			want = "hive.full"
		}
		if got := riverHiveSpriteKey(o); got != want {
			t.Fatal(n, got, want)
		}
		after, _ := json.Marshal(o)
		if !bytes.Equal(before, after) || o.Anchor() != anchor || o.FootprintSpec().Width != 1 || o.FootprintSpec().Depth != 1 {
			t.Fatal("art projection changed state or geometry")
		}
	}
}

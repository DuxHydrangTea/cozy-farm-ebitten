package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	p "cozyfarm.local/golang/internal/pantry"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Frozen Odin grew the fertilizer and changed the inventory itself; Go must reproduce
// its rows, not regenerate expected payouts or prices from the port under test.
func TestR25CompostAgainstOdin(t *testing.T) {
	data, err := os.ReadFile("testdata/compost_odin.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 540 {
		t.Fatal(len(lines))
	}
	flag := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	status := map[p.CompostStatus]int{p.CompostReady: 0, p.CompostInvalid: 1, p.CompostCount: 2, p.CompostShort: 3, p.CompostFull: 4}
	nOK := 0
	for i, line := range lines {
		fields := strings.Fields(line)
		ints := make([]int, len(fields)-1)
		for k, s := range fields[1:] {
			v, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(err)
			}
			ints[k] = v
		}
		g := f.New()
		g.Player = w.ProcessPos
		kv := []int{}
		switch fields[0] {
		case "crop":
			if len(ints) != 22 {
				t.Fatal(i, "bad crop fixture", line)
			}
			day, blend, count, mode := ints[0], ints[1], ints[2], ints[3]
			g.Day = day
			a, b := f.Wheat, f.Berry
			if blend == 1 {
				a, b = f.Melon, f.Pumpkin
			}
			g.Inv[a], g.Inv[b], g.Inv[f.Fertilizer] = 5, 7, 0
			switch mode {
			case 1:
				g.Inv[a] = 0
			case 2:
				g.Inv[b] = 0
			case 3:
				g.Inv[f.Fertilizer] = 998
			case 4:
				g.Inv[a], g.Inv[b] = 1, 1
			case 5:
				g.Inv[a], g.Inv[b], g.Inv[f.Fertilizer] = 101, 99, 600
			}
			before := g
			q := p.QuoteCompost(&g, p.CompostRequest{Blend: blend, Batches: count})
			if before != g {
				t.Fatalf("row %d preview edits state", i)
			}
			ok := p.MakeCompost(&g, q)
			if ok {
				nOK++
			}
			if !ok && g != before {
				t.Fatalf("row %d declined but edited", i)
			}
			kv = []int{day, blend, count, mode, status[q.Status], q.MaxBatches, q.Out, q.RoomRequired, q.InputMarket, q.OutputMarket, q.FirstMissing, q.Lines[0].Short, q.Lines[1].Short, q.Lines[0].Remaining, q.Lines[1].Remaining, flag(q.Lines[0].Depleted), flag(q.Lines[1].Depleted), flag(ok), g.Inv[a], g.Inv[b], g.Inv[f.Fertilizer], g.Coins}
			after := g
			after.Inv[a] = before.Inv[a]
			after.Inv[b] = before.Inv[b]
			after.Inv[f.Fertilizer] = before.Inv[f.Fertilizer]
			if after != before {
				t.Fatalf("row %d collateral world edit", i)
			}
		case "dish":
			if len(ints) != 8 {
				t.Fatal(i, "bad dish fixture", line)
			}
			item, mode := ints[0], ints[1]
			g.Inv[item], g.Inv[f.Fertilizer] = 1, 0
			switch mode {
			case 1:
				g.Inv[item] = 0
			case 2:
				g.Inv[f.Fertilizer] = 998
			case 3:
				g.Inv[f.Fertilizer] = 999 - ints[2]
			case 4:
				g.Player.X += 85
			case 5:
				g.Player.X += 86
			}
			before := g
			q := p.QuoteCompost(&g, p.CompostRequest{Dish: item, Batches: 1})
			if before != g {
				t.Fatalf("row %d dish preview edits state", i)
			}
			s := status[q.Status]
			if !q.AtWorkshop {
				s = 1
			}
			ok := p.MakeCompost(&g, q)
			if ok {
				nOK++
			}
			if !ok && g != before {
				t.Fatalf("row %d dish denied with collateral writes", i)
			}
			kv = []int{item, mode, p.PreparedYield(item), s, flag(ok), g.Inv[item], g.Inv[f.Fertilizer], g.Coins}
			after := g
			after.Inv[item] = before.Inv[item]
			after.Inv[f.Fertilizer] = before.Inv[f.Fertilizer]
			if after != before {
				t.Fatalf("row %d collateral dish edit", i)
			}
		default:
			t.Fatal("unexpected kind: ", line)
		}
		for n, v := range kv {
			if v != ints[n] {
				t.Fatalf("row %d col %d expected Odin: %s; Go: %s %v", i+1, n, strings.TrimSpace(line), fields[0], kv)
			}
		}
	}
	if nOK == 0 {
		t.Fatal("no successful makes")
	}
	t.Log(fmt.Sprintf("540 original compost cases, %d make; unchanged unrelated world checked", nOK))
}

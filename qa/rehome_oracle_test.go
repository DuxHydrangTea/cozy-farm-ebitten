package qa_test

import (
	a "cozyfarm.local/golang/internal/activities"
	f "cozyfarm.local/golang/internal/farm"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestRehomeOdinReference(t *testing.T) {
	data, e := os.ReadFile("testdata/rehome_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	if len(lines) != 200 {
		t.Fatal("invalid reference size", len(lines))
	}
	n := 0
	for raw := 1; raw <= 5; raw++ {
		for _, slot := range []int{0, 17} {
			for k := 0; k < 20; k++ {
				g := f.New()
				g.Level = 4
				g.RosterRevision = 37
				g.Player = w.PenPos(raw)
				g.Player.X += 90
				other := 1 + raw%5
				g.Animals[0] = f.Animal{Kind: raw}
				g.Animals[3] = f.Animal{Kind: raw, Progress: 1}
				g.Animals[17] = f.Animal{Kind: raw}
				g.Animals[4] = f.Animal{Kind: other}
				target := &g.Animals[slot]
				switch k {
				case 1:
					g.Player.X += .25
				case 2:
					g.Area = f.Town
					target.Progress = 1
				case 3:
					g.Player.X++
					target.Feed = 1
				case 4:
					target.Progress = .5
				case 5:
					target.Progress = .9995
				case 6:
					g.Level = 0
				case 7:
					target.Kind = other
				case 8:
					target.Progress = 1
					target.Feed = 1
				case 9:
					g.Area = f.Town
				}
				mask := 0
				for _, idx := range a.RehomeRoster(&g, raw) {
					mask |= 1 << idx
				}
				status := a.RehomeDecision(&g, raw, slot)
				tok, pre := a.RehomePreview(&g, raw, slot)
				switch k {
				case 10:
					g.RosterRevision++
				case 11:
					target.Kind = other
				case 12:
					target.Progress = 1
				case 13:
					target.Feed = 2
				case 14:
					target.Progress = .2
				case 15:
					g.Player.X++
				case 16:
					g.Inv[f.Wheat]++
				case 17:
					g.Level = 0
				case 18:
					g.RosterRevision++
					target.Progress = 1
				case 19:
					g.Animals[3].Progress = .95
				}
				before := g
				review := a.RehomeReview(&g, tok)
				ok := a.RehomeConfirm(&g, &tok)
				again := a.RehomeConfirm(&g, &tok)
				rest := g
				rest.Animals[slot] = before.Animals[slot]
				rest.RosterRevision = before.RosterRevision
				if rest != before {
					t.Fatal("rehome mutated unrelated state")
				}
				after := 0
				for i, x := range g.Animals {
					if x.Kind == raw {
						after |= 1 << i
					}
				}
				row := fmt.Sprintf("%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", raw, slot, k, mask, status, pre, review, ok, again, after, g.RosterRevision, g.Coins, g.Inv[f.Wheat])
				if row != lines[n] {
					t.Errorf("Odin %s / Go %s", lines[n], row)
				}
				n++
			}
		}
	}
}

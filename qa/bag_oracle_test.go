package qa_test

import (
	"cozyfarm.local/golang/internal/bag"
	f "cozyfarm.local/golang/internal/farm"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestBagBilingualOdin(t *testing.T) {
	data, e := os.ReadFile("testdata/bag_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	if len(lines) != 279 {
		t.Fatalf("wrong number of Bag oracle cases: %d", len(lines))
	}
	fails := 0
	for n, line := range lines {
		cols := strings.Split(line, "\t")
		if len(cols) < 3 {
			t.Fatalf("malformed line %d", n+1)
		}
		mode, e := strconv.Atoi(cols[0])
		if e != nil || mode < 0 || mode > 2 {
			t.Fatalf("invalid stock mode at %d", n+1)
		}
		g := f.New()
		for i := 1; i < f.NumItems; i++ {
			v := i%9 + 1
			if mode == 1 && i%2 == 0 || mode == 2 {
				v = 0
			}
			g.Inv[i], g.Stash[i] = v, 99
		}
		before := g
		hits := bag.Search(&g, cols[1])
		if g != before {
			t.Fatal("search mutated an inventory")
		}
		var out strings.Builder
		fmt.Fprintf(&out, "%d\t%s\t%d", mode, cols[1], len(hits))
		for _, h := range hits {
			fmt.Fprintf(&out, "\t%d:%d:%d", h.Item, h.Count, h.Rank)
		}
		if out.String() != line {
			fails++
			if fails <= 5 {
				t.Errorf("Bag query mismatch: Odin %s / Go %s", line, out.String())
			}
		}
	}
	if fails > 0 {
		t.Fatalf("%d/279 diverged", fails)
	}
}

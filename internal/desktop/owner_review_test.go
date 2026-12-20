package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"testing"
)

func TestOwnerReviewSceneCatalogIsSyntheticAndClosed(t *testing.T) {
	for _, n := range []string{"farm-pens", "farm-cattle", "farm-terrain", "town-stalls"} {
		s, m, e := ownerScene(n)
		if e != nil || m.Scene != n || m.Width != 1200 || m.Height != 700 || m.Day != 1 || m.Clock != 140 || m.Note == "" {
			t.Fatal(n, m, e)
		}
		if (s.Area == farm.Town) != (n == "town-stalls") {
			t.Fatal("wrong location")
		}
		a, v, _ := ownerScene(n)
		if s != a || m != v {
			t.Fatal("fixture not repeatable")
		}
	}
	for _, n := range []string{"", "file.png", "../assets", "C:/Pictures", "profile", "atlas", "town-stalls --capture"} {
		if _, _, e := ownerScene(n); e == nil {
			t.Fatal("unscoped review allowed")
		}
	}
}

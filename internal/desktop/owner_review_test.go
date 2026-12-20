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

func TestOwnerReviewShowsRealPanelsWithoutPersistence(t *testing.T) {
	var first OwnerView
	for _, n := range []string{"studio-clear", "studio-rain", "farm-compost", "farm-pantry", "town-favor", "town-errand"} {
		s, m, e := ownerScene(n)
		if e != nil {
			t.Fatal(e)
		}
		g := Game{state: s, opt: Options{Demo: true}, w: m.Width, h: m.Height}
		g.camera = g.fit(true, m.CameraX, m.CameraY)
		if e = g.prepareOwnerReview(&m); e != nil || g.opt.SavePhoto != nil || g.state.Day != m.Day || g.state.Clock != m.Clock {
			t.Fatal(n, e, m)
		}
		switch n {
		case "studio-clear", "studio-rain":
			if g.menu != studioPanel || g.photo.pending || g.photo.view.Overlay || g.photo.view.Light != 3 {
				t.Fatal(n, "not clean studio")
			}
			if n == "studio-clear" {
				if g.photo.view.Sky != 1 {
					t.Fatal("not clear")
				}
				first = m
			} else if g.photo.view.Sky != 3 || first.CameraX != m.CameraX || first.CameraY != m.CameraY || first.Zoom != m.Zoom || first.Clock != m.Clock {
				t.Fatal("different lens, time or sky")
			}
		case "farm-compost", "farm-pantry":
			if g.menu != artisanPanel || g.state != s {
				t.Fatal("menu mutated farm")
			}
		case "town-favor":
			if g.menu != playing || g.trackedSubject() != 0 || g.state.Area != farm.Town {
				t.Fatal("missing tracked favor")
			}
		case "town-errand":
			if g.menu != navPanel || g.state.Area != farm.Town {
				t.Fatal("not the actual Town notebook")
			}
		}
	}
}

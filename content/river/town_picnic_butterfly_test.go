package rivercontent

import (
	"image"
	"testing"
)

func TestPicnicButterflyAuthoredContractAndLegacy(t *testing.T) {
	reg, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	town := &reg.Town
	find := func(id string) (TownFixture, TownArt) {
		t.Helper()
		var f TownFixture
		for _, q := range town.Fixtures {
			if q.ID == id {
				f = q
			}
		}
		for _, q := range town.Art {
			if q.ID == f.Sprite {
				return f, q
			}
		}
		t.Fatal("missing fixture/art", id)
		return TownFixture{}, TownArt{}
	}
	pic, art := find("picnic-butterfly")
	yellow, old := find("garden-butterfly")
	if pic.Cell != [2]int{16, 91} || pic.Sprite != "town.picnic-butterfly" || pic.Service != "none" || pic.Approach != nil || pic.Solid != [4]int{} || len(art.Solids) != 0 {
		t.Fatal("picnic butterfly is not a noninteractive fixture", pic, art)
	}
	if yellow.Cell != [2]int{19, 11} || old.Source != [4]int{0, 16, 8, 8} || old.Loop == nil || old.Loop.OptionalCosmetic {
		t.Fatal("legacy journal butterfly changed", yellow, old)
	}
	if art.Asset != "Animals/Butterfly/Butterfly.png" || art.Source != [4]int{0, 0, 8, 8} || art.DrawOffset != [2]int{3, -12} ||
		art.Loop == nil || !art.Loop.OptionalCosmetic || art.Loop.VisibleMinutes == nil || *art.Loop.VisibleMinutes != [2]int{420, 1080} ||
		art.Loop.Frames != 2 || art.Loop.Stride != [2]int{8, 0} || art.Loop.HoldTicks != 9 || art.Loop.Frame(1) != [4]int{8, 0, 8, 8} {
		t.Fatal("unapproved art metadata", art)
	}
	box := art.bounds().Add(townPoint(pic.Cell))
	if box != image.Rect(1463, 252, 1471, 260) {
		t.Fatal("native pivot", box)
	}
	town.CollisionRects(func(r image.Rectangle) bool {
		if r.Overlaps(box) {
			t.Fatal("cosmetic envelope touches collision", r)
		}
		return true
	})
	for _, minute := range []int{0, 419, 420, 1079, 1080, 1439, 1860} {
		want := minute%1440 >= 420 && minute%1440 < 1080
		if art.Loop.Visible(minute) != want || old.Loop.Visible(minute) != want {
			t.Fatal("visibility", minute)
		}
	}
	for tick := 0; tick < 54; tick++ {
		want := tick / 9 % 2
		if art.Loop.VisualIndex(tick, false) != want || art.Loop.VisualIndex(tick, true) != 0 || old.Loop.VisualIndex(tick, true) != want {
			t.Fatal("frame/quiet behavior", tick)
		}
	}
}

func TestOptionalCosmeticLoopRejectsInteractiveAndMismatchedBase(t *testing.T) {
	hours := [2]int{420, 1080}
	loop := TownLoop{OptionalCosmetic: true, Asset: "x.png", Source: [4]int{0, 0, 8, 8}, Frames: 2, HoldTicks: 9, Stride: [2]int{8, 0}, DrawOffset: [2]int{3, -12}, VisibleMinutes: &hours}
	for _, kind := range []string{"valid", "no-hours", "solid", "service", "approach", "base-mismatch"} {
		t.Run(kind, func(t *testing.T) {
			l := loop
			f := TownFixture{ID: "cosmetic", Sprite: "town.cosmetic", Cell: [2]int{16, 16}, Service: "none"}
			p := TownArt{ID: f.Sprite, Asset: l.Asset, Source: l.Source, DrawOffset: l.DrawOffset, Loop: &l}
			switch kind {
			case "no-hours":
				l.VisibleMinutes = nil
			case "solid":
				p.Solids = [][4]int{{0, 0, 1, 1}}
			case "service":
				f.Service = "seed_shop"
			case "approach":
				f.Approach = &[2]int{16, 17}
			case "base-mismatch":
				p.Source[0] = 8
			}
			town := TownSpec{Rows: 40, Cols: 40, Fixtures: []TownFixture{f}, Art: []TownArt{p}}
			if err := validateTownLoops(&town); (err == nil) != (kind == "valid") {
				t.Fatal(kind, err)
			}
		})
	}
}

package rivercontent

import (
	"strings"
	"testing"
)

func TestTownLoopFrameClockBoundsAndNativeLimits(t *testing.T) {
	v := TownLoop{Asset: "town/fountain.png", Source: [4]int{0, 0, 32, 48}, Frames: 8, Stride: [2]int{32, 0}, HoldTicks: 10, DrawOffset: [2]int{0, 2}}
	if v.Index(0) != 0 || v.Index(9) != 0 || v.Index(10) != 1 || v.Index(79) != 7 || v.Index(80) != 0 || v.Frame(7) != [4]int{224, 0, 32, 48} {
		t.Fatal("loop phase/register")
	}
	hours := [2]int{420, 1080}
	d := v
	d.VisibleMinutes = &hours
	if d.Visible(419) || !d.Visible(420) || !d.Visible(1079) || d.Visible(1080) || !d.Visible(1440+421) {
		t.Fatal("incorrect daylight window")
	}
	base := TownSpec{Rows: 40, Cols: 52, Fixtures: []TownFixture{{Sprite: "town.fountain", Cell: [2]int{20, 25}}}, Art: []TownArt{{ID: "town.fountain", Loop: &v, Solids: [][4]int{{-12, -9, 12, 4}}}}}
	if err := validateTownLoops(&base); err != nil {
		t.Fatal(err)
	}
	for _, fn := range []func(*TownLoop){func(a *TownLoop) { a.Stride = [2]int{} }, func(a *TownLoop) { a.Asset = "../a.png" }, func(a *TownLoop) { a.Frames = 30 }, func(a *TownLoop) { a.Source[0] = 1990 }, func(a *TownLoop) { a.HoldTicks = 0 }, func(a *TownLoop) { a.DrawOffset[0] = 90 }} {
		q := v
		fn(&q)
		base.Art[0].Loop = &q
		if e := validateTownLoops(&base); e == nil || !strings.Contains(e.Error(), "town.fountain.loop") {
			t.Fatal(q, e)
		}
	}
	base.Art[0].Loop = &v
	base.Fixtures[0].Cell = [2]int{0, 0}
	if e := validateTownLoops(&base); e == nil {
		t.Fatal("animated roof permitted to protrude beyond the world")
	}
}

package penart

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func TestSourcePivotsEnclosureAndPondRaster(t *testing.T) {
	pivots := []struct {
		kind int
		role Role
		got  Bounds
	}{
		{farm.Chicken, Coop, Bounds{73, 86, 54, 106}},
		{farm.Cow, Barn, Bounds{49, 75, 102, 117}},
		{farm.Sheep, Shelter, Bounds{65, 99, 70, 93}},
		{farm.Bee, Hive, Bounds{94.5, 175, 11, 14}},
	}
	for _, row := range pivots {
		role, ok := houseRole(row.kind)
		b, valid := SpriteBounds(role, 100, 200, 1)
		if !ok || !valid || role != row.role || b != row.got {
			t.Fatalf("source pivot %d: %+v", row.kind, b)
		}
		if !sprites[role].src.In(image.Rect(0, 0, specs[role].Width, specs[role].Height)) {
			t.Fatal("out-of-atlas crop", role)
		}
	}
	if _, ok := houseRole(farm.Duck); ok {
		t.Fatal("Duck has water, not an invented housing tile")
	}
	if b, ok := SpriteBounds(Trough, 100, 200, 1); !ok || b != (Bounds{22, 213, 32, 16}) {
		t.Fatal("incorrect trough position", b)
	}
	if _, ok := SpriteBounds(Coop, 0, 0, math.NaN()); ok {
		t.Fatal("NaN transform accepted")
	}

	xs := [PondColumns]int{-60, -44, -28, -12, 4, 20, 36, 44}
	ys := [PondRows]int{-33, -17, -1, 15, 23}
	coverage := [PondWidth * PondHeight]int{}
	for row, y := range ys {
		for col, x := range xs {
			cell, ok := ShoreCell(col, row)
			w, h := 16, 16
			if col == 6 {
				w = 8
			}
			if row == 3 {
				h = 8
			}
			u := [PondColumns]int{0, 16, 16, 16, 16, 16, 16, 32}[col]
			v := [PondRows]int{0, 16, 16, 16, 32}[row]
			if !ok || cell.Src != image.Rect(u, v, u+w, v+h) || cell.X != float64(x) || cell.Y != float64(y) {
				t.Fatalf("source bank %d/%d mismatch: %+v", col, row, cell)
			}
			for i := 0; i < w; i++ {
				for j := 0; j < h; j++ {
					coverage[(y+33+j)*PondWidth+x+60+i]++
				}
			}
		}
	}
	for p, n := range coverage {
		if n != 1 {
			t.Fatalf("shore pixel %d covered %d times", p, n)
		}
	}
	middle, _ := RippleCell(1, 1, 0, false)
	wave, _ := RippleCell(1, 1, .5, false)
	tiled, _ := RippleCell(3, 1, 0, false)
	wrap, _ := RippleCell(1, 1, 2, false)
	reduced, _ := RippleCell(1, 1, 17.9, true)
	clip, _ := RippleCell(6, 3, 0, false)
	if middle.Src.Min.X != 0 || wave.Src.Min.X != 32 || tiled.Src.Min.X != 64 || middle != wrap || middle != reduced ||
		clip.Src.Dx() != 8 || clip.Src.Dy() != 8 {
		t.Fatal("ripple source frame/phase mismatch")
	}
	if _, ok := RippleCell(0, 1, .5, false); ok {
		t.Fatal("ripple must not replace shoreline")
	}
	if _, ok := RippleCell(2, 0, .5, false); ok {
		t.Fatal("ripple must not replace north shore")
	}
	for row := 0; row < BridgeRows; row++ {
		for col := 0; col < BridgeColumns; col++ {
			q, ok := BridgeCell(col, row)
			if !ok || q.Src != image.Rect(16*col, 0, 16*(col+1), 16) || q.X != float64(16*col-24) ||
				q.Y != float64(16*row+44) {
				t.Fatal("bridge topology", q)
			}
		}
	}
	if _, ok := BridgeCell(1, 2); ok {
		t.Fatal("cannot add a bridge lane")
	}
	// The decorative water/rim/pad does not become collision. Source
	// legacy duck core and target radius must stay exactly external.
	p := world.PenPos(farm.Duck)
	from := world.Vec{X: p.X, Y: p.Y + 85}
	if q := world.TargetAt(world.Farm, world.Vec{X: p.X, Y: p.Y + 66}, nil, 0, false); q.Kind != world.KindPen || q.Index != farm.Duck {
		t.Fatal("water render altered real reachable pen target", q)
	}
	if q := world.Slide(world.Farm, from, world.Vec{X: 0, Y: -150}); q.Y <= p.Y+23 || q.Y > p.Y+45 {
		t.Fatal("duck collision changed", q)
	}
	if q := world.Slide(world.Farm, from, world.Vec{X: 0, Y: -35}); q.Y != p.Y+50 {
		t.Fatal("drawn deck blocked the real approach", q)
	}
}

func TestEmptyFeedTroughOnlySignalsDaylightHungryCowSheep(t *testing.T) {
	s := farm.New()
	s.Level, s.Clock = 4, 150
	s.Animals[0] = farm.Animal{Kind: farm.Cow}
	s.Animals[1] = farm.Animal{Kind: farm.Sheep, Progress: .2, Feed: 18}
	s.Animals[2] = farm.Animal{Kind: farm.Chicken}
	old := s
	if !TroughNeeded(&s, farm.Cow) || TroughNeeded(&s, farm.Sheep) || TroughNeeded(&s, farm.Chicken) ||
		TroughNeeded(&s, farm.Duck) || TroughNeeded(nil, farm.Cow) || s != old {
		t.Fatal("bad read-only trough state")
	}
	s.Inv[farm.Wheat] = 1
	if !TroughNeeded(&s, farm.Cow) {
		t.Fatal("the visual cue does not depend on bag stock")
	}
	s.Animals[3] = farm.Animal{Kind: farm.Cow, Progress: 1}
	s.Inv[farm.Milk] = farm.InventoryLimit
	if TroughNeeded(&s, farm.Cow) {
		t.Fatal("ready product takes precedence, even if bag-blocked")
	}
	s.Animals[3] = farm.Animal{}
	s.Clock = farm.Dusk
	if TroughNeeded(&s, farm.Cow) {
		t.Fatal("night must not request feed")
	}
	s.Clock, s.Level = 150, 1
	if TroughNeeded(&s, farm.Cow) {
		t.Fatal("locked pen must not request feed")
	}
	s.Area, s.Level = farm.Town, 4
	if TroughNeeded(&s, farm.Cow) {
		t.Fatal("Town has no trough cue")
	}
}

func fillSwatch(a *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	draw.Draw(a, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

func syntheticSheet(t *testing.T, root string, sp AssetSpec, mark func(*image.NRGBA)) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(sp.Path))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	im := image.NewNRGBA(image.Rect(0, 0, sp.Width, sp.Height))
	mark(im)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, im)
	closed := f.Close()
	if err != nil || closed != nil {
		t.Fatal(err, closed)
	}
}

func TestOptionalAssetDimensionsAndExactShoreKey(t *testing.T) {
	root := t.TempDir()
	if r := Inspect(root); r.Count != 0 {
		t.Fatal(r)
	}
	for _, s := range Specs() {
		if s.Role == Coop {
			s.Height--
		}
		syntheticSheet(t, root, s, func(_ *image.NRGBA) {})
	}
	if r := Inspect(root); r.Count != 7 || r.Roles[Coop] || !r.Roles[Shore] || !r.Roles[Trough] {
		t.Fatalf("malformed one role should not hide valid other roles: %+v", r)
	}
	i := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	i.SetNRGBA(0, 0, color.NRGBA{62, 137, 72, 255})
	i.SetNRGBA(1, 0, color.NRGBA{62, 137, 72, 254})
	i.SetNRGBA(2, 0, color.NRGBA{62, 137, 73, 255})
	a := shoreWithKey(i)
	if _, _, _, alpha := a.At(0, 0).RGBA(); alpha != 0 {
		t.Fatal("exact keyed green retained")
	}
	if a.At(1, 0) != i.At(1, 0) || a.At(2, 0) != i.At(2, 0) {
		t.Fatal("nonmatching colors damaged by key")
	}
}

func TestInstalledPenArtCPUOnly(t *testing.T) {
	root := os.Getenv("COZY_LOCAL_PEN_ART")
	if root == "" {
		t.Skip("opt-in local count only; synthetic suites always run")
	}
	r := Inspect(root)
	if r.Count != int(RoleCount) {
		t.Fatalf("expected eight exact roles, decoded %+v", r)
	}
	t.Logf("decoded %d/%d approved local pen sheets with no graphics, capture, or asset copy", r.Count, RoleCount)
}

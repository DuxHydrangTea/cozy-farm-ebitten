package desktop

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
)

func TestRiverPenDecorUsesExistingAtlasAndLeavesGateClear(t *testing.T) {
	path := image.Rect(0, 0, 16, 16)
	spots := image.Rect(0, 0, 48, 16)
	for _, k := range []r.Kind{r.Barn, r.Coop} {
		o := r.Object{Kind: k, Foot: r.At(60, 110)}
		if !r.GateCell(o, o.Foot) || r.PenRailPresent(o, o.Foot) || !riverPenDirt(k, 0, 0) || !riverPenDirt(k, 1, 0) {
			t.Fatalf("%v: no continuous path through the existing gate", k)
		}
		for _, p := range riverPenProps(k) {
			if p.x > -16 && p.x < 16 && p.y >= -32 {
				t.Fatalf("%v: prop in entry corridor: %+v", k, p)
			}
		}
		for dr := -3; dr <= 1; dr++ {
			for dc := -2; dc <= 2; dc++ {
				if !riverPenDirt(k, dr, dc) {
					continue
				}
				key, src := penDirtSource(o.Foot.Add(dr, dc))
				if !(key == "path" && src == path || key == "spots" && src.In(spots) && src.Dx() == 16 && src.Dy() == 16 && src.Min.X%16 == 0) {
					t.Fatalf("%v: not a real full soil tile: %s %v", k, key, src)
				}
			}
		}
	}
}

func TestRiverPenEggNestsReflectOnlyCurrentEggGoods(t *testing.T) {
	coop := r.Object{Kind: r.Coop, LegacyGoods: 2, Feed: 3, Herd: []r.Animal{{Goods: 0}, {Goods: 0}}}
	if n := riverPenEggNests(coop); n != 0 {
		t.Fatal("feed or old goods showed eggs", n)
	}
	coop.Herd[0].Goods = 2
	before := append([]r.Animal(nil), coop.Herd...)
	if n := riverPenEggNests(coop); n != 2 {
		t.Fatal("available eggs did not show", n)
	}
	if !reflect.DeepEqual(before, coop.Herd) {
		t.Fatal("render count mutated the herd")
	}
	coop.Herd[1].Goods = 4
	if n := riverPenEggNests(coop); n != 2 {
		t.Fatal("more nests than the two safe anchors", n)
	}
	coop.Kind = r.Barn
	if n := riverPenEggNests(coop); n != 0 {
		t.Fatal("barn milk showed as eggs", n)
	}
}

func TestRiverPenDecorRespectsAdjacentObjectsAndSoil(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	owner := -1
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			owner = i
			break
		}
	}
	if owner < 0 {
		t.Fatal("starter coop missing")
	}
	o := s.Objects[owner]
	if !g.penVisualCell(o.Foot, owner) || g.penVisualCell(o.Foot, owner+1) {
		t.Fatal("pen should not draw over a neighboring object's reserved cell")
	}
	s.Fields[o.Foot.ID()] = r.Plot{}
	if g.penVisualCell(o.Foot, owner) {
		t.Fatal("pen decor covers a field")
	}
}

// Synthetic sheets verify exact dimensions/crops and optional-art fallback.
// This is not a visual review of the owner's licensed PNGs.
func TestRiverPenDecorOptionalSheets(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Outdoor decoration"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, w, h int) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, "Outdoor decoration", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	g := &riverGame{art: map[string]*e.Image{}, artSourcePaths: map[string]string{}}
	g.loadRiverPenDecor(root)
	if len(g.art) != 0 {
		t.Fatal("missing optional sheets created fake art")
	}
	write("Water_Troughs.png", 96, 32)
	write("Nests.png", 48, 63) // rejected, not silently cropped from bad sheet
	g.loadRiverPenDecor(root)
	im := g.art[riverPenTrough]
	if im == nil || im.Bounds().Dx() != 32 || im.Bounds().Dy() != 16 || g.art[riverPenEggNest] != nil {
		t.Fatal("invalid optional frame contract")
	}
	write("Nests.png", 48, 64)
	g.loadRiverPenDecor(root)
	nest := g.art[riverPenEggNest]
	if nest == nil || nest.Bounds().Dx() != 16 || nest.Bounds().Dy() != 16 ||
		g.artSourcePaths[riverPenEggNest] != "Outdoor decoration/Nests.png" {
		t.Fatal("verified nest frame not loaded")
	}
}

func TestRiverPenDecorOwnerAlphaAndAnimalLanes(t *testing.T) {
	// Fixed owner-verified native alpha bounds, not a guessed collision box.
	// Coop draw bottom is -56; ensure intact steps and central gate lane.
	coopArt := image.Rect(-27, -171, 27, -56)
	lane := image.Rect(-8, -72, 8, -8)
	inside := image.Rect(-40, -72, 40, -8)
	full := []image.Rectangle{penSpriteRect(coopTroughAnchor, 32, 16, 14)}
	alpha := []image.Rectangle{image.Rect(1, 1, 31, 15).Add(full[0].Min)}
	for _, a := range coopNestAnchors {
		q := penSpriteRect(a, 16, 16, 14)
		full = append(full, q)
		alpha = append(alpha, image.Rect(0, 1, 16, 14).Add(q.Min))
	}
	for i, q := range full {
		if !q.In(inside) || q.Overlaps(coopArt) || q.Overlaps(lane) {
			t.Fatal("sprite clips rail, stairs or gate", q)
		}
		for j := 0; j < i; j++ {
			if q.Overlaps(full[j]) {
				t.Fatal("prop buffers overlap", q, full[j])
			}
		}
	}
	// All four hens, every shelter fraction, complete 16px horizontal lane
	// interval from State.AnimalPos, with conservative 6x2 foot envelope.
	for j := 0; j < 4; j++ {
		for n := 0; n <= 1000; n++ {
			shelter := float64(n) / 1000
			y := -16. - 32.*float64(j/2) - 16.*shelter
			left := -32. + 48.*float64(j%2)
			right := left + 16.*(1-shelter)
			for _, a := range alpha {
				if float64(a.Min.X) < right+3 && float64(a.Max.X) > left-3 && float64(a.Min.Y) < y && float64(a.Max.Y) > y-2 {
					t.Fatal("alpha hits swept animal foot", j, shelter, a)
				}
			}
		}
	}
}

func TestRiverPenDecorFullFootprintAndRealEggLifecycle(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	owner := -1
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			owner = i
			break
		}
	}
	if owner < 0 {
		t.Fatal("no starter coop")
	}
	check := func(o r.Object) {
		t.Helper()
		v := o.Anchor()
		base := image.Pt(int(v.X), int(v.Y))
		q := penSpriteRect(base.Add(coopTroughAnchor), 32, 16, 14)
		if !g.penVisualRect(o, owner, q) {
			t.Fatal("own pen trough suppressed", o.Foot, q)
		}
		for _, a := range coopNestAnchors {
			if !g.penVisualRect(o, owner, penSpriteRect(base.Add(a), 16, 16, 14)) {
				t.Fatal("own nest suppressed", a)
			}
		}
		// A non-anchor touched cell must suppress the entire prop, even for
		// a defensive malformed/externally authored field within the pen.
		p := r.At(q.Min.Y/16, q.Min.X/16)
		anchor := r.At((base.Y+coopTroughAnchor.Y)/16, (base.X+coopTroughAnchor.X)/16)
		if p == anchor {
			t.Fatal("not a non-anchor test")
		}
		s.Fields[p.ID()] = r.Plot{}
		if g.penVisualRect(o, owner, q) || !g.penVisualCell(anchor, owner) {
			t.Fatal("center-only field guard survived")
		}
		delete(s.Fields, p.ID())
		if g.penVisualRect(o, owner, image.Rect(-1, 0, 16, 16)) {
			t.Fatal("off-world art accepted")
		}
		rail := o.Foot.Add(-1, -3)
		if g.penVisualRect(o, owner, image.Rect(rail.Col*16, rail.Row*16, (rail.Col+1)*16, (rail.Row+1)*16)) {
			t.Fatal("same-owner rail cell accepted")
		}
	}
	check(s.Objects[owner])
	// Real feed and dawn production; two visible nests never cap real eggs.
	if s.FeedPen(owner) != 6 {
		t.Fatal("feed")
	}
	s.Advance(r.Day * 2)
	if s.PenCollection(owner).ProductOnHand != 4 || riverPenEggNests(s.Objects[owner]) != 2 {
		t.Fatal("dawn quantity")
	}
	before, _ := json.Marshal(s)
	for range 20 {
		_ = riverPenEggNests(s.Objects[owner])
		check(s.Objects[owner])
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("visual guard/count changed serialized state")
	}
	// Move the actual selected pen with all four eggs still on-hand. Queue
	// only current-world props, and ensure no stale old depth/position remains.
	g.art = map[string]*e.Image{riverPenTrough: e.NewImage(32, 16), riverPenEggNest: e.NewImage(16, 16)}
	defer g.art[riverPenTrough].Deallocate()
	defer g.art[riverPenEggNest].Deallocate()
	queued := func() []int {
		var ys []int
		for i, o := range s.Objects {
			if o.Kind == r.Coop {
				g.queueRiverPenProps(i, o, 0, 0, 1, "", riverLampLighting{}, func(y int, _ func()) { ys = append(ys, y) })
			}
		}
		return ys
	}
	old := s.Objects[owner]
	oldHerd := append([]r.Animal(nil), old.Herd...)
	oldQueue := queued()
	if len(oldQueue) != 3 {
		t.Fatal("old 2 nests + trough queue", oldQueue)
	}
	moved := false
	for row := 54; row < 76 && !moved; row++ {
		for col := 77; col < 117; col++ {
			p := r.At(row, col)
			if p.Row == old.Foot.Row || old.Covers(p) {
				continue
			}
			o := old
			o.Foot = p
			if s.Place(o, owner, false) == "" && s.Place(o, owner, true) == "" {
				moved = true
				break
			}
		}
	}
	if !moved {
		t.Fatal("no legal relocated pen fixture")
	}
	current := s.Objects[owner]
	check(current)
	if current.Covers(old.Foot) || s.Index(old.Foot) == owner || s.Index(current.Foot) != owner || !r.GateCell(current, current.Foot) || !s.Fits(current.Foot.Center()) || !reflect.DeepEqual(current.Herd, oldHerd) || current.Feed != old.Feed || s.PenCollection(owner).ProductOnHand != 4 {
		t.Fatal("ordinary move changed old index/pen gate/herd/eggs", old.Foot, current.Foot)
	}
	newQueue := queued()
	if len(newQueue) != 3 || reflect.DeepEqual(oldQueue, newQueue) {
		t.Fatal("decor did not move with coop", oldQueue, newQueue)
	}
	for _, y := range newQueue {
		if y != int(current.Anchor().Y)-35 {
			t.Fatal("old y-sort depth replayed", y)
		}
	}
	// Legal exterior crop must respect the existing one-cell cultivation
	// clearance around interactive pens. Use actual Hoe on the next ring;
	// the entirely interior prop buffers must keep all three visuals.
	adjacent := false
	for dr := -7; dr <= 2 && !adjacent; dr++ {
		for dc := -5; dc <= 5; dc++ {
			p := current.Foot.Add(dr, dc)
			if current.Covers(p) || !p.Valid() || !(dr == -7 || dr == 2 || dc == -5 || dc == 5) {
				continue
			}
			if s.Use(r.Hoe, p, r.At(1, 0), 0) == 1 {
				adjacent = true
				break
			}
		}
	}
	if !adjacent || !reflect.DeepEqual(newQueue, queued()) {
		t.Fatal("legal exterior plot fixture or interior queue", adjacent, newQueue, queued())
	}
	if got := s.CollectPenYield(owner); got.ProductToBag != 4 || s.BagQty(r.EggItem) != 4 || riverPenEggNests(s.Objects[owner]) != 0 || s.CollectPenYield(owner).Taken() != 0 || len(queued()) != 1 {
		t.Fatal("actual collected quantity or remaining trough changed", got)
	}
	// A whole sprite crossing into a foreign object's tile is rejected.
	foreign := s.Objects[0].Foot
	fq := image.Rect(foreign.Col*16-1, foreign.Row*16, (foreign.Col+1)*16, (foreign.Row+1)*16)
	if g.penVisualRect(s.Objects[owner], owner, fq) {
		t.Fatal("foreign footprint accepted")
	}
}

func TestRiverPenDecorDirtSourceAllCells(t *testing.T) {
	seen := map[int]bool{}
	for i := 0; i < r.Size; i++ {
		p := r.From(i)
		key, q := penDirtSource(p)
		switch key {
		case "path":
			if q != image.Rect(0, 0, 16, 16) {
				t.Fatal(q)
			}
		case "spots":
			if q.Dx() != 16 || q.Dy() != 16 || q.Min.Y != 0 || q.Min.X < 0 || q.Max.X > 48 || q.Min.X%16 != 0 {
				t.Fatal(q)
			}
			seen[q.Min.X] = true
		default:
			t.Fatal("unexpected dirt art", key)
		}
	}
	if len(seen) != 3 {
		t.Fatal("missing verified Path_Decoration variation", seen)
	}
}

func TestRiverPenDecorExteriorLampGuardActualPlot(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	owner := -1
	var o r.Object
	for i, v := range s.Objects {
		if v.Kind == r.Barn {
			owner = i
			o = v
			break
		}
	}
	if owner < 0 {
		t.Fatal("starter barn missing")
	}
	// Select an actual legal moved barn with clear exterior lamp footprint.
	var lp penProp
	for _, p := range riverPenProps(r.Barn) {
		if p.kind == r.Lamp {
			lp = p
		}
	}
	var rect image.Rectangle
	ok := false
	for row := 54; row < 76 && !ok; row++ {
		for col := 77; col < 117; col++ {
			candidate := o
			candidate.Foot = r.At(row, col)
			if candidate.Foot == o.Foot || s.Place(candidate, owner, false) != "" {
				continue
			}
			a := candidate.Anchor()
			q := penSpriteRect(image.Pt(int(a.X)+lp.x, int(a.Y)+lp.y), 16, 48, 48)
			if !g.penVisualRect(candidate, owner, q) {
				continue
			}
			if s.Place(candidate, owner, true) == "" {
				o = s.Objects[owner]
				rect = q
				ok = true
				break
			}
		}
	}
	if !ok || !g.penVisualRect(o, owner, rect) {
		t.Fatal("no legal exterior prop fixture")
	}
	// A genuine cultivated exterior tile at the lamp top edge, not its anchor.
	anchor := r.At((int(o.Anchor().Y)+lp.y)/16, (int(o.Anchor().X)+lp.x)/16)
	planted := false
	var prepared r.Cell
	for row := rect.Min.Y / 16; row <= (rect.Max.Y-1)/16 && !planted; row++ {
		for col := rect.Min.X / 16; col <= (rect.Max.X-1)/16; col++ {
			p := r.At(row, col)
			if p == anchor || o.Covers(p) {
				continue
			}
			if s.Use(r.Hoe, p, r.At(1, 0), 0) == 1 {
				planted = true
				prepared = p
				break
			}
		}
	}
	if !planted || !g.penVisualCell(anchor, owner) || g.penVisualRect(o, owner, rect) {
		t.Fatal("actual nonanchor adjacent crop did not suppress exterior lamp")
	}
	if s.Use(r.Clear, prepared, r.At(1, 0), 0) != 1 || !g.penVisualRect(o, owner, rect) {
		t.Fatal("removing actual plot did not restore optional sprite")
	}
	s.Stock[r.Bloom]++ // Disposable fixture stock; ordinary placement still validates all geometry.
	if why := s.Place(r.Object{Kind: r.Bloom, Foot: prepared}, -1, true); why != "" {
		t.Fatal("legal adjacent decoration fixture", why)
	}
	if s.Index(prepared) < 0 || !g.penVisualCell(anchor, owner) || g.penVisualRect(o, owner, rect) {
		t.Fatal("actual foreign nonanchor prop did not suppress exterior lamp")
	}
}

func TestRiverPenDecorRimClipsNativePerimeterExhaustive(t *testing.T) {
	// All eight neighbors independently grass / dirt / unavailable (6561
	// neighborhoods): verify exact pixel coverage, source atlas and no overlap.
	neighbors := [8]image.Point{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}
	for mask := 0; mask < 6561; mask++ {
		state := map[image.Point]int{{}: 1}
		v := mask
		for _, p := range neighbors {
			state[p] = v % 3
			v /= 3
		}
		joined := func(x, y int) bool { return state[image.Pt(x, y)] == 1 }
		grass := func(x, y int) bool { return state[image.Pt(x, y)] == 0 }
		parts, n := penDirtRim(joined, grass)
		var counts [16][16]int
		for _, p := range parts[:n] {
			if !p.Source.In(image.Rect(0, 0, 48, 80)) || p.Source.Empty() || !p.Dest.In(image.Rect(0, 0, 16, 16)) || p.Dest.Empty() || p.Source.Size() != p.Dest.Size() || p.Source.Min.X%16 != p.Dest.Min.X || p.Source.Min.Y%16 != p.Dest.Min.Y || p.Source.Min.X >= 32 && p.Source.Min.Y >= 48 {
				t.Fatal("invalid native strip", mask, p)
			}
			for y := p.Dest.Min.Y; y < p.Dest.Max.Y; y++ {
				for x := p.Dest.Min.X; x < p.Dest.Max.X; x++ {
					counts[y][x]++
				}
			}
		}
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				// Independently derive the permitted union from the actual grass
				// side(s), or a true concave grass corner between two dirt sides.
				dx, dy := 1, 1
				if x < 8 {
					dx = -1
				}
				if y < 8 {
					dy = -1
				}
				xBand := x < 4 || x >= 12
				yBand := y < 4 || y >= 12
				want := 0
				if (xBand && grass(dx, 0)) || (yBand && grass(0, dy)) || (xBand && yBand && joined(dx, 0) && joined(0, dy) && grass(dx, dy)) {
					want = 1
				}
				if counts[y][x] != want {
					t.Fatalf("mask=%d pixel=%d,%d rim paints %d want %d", mask, x, y, counts[y][x], want)
				}
				if x >= 4 && x < 12 && y >= 4 && y < 12 && counts[y][x] != 0 {
					t.Fatal("soil core overwritten", mask, x, y)
				}
			}
		}
	}
	// Verified Grass_Tiles_3 north edge is atlas [16,80] relative [16,0].
	parts, n := penDirtRim(func(x, y int) bool { return x != 0 || y != -1 }, func(x, y int) bool { return x == 0 && y == -1 })
	want := []penDirtRimPart{{image.Rect(16, 0, 24, 4), image.Rect(0, 0, 8, 4)}, {image.Rect(24, 0, 32, 4), image.Rect(8, 0, 16, 4)}}
	if !reflect.DeepEqual(parts[:n], want) {
		t.Fatal("wrong verified north rim", parts[:n])
	}
}

func TestRiverPenDecorRimActualStarterAndJoinedTracks(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	before, _ := json.Marshal(s)
	for i, o := range s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		dirt := func(p r.Cell) bool {
			return riverPenDirt(o.Kind, p.Row-o.Foot.Row, p.Col-o.Foot.Col) && !r.PenRailPresent(o, p) && g.penVisualCell(p, i)
		}
		grass := func(p r.Cell) bool { return g.penVisualCell(p, i) && !r.PenRailPresent(o, p) }
		for dr := 0; dr <= 1; dr++ {
			if !dirt(o.Foot.Add(dr, 0)) {
				t.Fatal("starter gate core blocked", o.Kind, dr)
			}
		}
		for dr := -3; dr <= 1; dr++ {
			for dc := -2; dc <= 2; dc++ {
				p := o.Foot.Add(dr, dc)
				if !dirt(p) {
					continue
				}
				if r.PenRailPresent(o, p) || !g.penVisualCell(p, i) {
					t.Fatal("invalid dirt cell", p)
				}
				parts, n := penDirtRim(func(x, y int) bool { return dirt(p.Add(y, x)) }, func(x, y int) bool { return grass(p.Add(y, x)) })
				for _, v := range parts[:n] {
					for _, q := range []struct {
						dx, dy int
						mid    image.Rectangle
					}{{0, -1, image.Rect(4, 0, 12, 4)}, {0, 1, image.Rect(4, 12, 12, 16)}, {-1, 0, image.Rect(0, 4, 4, 12)}, {1, 0, image.Rect(12, 4, 16, 12)}} {
						if dirt(p.Add(q.dy, q.dx)) && v.Dest.Overlaps(q.mid) {
							t.Fatal("actual joined edge blocked", p, q, v)
						}
					}
				}
			}
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("rim geometry mutated state")
	}
}

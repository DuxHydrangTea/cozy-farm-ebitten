package desktop

import (
	"encoding/json"
	"image"
	"testing"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// QA fixture uses the same public Place/Remove APIs as a player layout. Only
// level/animals are seeded directly until the separate L2 purchase is present.
func customRenderPenFixture(t testing.TB, kind r.Kind) (*r.State, int, r.Cell) {
	t.Helper()
	s := r.New()
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		if !o.Kind.Interactive() && o.Foot.Row >= 69 && o.Foot.Row <= 93 && o.Foot.Col >= 108 && o.Foot.Col <= 136 {
			if !s.Remove(i) {
				t.Fatal("fixture cleanup", o.Foot)
			}
		}
	}
	foot, gate := r.At(76, 122), r.At(87, 122)
	s.Stock[kind], s.Stock[r.Fence], s.Stock[r.Gate] = 1, 100, 10
	o, ok := s.NewCustomPenObject(kind, foot)
	if !ok {
		t.Fatal("custom proposal")
	}
	if why := s.Place(o, -1, true); why != "" {
		t.Fatal("custom placement", why)
	}
	i := s.Index(foot)
	s.Objects[i].Pen.Level = 3
	s.InvalidatePenLayout()
	if why := s.Place(r.Object{Kind: r.Gate, Foot: gate}, -1, true); why != "" {
		t.Fatal("gate placement", why)
	}
	for row := 72; row <= 87; row++ {
		for col := 112; col <= 132; col++ {
			p := r.At(row, col)
			if (row == 72 || row == 87 || col == 112 || col == 132) && p != gate {
				if why := s.Place(r.Object{Kind: r.Fence, Foot: p}, -1, true); why != "" {
					t.Fatal("fence placement", p, why)
				}
			}
		}
	}
	i = s.Index(foot)
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	for range 12 {
		s.NextAnimal++
		s.Objects[i].Herd = append(s.Objects[i].Herd, r.Animal{ID: s.NextAnimal})
	}
	s.PreparePenLayouts()
	status, ok := s.PenStatusAt(i)
	if !ok || !status.PenLayoutValid() || status.Capacity != 12 {
		t.Fatalf("fixture not a valid 12-animal pen: %+v", status)
	}
	return s, i, r.At(72, 118)
}

func TestCustomPenRenderHeadingsCullingAndShelter(t *testing.T) {
	for _, kind := range []r.Kind{r.Barn, r.Coop} {
		t.Run(r.Catalog[kind].Name, func(t *testing.T) {
			s, i, gap := customRenderPenFixture(t, kind)
			g := &riverGame{s: s, frame: 137}
			g.updateRiverAnimalHeadings()
			o := s.Objects[i]
			ref, _ := s.PenRefAt(i)
			// Physics-authoritative poses and visible depth entries.
			durable, _ := json.Marshal(s)
			full := 0
			g.queueCustomPenAnimals(i, o, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, func(depth int, _ func()) { full++ })
			if full != 12 {
				t.Fatal("full frame herd", full)
			}
			offHouse := false
			for j, a := range o.Herd {
				p, _, v := g.customPenAnimalPose(i, j, ref)
				actual, visible := s.LivestockPoseAt(i, j, float64(g.frame%120)/120)
				want := actual.Position
				if !v || !visible || p != want {
					t.Fatal("renderer departed from actual pose", j, p, want)
				}
				if g.animalHeadings.pen[a.ID].pos != p {
					t.Fatal("stale heading", a.ID)
				}
				x0, y0 := int(p.X)-8, int(p.Y)-8
				dx, dy := int(o.Anchor().X)-x0, int(o.Anchor().Y)-y0
				if dx >= -100 && dx <= 16+100 && dy >= -20 && dy <= 16+210 {
					t.Logf("near house pose %d at %v offset %d,%d", j, p, dx, dy)
					continue
				}
				offHouse = true
				local := 0
				g.queueCustomPenAnimals(i, o, x0, y0, 16, 16, func(depth int, _ func()) { local++ })
				if local == 0 {
					t.Fatal("offscreen house hid visible herd", j)
				}
			}
			if !offHouse {
				t.Fatal("fixture lacks a far from house pose")
			}
			next, _ := json.Marshal(s)
			if string(durable) != string(next) {
				t.Fatal("render queries mutated durable state")
			}
			if !s.Remove(s.Index(gap)) {
				t.Fatal("failed to open fence")
			}
			s.PreparePenLayouts()
			i = s.Index(o.Foot)
			o = s.Objects[i]
			ref, _ = s.PenRefAt(i)
			g.frame++
			g.updateRiverAnimalHeadings()
			for j, a := range o.Herd {
				if p, _, v := g.customPenAnimalPose(i, j, ref); v || p != (world.Vec{}) {
					t.Fatal("sheltered pose rendered", j, p)
				}
				if _, ok := g.animalHeadings.pen[a.ID]; ok {
					t.Fatal("sheltered heading retained", a.ID)
				}
			}
			n := 0
			g.queueCustomPenAnimals(i, o, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, func(int, func()) { n++ })
			if n != 0 || len(o.Herd) != 12 {
				t.Fatal("invalid pen rendered or lost herd", n, len(o.Herd))
			}
			s.Stock[r.Fence]++
			if why := s.Place(r.Object{Kind: r.Fence, Foot: gap}, -1, true); why != "" {
				t.Fatal("repair", why)
			}
			s.PreparePenLayouts()
			i = s.Index(o.Foot)
			o = s.Objects[i]
			g.frame++
			g.updateRiverAnimalHeadings()
			n = 0
			g.queueCustomPenAnimals(i, o, 0, 0, r.Cols*r.Tile, r.Rows*r.Tile, func(int, func()) { n++ })
			if n != 12 {
				t.Fatal("repair didn't reveal all animals", n)
			}
		})
	}
}

func TestCustomPenRenderHouseDepthPreservesStandardConversion(t *testing.T) {
	for _, kind := range []r.Kind{r.Barn, r.Coop} {
		old := r.Object{Kind: kind, Foot: r.At(90, 92)}
		custom := old
		custom.Foot = old.Foot.Add(-4, 0)
		custom.Pen = &r.PenMeta{ID: 1, Schema: r.PenMetaSchema, Mode: r.PenCustom, Level: 3}
		if groundY(old) != groundY(custom) {
			t.Fatal("house shifted vertically", kind)
		}
		for q := range custom.Cells {
			if r.PenRailPresent(custom, q) {
				t.Fatal("custom has integrated rail", q)
			}
		}
	}
}

func TestCustomPenRenderTroughAuthority(t *testing.T) {
	for _, kind := range []r.Kind{r.Barn, r.Coop} {
		s, i, _ := customRenderPenFixture(t, kind)
		status, ok := s.PenRenderStatusAt(i)
		rect, valid := customPenTroughRect(status)
		if !ok || !valid || rect.Dx() != 32 || rect.Dy() != 16 {
			t.Fatal("world trough authority rejected", status, rect)
		}
		cells := status.TroughCells
		left := min(cells[0].Col, cells[1].Col)
		want := image.Rect(left*r.Tile, cells[0].Row*r.Tile, (left+2)*r.Tile, (cells[0].Row+1)*r.Tile)
		if rect != want {
			t.Fatal("asset footprint differs from world reservation", rect, want)
		}
		malformed := status
		malformed.TroughAnchor.X++
		if _, ok := customPenTroughRect(malformed); ok {
			t.Fatal("guessed offset accepted")
		}
		malformed = status
		malformed.TroughCells = malformed.TroughCells[:1]
		if _, ok := customPenTroughRect(malformed); ok {
			t.Fatal("single tile accepted")
		}
		malformed = status
		malformed.Reason = r.PenOpenBoundary
		if _, ok := customPenTroughRect(malformed); ok {
			t.Fatal("invalid pen props accepted")
		}
	}
}

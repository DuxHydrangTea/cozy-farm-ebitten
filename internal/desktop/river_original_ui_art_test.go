package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

type originalUIFixture struct {
	scene, suffix string
	keys          []string
	draw          func(*riverGame, *e.Image)
	controls      func(*riverGame) any
	giftAction    int
	setup         func(*riverGame)
}

var originalUIFixtures = []originalUIFixture{
	{"resident-orders-ready", "", []string{"resident_order"}, (*riverGame).drawResidentOrders, func(g *riverGame) any { return g.residentBoardButtons() }, 0, nil},
	{"collection-partial", "", []string{"collection_journal", "milestone_reward"}, (*riverGame).drawCollectionPanel, func(g *riverGame) any { return g.collectionControls(g.collectionProject()) }, 0, nil},
	{"market-stall-stock", "", []string{"market_stall"}, (*riverGame).drawPlayerMarket, func(g *riverGame) any { return g.marketButtons() }, 0, nil},
	{"market-fair-open", "", []string{"market_stall"}, (*riverGame).drawPlayerMarket, func(g *riverGame) any { return g.marketButtons() }, 0, nil},
	{"kitchen-book", "", []string{"kitchen_recipe"}, (*riverGame).drawKitchen, func(g *riverGame) any { return g.kitchenButtons() }, 0, nil},
}

func affinityControlsForArt(g *riverGame) any { return g.affinityButtons() }

var originalGiftFixtures = []originalUIFixture{
	{"affinity-diary", "", []string{"affinity_gift"}, (*riverGame).drawAffinity, affinityControlsForArt, affGift, nil},
	{"affinity-diary", "-pressed", []string{"affinity_gift"}, (*riverGame).drawAffinity, affinityControlsForArt, affGift, func(g *riverGame) {
		g.stepAffinityInput(riverCollectionInput{focused: true, x: 520, y: 390, press: true, down: true})
	}},
	{"affinity-preview", "", []string{"affinity_gift"}, (*riverGame).drawAffinity, affinityControlsForArt, affConfirm, nil},
	{"affinity-preview", "-pressed", []string{"affinity_gift"}, (*riverGame).drawAffinity, affinityControlsForArt, affConfirm, func(g *riverGame) {
		g.stepAffinityInput(riverCollectionInput{focused: true})
		g.stepAffinityInput(riverCollectionInput{focused: true, x: 700, y: 535, press: true, down: true})
	}},
	{"affinity-gift-list", "", nil, (*riverGame).drawAffinity, affinityControlsForArt, 0, nil},
	{"affinity-receipt", "", nil, (*riverGame).drawAffinity, affinityControlsForArt, affGift, nil},
	{"affinity-empty", "", nil, (*riverGame).drawAffinity, affinityControlsForArt, affGift, nil},
	{"affinity-remote", "", nil, (*riverGame).drawAffinity, affinityControlsForArt, affGift, nil},
	{"affinity-diary", "-empty-bag", nil, (*riverGame).drawAffinity, affinityControlsForArt, affGift, func(g *riverGame) { g.s.Economy.Bag = map[r.FarmItem]int{} }},
	// Synthetic terminal score solely exercises the existing disabled draw path.
	{"affinity-diary", "-max", nil, (*riverGame).drawAffinity, affinityControlsForArt, affGift, func(g *riverGame) {
		rec := g.s.Economy.Affinity.Residents["lien"]
		rec.Score = 100
		g.s.Economy.Affinity.Residents["lien"] = rec
	}},
	{"affinity-story", "", nil, (*riverGame).drawAffinity, affinityControlsForArt, 0, nil},
}

func makeOriginalUIFixture(t *testing.T, f originalUIFixture, reduced bool) *riverGame {
	t.Helper()
	g := farmCheckGame()
	fontBytes, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	face, err := text.NewGoTextFaceSource(bytes.NewReader(fontBytes))
	if err != nil {
		t.Fatal(err)
	}
	g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}, reduced: reduced}
	if err := g.prepareRiverFarmQAScene(f.scene); err != nil {
		t.Fatal(err)
	}
	if err := g.loadOriginalFood(); err != nil {
		t.Fatal(err)
	}
	if f.setup != nil {
		f.setup(g)
	}
	return g
}
func TestOriginalUIDrawOnly(t *testing.T) {
	fixtures := append(append([]originalUIFixture(nil), originalUIFixtures...), originalGiftFixtures...)
	for _, f := range fixtures {
		for _, reduced := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s%s/reduced=%t", f.scene, f.suffix, reduced), func(t *testing.T) {
				g := makeOriginalUIFixture(t, f, reduced)
				if g.affinityModal() {
					defer g.closeAffinity(false)
				}
				before, err := json.Marshal(g.s)
				if err != nil {
					t.Fatal(err)
				}
				controls := f.controls(g)
				panel := g.affinityPanel
				giftEnabled := len(f.keys) == 1 && f.keys[0] == "affinity_gift"
				if f.giftAction != 0 {
					matched := false
					for _, b := range g.affinityButtons() {
						if b.id == f.giftAction {
							matched = true
							if b.enabled != giftEnabled {
								t.Fatalf("wrong fixture eligibility: %#v", b)
							}
							label := "Tặng quà · chọn 1 món"
							want := box{490, 369, 633, 46}
							if f.giftAction == affConfirm {
								label = "Tặng 1 món"
								want = box{670, 515, 260, 48}
							}
							if b.label != label || b.b != want {
								t.Fatalf("changed gift label/geometry %#v", b)
							}
							if giftEnabled && g.ui.measure(label, 19) > float64(b.b.w-58) {
								t.Fatal("gift label does not fit beside icon")
							}
						}
					}
					if !matched {
						t.Fatal("required gift action missing")
					}
				}
				if f.suffix == "-pressed" && panel.pressed != f.giftAction {
					t.Fatal("pressed fixture not armed")
				}
				dst := e.NewImage(1280, 720)
				defer dst.Deallocate()
				f.draw(g, dst)
				for _, key := range f.keys {
					im := g.art[originalUIPrefix+key]
					if im == nil || im.Bounds() != image.Rect(0, 0, 16, 16) {
						t.Fatalf("missing cached %s", key)
					}
					f.draw(g, dst)
					if g.art[originalUIPrefix+key] != im {
						t.Fatalf("texture reloaded %s", key)
					}
				}
				if (g.art[originalUIPrefix+"affinity_gift"] != nil) != giftEnabled {
					t.Fatal("gift icon availability mismatch")
				}
				after, err := json.Marshal(g.s)
				if err != nil {
					t.Fatal(err)
				}
				if string(before) != string(after) || !reflect.DeepEqual(controls, f.controls(g)) || !reflect.DeepEqual(panel, g.affinityPanel) {
					t.Fatal("decorative draw changed gameplay, panel or controls")
				}
			})
		}
	}
}

// Opt-in GPU captures use real panel draws on synthetic no-save QA states.
// Existing item fallback stamps are deliberate; no proprietary art, physical
// input or full-world capture is claimed.
func TestRecordOriginalUIFixturePanels(t *testing.T) {
	out := os.Getenv("COZY_ORIGINAL_UI_FIXTURE_DIR")
	if out == "" {
		t.Skip("opt-in display capture")
	}
	if stat, err := os.Stat(out); err != nil || !stat.IsDir() {
		t.Fatal("capture directory must already exist")
	}
	var rows []originalUICapture
	fixtures := append(append([]originalUIFixture(nil), originalUIFixtures...), originalGiftFixtures...)
	for _, f := range fixtures {
		for _, reduced := range []bool{false, true} {
			g := makeOriginalUIFixture(t, f, reduced)
			if g.affinityModal() {
				defer g.closeAffinity(false)
			}
			rows = append(rows, originalUICapture{f, g, reduced})
		}
	}
	q := &originalUIFilm{rows: rows, out: out}
	e.SetWindowSize(1280, 720)
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil {
		t.Fatal(q.err)
	}
	if q.i != len(rows) {
		t.Fatal("incomplete renderer captures", q.i)
	}
}

type originalUICapture struct {
	f       originalUIFixture
	g       *riverGame
	reduced bool
}
type originalUIFilm struct {
	rows []originalUICapture
	out  string
	i    int
	err  error
}

func (q *originalUIFilm) Layout(int, int) (int, int) { return 1280, 720 }
func (q *originalUIFilm) Update() error {
	if q.i >= len(q.rows) || q.err != nil {
		return e.Termination
	}
	return nil
}
func (q *originalUIFilm) Draw(dst *e.Image) {
	if q.i >= len(q.rows) || q.err != nil {
		return
	}
	row := q.rows[q.i]
	dst.Fill(color.RGBA{R: 37, G: 56, B: 48, A: 255})
	row.f.draw(row.g, dst)
}
func (q *originalUIFilm) DrawFinalScreen(screen e.FinalScreen, offscreen *e.Image, geo e.GeoM) {
	e.DefaultDrawFinalScreen(screen, offscreen, geo)
	if q.i >= len(q.rows) || q.err != nil {
		return
	}
	row := q.rows[q.i]
	for _, size := range [][2]int{{1280, 720}, {960, 600}} {
		w, h := size[0], size[1]
		frame := e.NewImage(w, h)
		frame.Fill(color.Black)
		scale := float64(w) / 1280
		op := e.DrawImageOptions{}
		op.GeoM.Scale(scale, scale)
		op.GeoM.Translate(0, (float64(h)-720*scale)/2)
		if scale < 1 {
			op.Filter = e.FilterLinear
		}
		frame.DrawImage(offscreen, &op)
		name := fmt.Sprintf("%s%s-reduced-%t-%dx%d.png", row.f.scene, row.f.suffix, row.reduced, w, h)
		q.err = (&riverCropReview{capture: filepath.Join(q.out, name)}).write(frame)
		frame.Deallocate()
		if q.err != nil {
			return
		}
	}
	q.i++
}

package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"testing"

	"cozyfarm.local/golang/internal/desktop/art/original_food"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

func TestFlourArtPreservesCatalog(t *testing.T) {
	got, ok := r.FarmItemInfo(r.FlourItem)
	if !ok || got != (r.ItemInfo{ID: 67, Name: "Bột mì", IconKey: "processed.flour", BasePrice: 8, Category: r.CategoryProcessed, Sellable: true}) {
		t.Fatal("flour identity changed", got)
	}
	g := farmCheckGame()
	if err := g.loadOriginalFood(); err != nil {
		t.Fatal(err)
	}
	im := g.originalFoodIcon(r.FlourItem)
	if im == nil || im.Bounds() != image.Rect(0, 0, 16, 16) {
		t.Fatal("missing flour art")
	}
	if g.originalFoodIcon(r.FlourItem) != im || g.originalFoodIcon(r.EggItem) != nil || g.originalFoodIcon(r.RationItem) != nil {
		t.Fatal("unexpected cache/binding")
	}
}

// Opt-in native rendering through real UI drawing routines with project-owned
// embedded flour pixels, synthetic disposable states and a bundled test font.
// No ignored atlas or real save required. Each 32 px pattern must exactly match
// the approved opaque pixels; no B-stamp or any fallback can pass.
func TestRenderFlourIconPanels(t *testing.T) {
	if os.Getenv("COZY_FLOUR_RENDER_TEST") != "1" {
		t.Skip("opt-in native Ebitengine render")
	}
	face, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	sprite, err := originalfood.Load("flour_sack")
	if err != nil {
		t.Fatal(err)
	}
	var checks []flourPanelCheck
	for _, reduced := range []bool{false, true} {
		for _, sz := range [][2]int{{960, 600}, {1280, 720}} {
			newGame := func() *riverGame {
				g := farmCheckGame()
				g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}, reduced: reduced}
				if err := g.loadOriginalFood(); err != nil {
					t.Fatal(err)
				}
				// A deliberately different, synthetic atlas tests the shared
				// drawer does not accidentally replace flour with an atlas cell.
				g.art["hotbarFood"] = e.NewImage(128, 192)
				g.art["hotbarFood"].Fill(color.RGBA{255, 0, 255, 255})
				return g
			}
			kitchen := newGame()
			if err := kitchen.prepareRiverFarmQAScene("kitchen-variants-bread"); err != nil {
				t.Fatal(err)
			}
			kitchen.kitchenViewport(sz[0], sz[1])
			if kitchen.kitchenPanel.ticket == nil {
				t.Fatal("no bread preview")
			}
			bag := newGame()
			bag.s.Economy.Bag[r.FlourItem] = 3
			market := newGame()
			if _, err := market.preparePlayerMarketQA("market-stall-stock"); err != nil {
				t.Fatal(err)
			}
			for i, id := range market.marketItems() {
				if id == r.FlourItem {
					market.marketPanel.page = i / marketPageSize
				}
			}
			journal := newGame()
			if err := collectionQAProcessed(journal.s, false); err != nil {
				t.Fatal(err)
			}
			journal.journalUI = riverCollectionPanel{owner: journal.s, group: "processed", focus: "group:processed", neutral: true}
			journal.collectionNatureReady = true
			journal.collectionSync()
			cases := []struct {
				name string
				draw func(*e.Image)
			}{
				{"kitchen", kitchen.drawKitchen},
				{"town-bag", func(dst *e.Image) { bag.drawTownBook(dst, false) }},
				{"market", market.drawPlayerMarket},
				{"journal", journal.drawCollectionPanel},
			}
			for _, c := range cases {
				checks = append(checks, flourPanelCheck{fmt.Sprintf("%s %dx%d reduced=%t", c.name, sz[0], sz[1], reduced), c.draw, sz})
			}
		}
	}
	p := &flourPanelProof{checks: checks, sprite: sprite, t: t}
	e.SetWindowSize(960, 600)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(p); err != nil {
		t.Fatal(err)
	}
	if p.err != nil {
		t.Fatal(p.err)
	}
	if p.i != len(checks) {
		t.Fatalf("only rendered %d/%d", p.i, len(checks))
	}
}

type flourPanelCheck struct {
	name string
	draw func(*e.Image)
	size [2]int
}
type flourPanelProof struct {
	checks []flourPanelCheck
	sprite image.Image
	t      *testing.T
	i      int
	err    error
}

func (p *flourPanelProof) Layout(int, int) (int, int) { return 1280, 720 }
func (p *flourPanelProof) Update() error {
	if p.err != nil || p.i == len(p.checks) {
		return e.Termination
	}
	check := p.checks[p.i]
	e.SetWindowSize(check.size[0], check.size[1])
	return nil
}
func (p *flourPanelProof) Draw(dst *e.Image) {
	if p.err != nil || p.i == len(p.checks) {
		return
	}
	c := p.checks[p.i]
	stage := e.NewImageWithOptions(image.Rect(0, 0, 1280, 720), &e.NewImageOptions{Unmanaged: true})
	defer stage.Deallocate()
	stage.Fill(color.RGBA{44, 58, 48, 255})
	c.draw(stage)
	pix := make([]byte, 1280*720*4)
	stage.ReadPixels(pix)
	if !flourPatternFound(pix, p.sprite) {
		p.err = fmt.Errorf("approved 32px flour pattern absent: %s", c.name)
		return
	}
	dst.DrawImage(stage, nil)
	p.t.Log(c.name, "exact approved nearest-neighbor opaque pattern PASS")
	p.i++
}
func flourPatternFound(pix []byte, sprite image.Image) bool {
	type point struct {
		x, y int
		rgba [4]byte
	}
	var pts []point
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			rr, gg, bb, aa := sprite.At(x, y).RGBA()
			if aa == 0 {
				continue
			}
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					pts = append(pts, point{x*2 + dx, y*2 + dy, [4]byte{byte(rr >> 8), byte(gg >> 8), byte(bb >> 8), 255}})
				}
			}
		}
	}
	for y := 0; y <= 720-32; y++ {
		for x := 0; x <= 1280-32; x++ {
			match := true
			for _, p := range pts {
				i := 4 * ((y+p.y)*1280 + x + p.x)
				if !bytes.Equal(pix[i:i+4], p.rgba[:]) {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
	}
	return false
}

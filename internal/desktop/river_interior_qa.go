package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// These unsaved scenes use the real entrance, input/quote/commit path,
// persisted starter and actual catalog; only disposable funds and cursor
// positions are staged. Render uses the licensed local asset pack.
func (g *riverGame) prepareInteriorQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "interior-") {
		return false, nil
	}
	switch scene {
	case "interior-starter", "interior-empty", "interior-decorated", "interior-decorated-f8", "interior-preview", "interior-blocked", "interior-review":
	default:
		return true, fmt.Errorf("unknown interior scene %s", scene)
	}
	if g.path != "" || !g.interiorArtReady {
		return true, fmt.Errorf("%s: requires unsaved River and verified local interior art (%v)", scene, g.interiorArtError)
	}
	return true, g.runInteriorQA(scene)
}
func (g *riverGame) runInteriorQA(scene string) error {
	s := g.s
	s.Player = s.Objects[0].Door().Center()
	g.dir = r.At(-1, 0)
	before := s.Minutes
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
		return err
	}
	if !s.InInterior() || s.Minutes != before || len(s.InteriorPlacements()) != 1 || s.Economy.TransactionSeq != 0 {
		return fmt.Errorf("interior starter/door flow failed")
	}
	if scene == "interior-starter" {
		return nil
	}
	step := func(in riverInteriorInput) bool { in.focused = true; return g.stepInterior(in) }
	click := func(b box) {
		x, y := b.x+b.w/2, b.y+b.h/2
		step(riverInteriorInput{mx: x, my: y, press: true})
		step(riverInteriorInput{mx: x, my: y, release: true})
	}
	selectCursor := func(x, y int) {
		sx, sy := interiorScreenPoint(x, y)
		step(riverInteriorInput{mx: int(sx), my: int(sy), press: true})
		step(riverInteriorInput{mx: int(sx), my: int(sy), release: true})
	}
	confirm := func() error {
		if g.interiorUI.ticket == nil {
			return fmt.Errorf("no interior review: %s", g.interiorUI.message)
		}
		step(riverInteriorInput{right: true})
		if !step(riverInteriorInput{use: true}) {
			return fmt.Errorf("interior confirmation failed: %s", g.interiorUI.message)
		}
		return nil
	}
	step(riverInteriorInput{build: true})
	if scene == "interior-empty" {
		bed := s.InteriorPlacements()[0]
		selectCursor(bed.X, bed.Y)
		step(riverInteriorInput{remove: true})
		if err := confirm(); err != nil {
			return err
		}
		if len(s.InteriorPlacements()) != 0 || s.InteriorStock(bed.Decor) != 1 {
			return fmt.Errorf("starter reclaim failed")
		}
		step(riverInteriorInput{build: true})
		return nil
	}
	s.Coins = 300 // disposable QA, not a live reward or migration
	positions := map[string][2]int{
		"interior.chair": {88, 116}, "interior.table": {96, 96}, "interior.cabinet-double": {144, 80},
		"interior.cabinet-small": {24, 120}, "interior.yellow-flower": {152, 116}, "interior.oven-decor": {144, 96},
	}
	room := r.ActiveInteriorRoom()
	for i, d := range room.Decor {
		at, ok := positions[d.ID]
		if !ok {
			continue
		}
		click(interiorItemBox(i))
		step(riverInteriorInput{buy: true})
		if err := confirm(); err != nil {
			return err
		}
		selectCursor(at[0], at[1])
		if scene == "interior-preview" || scene == "interior-blocked" || scene == "interior-review" {
			if scene == "interior-blocked" {
				selectCursor(room.Door[0], room.Door[1])
				step(riverInteriorInput{use: true})
				if g.interiorUI.ticket != nil || g.interiorUI.previewOK {
					return fmt.Errorf("door blockage accepted")
				}
			}
			if scene == "interior-review" {
				step(riverInteriorInput{use: true})
				if g.interiorUI.ticket == nil {
					return fmt.Errorf("placement quote refused")
				}
			}
			return nil
		}
		step(riverInteriorInput{use: true})
		if err := confirm(); err != nil {
			return err
		}
	}
	if len(s.InteriorPlacements()) != 7 {
		return fmt.Errorf("not all seven verified items placed: %d", len(s.InteriorPlacements()))
	}
	if err := s.Validate(); err != nil {
		return err
	}
	step(riverInteriorInput{build: true})
	if scene == "interior-decorated-f8" {
		g.debugCollision = true
	}
	// Show actual standing player near the door, no movement through furniture.
	if s.InteriorPosition() != (world.Vec{X: float64(room.Door[0]), Y: float64(room.Door[1])}) {
		return fmt.Errorf("interior player moved during decoration")
	}
	return nil
}

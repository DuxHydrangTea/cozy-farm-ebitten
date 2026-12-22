package desktop

import (
	"fmt"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// Simulate the normal catalog and toolbar controls in a real renderer session.
func (g *riverGame) prepareRiverBuildingReturn(stage string) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	p := r.At(57, 90) // same legal Stall site as the cleared-field fixture
	s.Player, g.dir = p.Add(1, 0).Center(), r.At(-1, 0)
	g.follow.reset(s.Player)
	g.build, g.kind = true, r.Stall
	oldCoins, oldStock, oldWood, oldCount := s.Coins, s.Stock, s.Wood, len(s.Objects)
	price := r.Catalog[r.Stall].Cost
	tap := func(x, y int) error {
		for _, down := range []bool{true, false} {
			in := riverInput{}
			over, _ := g.routeMouse(&in, x, y, down, down, !down)
			g.routeRiverAim(in, x, y, over, down, down, false)
			g.advanceRiverFrame()
			if err := g.stepRiver(in, x, y, false); err != nil {
				return err
			}
		}
		return nil
	}
	center := func(id int) (int, int) {
		for _, b := range g.controlsHUD() {
			if b.id == id {
				return b.b.x + b.b.w/2, b.b.y + b.b.h/2
			}
		}
		return -1, -1
	}
	x, y := center(rhBuy)
	if err := tap(x, y); err != nil {
		return err
	}
	if s.Coins != oldCoins-price || s.Stock[r.Stall] != oldStock[r.Stall]+1 || s.Index(p) >= 0 {
		return fmt.Errorf("river-debug: actual Stall Buy did not charge once without placement")
	}
	px, py := riverBuildingReturnQATile(g, p)
	if err := tap(px, py); err != nil {
		return err
	}
	if s.Index(p) < 0 || len(s.Objects) != oldCount+1 || s.Stock != oldStock {
		return fmt.Errorf("river-debug: fresh Stall placement failed: %s", g.problem)
	}
	if stage == "building-return-placed" {
		return nil
	}
	reclaim := func() error {
		x, y := center(rhRemove)
		if err := tap(x, y); err != nil {
			return err
		}
		px, py := riverBuildingReturnQATile(g, p)
		return tap(px, py)
	}
	if err := reclaim(); err != nil {
		return err
	}
	if s.Index(p) < 0 || g.buildingReturn.until == 0 || s.Stock != oldStock || s.Coins != oldCoins-price ||
		!strings.Contains(g.riverBuildingReturnPrompt(), "trống") {
		return fmt.Errorf("river-debug: first explicit toolbar reclaim must only ask: %s", g.msg)
	}
	if stage == "building-return-review" {
		return nil
	}
	// Hover across the field on the way back to the toolbar. None of these
	// normal placement previews commits or replaces the pending object.
	// This catches confirmations cancelled from normal mouse movement.
	for _, q := range []r.Cell{p.Add(0, 1), p.Add(1, 1), p.Add(1, 0), p} {
		x, y := riverBuildingReturnQATile(g, q)
		in := riverInput{}
		over, _ := g.routeMouse(&in, x, y, false, false, false)
		g.routeRiverAim(in, x, y, over, false, false, false)
		g.advanceRiverFrame()
		if err := g.stepRiver(in, x, y, false); err != nil {
			return err
		}
	}
	// This complementary legal preview reaches Place's temporary
	// grid mutation path; hovering with an owned Stall already on
	// the map would otherwise stop at its empty-stock guard.
	if why := s.Place(r.Object{Kind: r.Fence, Foot: r.At(55, 92)}, -1, false); why != "" {
		return fmt.Errorf("river-debug: legal reversible preview between confirmations: %s", why)
	}
	if err := reclaim(); err != nil {
		return err
	}
	want := oldStock
	want[r.Stall]++
	if s.Index(p) >= 0 || len(s.Objects) != oldCount || s.Stock != want || s.Coins != oldCoins-price ||
		s.Wood != oldWood || s.Routes() != "" || g.buildingReturn.until != 0 {
		return fmt.Errorf("river-debug: fresh same-tile mouse choice did not return precisely one: %s", g.msg)
	}
	if stage == "building-return-stock" {
		return nil
	}
	px, py = riverBuildingReturnQATile(g, p)
	if err := tap(px, py); err != nil {
		return err
	}
	if i := s.Index(p); i < 0 || s.Objects[i].Kind != r.Stall || s.Stock != oldStock ||
		s.Coins != oldCoins-price || s.Routes() != "" {
		return fmt.Errorf("river-debug: re-placement repurchased, duplicated or blocked: %s", g.problem)
	}
	return s.Validate()
}

func riverBuildingReturnQATile(g *riverGame, p r.Cell) (int, int) {
	c, v := g.cameraPixels(), p.Center()
	return int(2*v.X) - c.x, int(2*v.Y) - c.y
}

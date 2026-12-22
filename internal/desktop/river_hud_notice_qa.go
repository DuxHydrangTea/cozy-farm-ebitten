package desktop

import (
	"fmt"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Use actual pen output, a shipment, the frame that pays at dawn, and the
// real guarded F5 writer. The temporary farm never reads a live profile.
func (g *riverGame) prepareRiverNoticeStack(scene string) error {
	s := g.s
	coop := -1
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			coop = i
			break
		}
	}
	if coop < 0 || s.FeedPen(coop) != 6 {
		return fmt.Errorf("river-debug: could not feed the starter hens")
	}
	s.Advance(r.Day)
	if !s.CollectPen(coop) || s.BagQty(r.EggItem) != 2 || !s.Ship(r.EggItem, 2) {
		return fmt.Errorf("river-debug: expected two real eggs to ship")
	}
	s.Advance(r.Day - 1)
	focus := r.At(59, 94)
	if scene == "notice-stack-grid-edge" || scene == "notice-stack-grid-edge-plain" {
		focus = r.At(58, 90)
		if f, ok := s.Fields[focus.ID()]; !ok || f.Bare {
			if s.Use(r.Hoe, focus, r.At(0, 1), 0) != 1 {
				return fmt.Errorf("river-debug: could not prepare reachable edge plot")
			}
		}
	}
	if err := qaSow(s, focus); err != nil {
		return err
	}
	s.Player = focus.Add(0, -1).Center()
	g.follow.reset(s.Player)
	g.dir, g.aim, g.tool, g.frame = r.At(0, 1), focus, r.Pour, 119
	in := riverInput{}
	g.advanceRiverInputFrame(&in)
	if err := g.stepRiver(in, 0, 0, false); err != nil {
		return err
	}
	rc := s.Economy.LatestReceipt
	if s.Minutes%r.Day != 360 || rc == nil || rc.Total != 10 || s.Coins != 110 ||
		s.ShipQty(r.EggItem) != 0 || g.msg != "Chuyến hàng 06:00 · Đã nhận 10 xu" || g.notice <= 0 {
		return fmt.Errorf("river-debug: actual dawn did not create the 10 xu world notice")
	}
	if scene == "notice-stack-world" {
		return nil
	}
	dir, err := os.MkdirTemp("", "river-hud-notices-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "synthetic.json")
	defer os.Remove(path)
	defer os.Remove(filepath.Join(dir, ".synthetic.json.write.lock"))
	_, revision, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	g.path, g.saveRevision = path, revision
	defer func() { g.path = "" }()
	beforeTicks := g.notice
	_, closed, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved)
	if err != nil || closed || g.saveNotice.failed || g.saveNotice.text != "Đã lưu nông trại" ||
		g.saveNotice.ticks <= 0 || g.notice != beforeTicks {
		return fmt.Errorf("river-debug: guarded F5 disturbed or masked world state: %v", err)
	}
	reopened, _, err := save.OpenRiverObserved(path)
	if err != nil || reopened.Coins != 110 || reopened.Minutes != s.Minutes ||
		reopened.Economy.LatestReceipt == nil || reopened.Economy.LatestReceipt.Total != 10 {
		return fmt.Errorf("river-debug: guarded F5 file did not keep the paid state: %v", err)
	}
	switch scene {
	case "notice-stack-save":
		// Model the world notice having elapsed on an otherwise identical render.
		g.notice = 0
	case "notice-stack-grid", "notice-stack-grid-edge", "notice-stack-grid-edge-plain":
		g.showRiverMap()
		found := false
		for col := 155; col < 190; col++ {
			p := r.At(56, col)
			if r.Land(p) != r.Bridge || !s.Fits(p.Center()) {
				continue
			}
			x, y := riverMapCellPoint(p)
			g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), press: true})
			g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), release: true})
			found = g.mapPin.hasPin && g.mapPin.pin == p
			break
		}
		g.mapOpen = false
		if !found || g.riverMapPinBearing() == "" {
			return fmt.Errorf("river-debug: could not set reachable bridge waypoint")
		}
		g.toggleRiverTileGrid()
		if scene == "notice-stack-grid-edge-plain" {
			g.saveNotice = riverSaveNotice{}
		}
		if scene == "notice-stack-grid-edge" || scene == "notice-stack-grid-edge-plain" {
			return g.prepareRiverNoticeCropEdge(focus)
		}
	case "notice-stack-bag":
		g.openRiverBag()
	case "notice-stack-exit":
		_, closing, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error {
			return fmt.Errorf("synthetic close-save refusal")
		})
		if err != nil || !closing || !g.saveExit.open || g.notice != beforeTicks {
			return fmt.Errorf("river-debug: close refusal did not keep safe dialog and world notice state")
		}
	}
	return nil
}

// Move using ordinary northward sprint and use the real mouse/camera route
// near the top of the viewport, not a forced target or display coordinate.
func (g *riverGame) prepareRiverNoticeCropEdge(focus r.Cell) error {
	p := focus.Center()
	start := p.Add(world.Vec{Y: 75})
	if !g.s.Fits(start) {
		return fmt.Errorf("river-debug: upper-edge start blocked")
	}
	g.s.Player, g.dir = start, r.At(-1, 0)
	g.follow.reset(start)
	for range 26 {
		old := g.s.Player
		if err := g.stepRiver(riverInput{dy: -1}, 0, 0, true); err != nil {
			return err
		}
		if old == g.s.Player {
			break
		}
		aim := world.Vec{X: p.X, Y: float64((focus.Row+1)*r.Tile) - 0.5}
		cam := g.cameraPixels()
		x, y := int(2*aim.X)-cam.x, int(2*aim.Y)-cam.y
		if world.Dist2(aim, g.s.Player) > 64*64 || g.hitHUD(x, y) != 0 {
			continue
		}
		in := riverInput{}
		over, _ := g.routeMouse(&in, x, y, false, false, false)
		g.routeRiverAim(in, x, y, over, false, false, false)
		if err := g.stepRiver(in, x, y, false); err != nil {
			return err
		}
		cam = g.cameraPixels()
		card := farmCardBox(focus.Col*32-cam.x, focus.Row*32-cam.y)
		if g.aim == focus && g.farmInspectTarget(cam.x, cam.y) == focus && card.y <= 157 && card.x < 938 {
			fmt.Printf("River HUD edge: ordinary reachable pointer %d,%d, crop card at %d,%d\n", x, y, card.x, card.y)
			return nil
		}
	}
	return fmt.Errorf("river-debug: could not reach upper-edge plot with the actual camera and mouse")
}

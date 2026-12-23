package desktop

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// townQAPath uses the live map's player collision query; the native fixtures
// cannot bypass an obstructed gate or enter through the back of a counter.
func townQAPath(s *r.State, dst r.Cell) ([]r.Cell, error) {
	return townQAPathFrom(s, r.Locate(s.Player), dst)
}
func townQAPathFrom(s *r.State, src, dst r.Cell) ([]r.Cell, error) {
	cols, rows := r.Cols, r.Rows
	if s.InTown() {
		cols, rows = r.TownDimensions()
	}
	ok := func(p r.Cell) bool { return p.Row >= 0 && p.Col >= 0 && p.Row < rows && p.Col < cols }
	if !ok(src) || !ok(dst) {
		return nil, fmt.Errorf("QA path outside active map: %v to %v (%dx%d)", src, dst, cols, rows)
	}
	queue := []r.Cell{src}
	prev := map[r.Cell]r.Cell{src: src}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if p == dst {
			var path []r.Cell
			for p != src {
				path = append(path, p)
				p = prev[p]
			}
			for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
				path[i], path[j] = path[j], path[i]
			}
			return path, nil
		}
		for _, v := range [...]r.Cell{r.At(0, 1), r.At(1, 0), r.At(0, -1), r.At(-1, 0)} {
			t := p.Add(v.Row, v.Col)
			if _, seen := prev[t]; seen || !ok(t) {
				continue
			}
			clear := true
			at := p.Center()
			for d := 2; d <= r.Tile; d += 2 {
				at.X += float64(2 * v.Col)
				at.Y += float64(2 * v.Row)
				if !s.Fits(at) {
					clear = false
					break
				}
			}
			if clear {
				prev[t] = p
				queue = append(queue, t)
			}
		}
	}
	return nil, fmt.Errorf("no player route %v -> %v", src, dst)
}

// Drive the same input and inertia handler used by the keyboard/analog stick.
// No camera jump or direct Player write can manufacture a successful route.
func (g *riverGame) townQAWalk(dst r.Cell) error {
	p, err := townQAPath(g.s, dst)
	if err != nil {
		return err
	}
	if len(p) == 0 {
		p = []r.Cell{dst}
	}
	for _, cell := range p {
		target := cell.Center()
		reached := false
		for tick := 0; tick < 54; tick++ {
			d := target.Sub(g.s.Player)
			if math.Hypot(d.X, d.Y) < .18 {
				reached = true
				break
			}
			ax := max(-1., min(1., d.X/4))
			ay := max(-1., min(1., d.Y/4))
			in := riverInput{dx: ax, dy: ay}
			g.advanceRiverInputFrame(&in)
			if err := g.stepRiver(in, 0, 0, false); err != nil {
				return err
			}
		}
		if !reached {
			return fmt.Errorf("player stopped at %+v en route to %v", g.s.Player, cell)
		}
	}
	if r.Locate(g.s.Player) != dst || !g.s.Fits(g.s.Player) {
		return fmt.Errorf("QA walk ended outside clear target %v", dst)
	}
	return nil
}

func townQACounter(which string) (string, r.Cell, error) {
	for _, o := range c.Active().Town.Fixtures {
		if o.Service == which && o.Approach != nil {
			return o.ID, r.At(o.Approach[0], o.Approach[1]), nil
		}
	}
	return "", r.Cell{}, fmt.Errorf("active town has no %s counter approach", which)
}

// The geometric middle of two shops may fall inside a new house. Pick
// the middle of the actual walkable path between their registered fronts.
func townQASquareAnchor(s *r.State, a, b r.Cell) (r.Cell, error) {
	path, err := townQAPathFrom(s, a, b)
	if err != nil {
		return r.Cell{}, err
	}
	if len(path) == 0 {
		return a, nil
	}
	return path[len(path)/2], nil
}

// A synthetic already-harvested crop and one egg are the only fabricated
// inventory. The real shipping, movement and merchant handlers do the rest.
func (g *riverGame) prepareTownQA(scene string) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 610, 0, 240
	seeds := r.SeedItem(r.CropWheat)
	crop := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[crop] = 3
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		return fmt.Errorf("town QA could not stage a pending shipment")
	}
	coins0, seeds0 := s.Coins, s.BagQty(seeds)
	arrival := c.Active().Town.Portal.FarmArrival
	if err := g.townQAWalk(r.At(arrival[0], arrival[1])); err != nil {
		return err
	}
	if !s.NearTravel() {
		return fmt.Errorf("farm gate unreachable using game controls")
	}
	if scene == "town-gate" {
		return nil
	}
	interact := func() error {
		in := riverInput{act: true}
		g.advanceRiverInputFrame(&in)
		return g.stepRiver(in, 0, 0, false)
	}
	if err := interact(); err != nil {
		return err
	}
	if !s.InTown() {
		return fmt.Errorf("E at farm gate did not enter town")
	}
	sid, sa, err := townQACounter("seed_shop")
	if err != nil {
		return err
	}
	pid, pa, err := townQACounter("produce_market")
	if err != nil {
		return err
	}
	if scene == "town-square" || scene == "town-map" || scene == "town-collision" {
		mid, err := townQASquareAnchor(s, sa, pa)
		if err != nil {
			return err
		}
		if err := g.townQAWalk(mid); err != nil {
			return err
		}
		g.mapOpen = scene == "town-map"
		g.debugCollision = scene == "town-collision"
		return nil
	}
	counter := func(id string, p r.Cell) error {
		if err := g.townQAWalk(p); err != nil {
			return err
		}
		if got := s.NearbyVenue(); got != id {
			return fmt.Errorf("wrong counter at %v: %q, want %q", p, got, id)
		}
		return nil
	}
	if scene == "town-talk" {
		// Legacy custom packs can still offer a civic conversation counter.
		if id, approach, e := townQACounter("talk"); e == nil {
			if e = counter(id, approach); e != nil {
				return e
			}
			if e = interact(); e != nil {
				return e
			}
			if g.notice <= 0 || g.msg == "" || g.townTrade.open {
				return fmt.Errorf("community conversation failed")
			}
			return nil
		}
		// The enlarged town has two commerce counters only. This legacy
		// preview remains a passive street scene, not a third service.
		for _, n := range c.Active().Town.Residents {
			if n.Venue != "" {
				continue
			}
			if err := g.townQAWalk(r.At(n.Cell[0], n.Cell[1])); err != nil {
				return err
			}
			if s.NearbyTownService() != "" || s.NearTravel() {
				continue
			}
			if err := interact(); err != nil {
				return err
			}
			if g.townTrade.open || !s.InTown() || s.Coins != coins0 {
				return fmt.Errorf("passive street opened a shop or portal")
			}
			return nil
		}
		return fmt.Errorf("no non-merchant street scene registered")
	}
	if err := counter(sid, sa); err != nil {
		return err
	}
	if scene == "town-seed-counter" {
		return nil
	}
	if err := interact(); err != nil {
		return err
	}
	if !g.townTrade.open {
		return fmt.Errorf("E at seed counter did not open shop")
	}
	g.townTradeChoose(seeds)
	g.townTradeQty(2)
	if scene == "town-seed-list" {
		return nil
	}
	g.townTradeActivate()
	if !g.townTrade.reviewing || g.townTrade.confirmFocus || g.s.Coins != coins0 || s.BagQty(seeds) != seeds0 {
		return fmt.Errorf("seed quote changed wallet or stock")
	}
	if scene == "town-seed-buy" {
		return nil
	}
	g.townTradeActivate() // Default keyboard focus is Back, so Enter must not spend.
	if g.townTrade.reviewing || s.Coins != coins0 || s.BagQty(seeds) != seeds0 {
		return fmt.Errorf("implicit confirmation spent currency")
	}
	g.townTradeActivate()
	g.townTradeNav(1, 0)
	g.townTradeActivate()
	if g.townTrade.reviewing || g.townTradeConfirm() || s.Coins != coins0-2*r.SeedPrice(r.CropWheat) || s.BagQty(seeds) != seeds0+2 {
		return fmt.Errorf("confirmed seed purchase disagrees with wallet/bag or repeats")
	}
	g.townTradeBack()
	if err := counter(pid, pa); err != nil {
		return err
	}
	if scene == "town-produce-counter" {
		return nil
	}
	if err := interact(); err != nil {
		return err
	}
	if !g.townTrade.open {
		return fmt.Errorf("E at produce counter did not open market")
	}
	coinsBought := s.Coins
	g.townTradeChoose(crop)
	g.townTradeQty(2)
	if scene == "town-produce-list" {
		return nil
	}
	g.townTradeActivate()
	if !g.townTrade.reviewing || s.Coins != coinsBought || s.BagQty(crop) != 3 {
		return fmt.Errorf("produce quote changed wallet or stock")
	}
	if scene == "town-produce-sell" {
		return nil
	}
	b := townControlBox(ttConfirm)
	x, y := b.x+b.w/2, b.y+b.h/2
	g.townTradePointer(x, y, false, true)
	if s.Coins != coinsBought || s.BagQty(crop) != 3 {
		return fmt.Errorf("orphan release committed produce")
	}
	g.townTradePointer(x, y, true, false)
	g.townTradePointer(x, y, false, true)
	if g.townTrade.reviewing || g.townTradeConfirm() || s.Coins != coinsBought+2*crop.Price() || s.BagQty(crop) != 1 {
		return fmt.Errorf("confirmed sale was incorrect or repeated")
	}
	g.townTradeBack()
	if s.ShipQty(r.EggItem) != 1 || s.BagQty(r.EggItem) != 0 || s.Economy.LatestReceipt != nil {
		return fmt.Errorf("direct sale affected pending shipment or receipt")
	}
	// F5 mid-journey must restore the exact town feet, not a different world.
	dir, err := os.MkdirTemp("", "cozy-town-roundtrip-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dst := filepath.Join(dir, "farm.json")
	_, rev, err := save.OpenRiverObserved(dst)
	if err != nil {
		return err
	}
	oldPath, oldRev := g.path, g.saveRevision
	g.path, g.saveRevision = dst, rev
	defer func() { g.path, g.saveRevision = oldPath, oldRev }()
	roundTripSave := func(wantTown bool) error {
		f, closing, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved)
		if err != nil || closing || !f.handled || g.saveNotice.failed {
			return fmt.Errorf("disposable F5 failed: %v", err)
		}
		restored, rr, err := save.OpenRiverForPlay(dst)
		if err != nil {
			return err
		}
		if restored.InTown() != wantTown || restored.Player != s.Player || restored.Minutes != s.Minutes || restored.Coins != s.Coins || restored.BagQty(seeds) != seeds0+2 || restored.BagQty(crop) != 1 || restored.ShipQty(r.EggItem) != 1 || restored.DebugGrowth != 0 {
			return fmt.Errorf("normal reopen did not preserve zone, position and ledger")
		}
		g.s, g.saveRevision, s = restored, rr, restored
		return nil
	}
	if err := roundTripSave(true); err != nil {
		return err
	}
	if err := g.townQAWalk(r.TownExit()); err != nil {
		return err
	}
	if !s.NearTravel() {
		return fmt.Errorf("return gate not actionable")
	}
	if err := interact(); err != nil {
		return err
	}
	if s.InTown() || !s.Fits(s.Player) {
		return fmt.Errorf("E did not return to a valid farm position")
	}
	if err := roundTripSave(false); err != nil {
		return err
	}
	fmt.Printf("PASS town journey: paid %d for 2 wheat seeds; sold 2 wheat for %d; wallet %d -> %d, seeds %d -> %d, 1 queued egg untouched, exact town and farm F5 reopen\n", 2*r.SeedPrice(r.CropWheat), 2*crop.Price(), coins0, s.Coins, seeds0, s.BagQty(seeds))

	return nil
}

package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/colorm"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

// riverFarmQA uses the same world, controls and renderer as River, but owns
// only a fresh State. Save QA uses disposable files, never a real profile.
type riverFarmQA struct {
	*riverGame
	helpClockChecked bool
	capture, scene   string
	done             bool
	err              error
}

func RunRiverFarmDebug(root, scene, capture string, width, height, growth int) error {
	if growth < 1 || growth > 120 {
		return fmt.Errorf("river-debug: growth must be 1–120")
	}
	if (width != 1280 || height != 720) && (width != 960 || height != 600) {
		return fmt.Errorf("river-debug: unsupported window size")
	}
	s := r.New()
	s.DebugGrowth = growth
	font := goregular.TTF
	if f, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", "segoeui.ttf")); err == nil {
		font = f
	}
	face, err := text.NewGoTextFaceSource(bytes.NewReader(font))
	if err != nil {
		return err
	}
	g := &riverGame{
		s: s, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, dir: r.At(0, 1), moving: -1, kind: r.Fence, tool: r.Sow,
		view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64),
	}
	g.route = s.VisitorRoute()
	if err := g.loadRiver(root); err != nil {
		return err
	}
	if scene == "controller-save" || scene == "controller-exit" {
		if capture == "" {
			return fmt.Errorf("river-debug: %s requires --capture", scene)
		}
		dir, err := os.MkdirTemp("", "river-controller-save-")
		if err != nil {
			return err
		}
		path := filepath.Join(dir, "synthetic.json")
		defer os.Remove(dir)
		defer os.Remove(path)
		defer os.Remove(filepath.Join(dir, ".synthetic.json.write.lock"))
		prepare := g.prepareRiverBagSaveQA
		if scene == "controller-exit" {
			prepare = g.prepareRiverBagExitQA
		}
		if err := prepare(path); err != nil {
			return err
		}
	} else if err := g.prepareRiverFarmQAScene(scene); err != nil {
		return err
	}
	e.SetWindowTitle(fmt.Sprintf("Cozy Farm • River debug • Sinh trưởng ×%d, không lưu", growth))
	// WindowSize is in device-independent pixels. Capture the requested
	// physical viewport even on a high-DPI monitor (e.g. Windows 125%).
	windowW, windowH := width, height
	if capture != "" {
		if monitor := e.Monitor(); monitor != nil {
			scale := monitor.DeviceScaleFactor()
			windowW = int(math.Round(float64(width) / scale))
			windowH = int(math.Round(float64(height) / scale))
		}
	}
	e.SetWindowSize(windowW, windowH)
	e.SetWindowClosingHandled(true)
	if capture == "" {
		e.SetWindowResizingMode(e.WindowResizingModeEnabled)
	} else {
		e.SetRunnableOnUnfocused(true)
	}
	qa := &riverFarmQA{riverGame: g, capture: capture, scene: scene}
	if err := e.RunGame(qa); err != nil {
		return err
	}
	if capture != "" && !qa.done {
		return fmt.Errorf("river-debug: window closed before a frame could be captured")
	}
	return qa.err
}

func (q *riverFarmQA) Update() error {
	if q.done || e.IsWindowBeingClosed() {
		return e.Termination
	}
	if (q.scene == "help-paused" || q.scene == "help-resume") && !q.helpClockChecked {
		before := q.s.Minutes
		for range 5 {
			if err := q.riverGame.Update(); err != nil {
				return err
			}
		}
		if !q.help || q.frame != 3599 || q.s.Minutes != before || q.s.Coins != 100 || q.s.ShipQty(r.EggItem) != 1 {
			return fmt.Errorf("river-debug: actual Help Update advanced the pre-dawn farm")
		}
		if q.scene == "help-resume" {
			if !q.riverHelpFrame(true, false) || q.help || q.frame != 3599 {
				return fmt.Errorf("river-debug: dismissing Help consumed the paused world tick")
			}
			if err := q.riverGame.Update(); err != nil {
				return err
			}
			if q.frame != 3600 || q.s.Minutes != before+1 || q.s.Coins != 105 || q.s.ShipQty(r.EggItem) != 0 {
				return fmt.Errorf("river-debug: resume did not settle exact next 06:00")
			}
		}
		q.helpClockChecked = true
	}
	if q.capture != "" {
		return nil // Hold exactly the prepared frame until GPU readback completes.
	}
	return q.riverGame.Update()
}

func (q *riverFarmQA) DrawFinalScreen(screen e.FinalScreen, offscreen *e.Image, geoM e.GeoM) {
	e.DefaultDrawFinalScreen(screen, offscreen, geoM)
	if q.capture == "" || q.done || ((q.scene == "help-paused" || q.scene == "help-resume") && !q.helpClockChecked) {
		return
	}
	if q.captureTownSurvey() {
		return
	}
	b := screen.Bounds()
	frame := e.NewImage(b.Dx(), b.Dy())
	frame.Fill(color.Black)
	// Capture the real Windows viewport, including pillar/letterbox space.
	// Match Ebitengine's default filtering at the actual framebuffer scale.
	op := &e.DrawImageOptions{GeoM: geoM}
	scale := geoM.Element(0, 0)
	if scale < 1 {
		op.Filter = e.FilterLinear
	} else if scale != float64(int(scale)) {
		op.Filter = e.FilterPixelated
	}
	if q.scene == "tool-footprint-gray" || q.scene == "map-crops-gray" {
		var grayscale colorm.ColorM
		grayscale.ChangeHSV(0, 0, 1)
		colorm.DrawImage(frame, offscreen, grayscale, &colorm.DrawImageOptions{GeoM: geoM, Filter: op.Filter})
	} else {
		frame.DrawImage(offscreen, op)
	}
	q.err = (&riverCropReview{capture: q.capture}).write(frame)
	frame.Deallocate()
	q.done = true
	if q.err == nil {
		fmt.Printf("PASS: River %s rendered to %d×%d viewport\n", q.scene, b.Dx(), b.Dy())
	}
}

func (g *riverGame) prepareRiverFarmQAScene(scene string) error {
	if matched, err := g.prepareGardenQA(scene); matched {
		return err
	}
	if matched, err := g.prepareAffinityQA(scene); matched {
		return err
	}
	if matched, err := g.prepareInteriorQA(scene); matched {
		return err
	}
	if matched, err := g.prepareKitchenQA(scene); matched {
		return err
	}
	if matched, err := g.prepareCollectionQA(scene); matched {
		return err
	}
	if matched, err := g.preparePlayerMarketQA(scene); matched {
		return err
	}
	if matched, err := g.prepareForgeQA(scene); matched {
		return err
	}
	if matched, err := g.prepareRiverFishingQA(scene); matched {
		return err
	}
	if matched, err := g.prepareSurfaceMiningQA(scene); matched {
		return err
	}
	if matched, err := g.prepareTimedWorkshopQA(scene); matched {
		return err
	}
	if matched, err := g.prepareResidentOrdersQA(scene); matched {
		return err
	}
	if matched, err := g.prepareRiverAnimalHeadingQA(scene); matched {
		return err
	}
	if last, ok := woodScenes[scene]; ok {
		at, err := g.prepareWoodWalk()
		if err != nil {
			return err
		}
		for tick := 0; tick <= last; tick++ {
			if err = g.woodWalkTick(tick, at); err != nil {
				return err
			}
		}
		return nil
	}
	if ok, err := g.prepareWindQA(scene); ok {
		return err
	}
	if scene == "foot-brush" || scene == "foot-brush-off" {
		if err := g.prepareFootWalk(scene == "foot-brush-off"); err != nil {
			return err
		}
		for i := 0; i < 208; i++ {
			if err := g.footWalkTick(i); err != nil {
				return err
			}
		}
		return nil
	}
	if matched, err := g.prepareTownSurveyQA(scene); matched {
		return err
	}
	if matched, err := g.prepareContentTreePreview(scene); matched {
		return err
	}
	s := g.s
	switch scene {
	case "town-gate", "town-square", "town-map", "town-collision", "town-talk", "town-seed-counter", "town-produce-counter", "town-seed-list", "town-produce-list", "town-seed-buy", "town-produce-sell", "town-return":
		return g.prepareTownQA(scene)
	case "":
		g.guideOpen = true
		g.say("Bản debug • Gieo lúa mì rồi tưới • Không lưu tiến độ")
		return nil
	case "collision-pen-inside":
		for _, o := range s.Objects {
			if o.Kind == r.Barn {
				s.Player = o.Door().Center()
				for range 40 {
					s.Move(0, -1)
				}
				if s.Player.Y != o.Foot.Center().Y-24 {
					return fmt.Errorf("player failed to enter open barn gate")
				}
				g.follow.reset(s.Player)
				g.aim = r.At(-1, -1)
				g.debugCollision = true
				s.Minutes, s.Phase, s.Remaining = 720, 0, 200
				return nil
			}
		}
		return fmt.Errorf("barn missing")
	case "collision-yard", "collision-yard-off", "collision-props", "collision-props-off":
		s.Minutes, s.Phase, s.Remaining = 720, 0, 200
		s.Player = r.At(60, 92).Center()
		if scene == "collision-props" || scene == "collision-props-off" {
			p := r.At(56, 94)
			s.Stock[r.Lamp]++
			if why := s.Place(r.Object{Kind: r.Lamp, Foot: p, SubCol: 3, SubRow: 2}, -1, true); why != "" {
				return fmt.Errorf("offset lamp: %s", why)
			}
			s.Player = p.Add(1, -1).Center()
		}
		if !s.Fits(s.Player) {
			return fmt.Errorf("collision scene player blocked")
		}
		g.follow.reset(s.Player)
		g.aim = r.At(-1, -1)
		g.debugCollision = scene == "collision-yard" || scene == "collision-props"
		return nil
	case "collision-gates", "collision-gates-off":
		if err := g.prepareRiverGateArt(); err != nil {
			return err
		}
		g.debugCollision = scene == "collision-gates"
		return nil
	case "shore-lake", "shore-lake-off", "shore-bridge", "shore-bridge-off", "shore-dock", "shore-dock-off":
		// Same geometry, time, weather and camera in each debug/render pair.
		// The lake campsite frames both the lone north tip and northwest bends.
		p := r.At(81, 153)
		if scene == "shore-bridge" || scene == "shore-bridge-off" {
			p = r.At(56, 167)
		} else if scene == "shore-dock" || scene == "shore-dock-off" {
			// Stand on the landward approach; neither the player nor the legend hides the deck or boat.
			p = r.At(94, 141)
		}
		s.Player = p.Center()
		if !s.Fits(s.Player) {
			return fmt.Errorf("shore fixture has no clear footing at %v", p)
		}
		s.Minutes, s.Phase, s.Remaining = 531, 0, 200
		g.follow.reset(s.Player)
		g.aim = r.At(-1, -1)
		g.debugCollision = scene == "shore-lake" || scene == "shore-bridge" || scene == "shore-dock"
		return nil
	case "collision-bridge":
		if err := g.prepareRiverTileGrid(false); err != nil {
			return err
		}
		g.debugCollision = true
		return nil
	case "tile-grid", "tile-grid-off":
		return g.prepareRiverTileGrid(scene == "tile-grid")
	case "tile-atlas-grass", "tile-atlas-road", "tile-atlas-falls", "tile-atlas-paving", "tile-atlas-no-aim":
		return g.prepareRiverTileAtlas(scene)
	case "bag-room", "bag-room-blocked":
		return g.prepareRiverBagSpaceProof(scene == "bag-room-blocked")
	case "building-return-review", "building-return-stock", "building-return-replace":
		return g.prepareRiverBuildingReturn(scene)
	case "reclaim-weeds", "reclaim-decor", "reclaim-path":
		return g.prepareRiverReclaim(scene)
	case "pad-quick", "pad-quick-help":
		g.inputHints.pad = true
		target := r.At(55, 92)
		s.Player, g.aim, g.dir = r.At(55, 91).Center(), r.At(-10, -10), r.At(0, 1)
		g.pointer, g.inspectMouse = true, true
		for slot, item := range []r.QuickItemID{r.QuickConstruction(r.Fence), r.QuickConstruction(r.Bloom), r.QuickMaterials} {
			if !g.quickLinks().Assign(s, slot, item) {
				return fmt.Errorf("river-debug: could not bind a quick item")
			}
		}
		stock, coins, wood, objs := s.Stock, s.Coins, s.Wood, len(s.Objects)
		in := riverInput{padDpad: riverPadLeft, use: true, down: true}
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			return err
		}
		if !g.build || g.quickActive != 6 || g.preview.Kind != r.Fence || g.problem != "" || g.aim != target ||
			s.Stock != stock || s.Coins != coins || s.Wood != wood || len(s.Objects) != objs || s.Index(target) >= 0 {
			return fmt.Errorf("river-debug: D-pad + A must select the fence preview without building or spending: %s", g.problem)
		}
		if scene == "pad-quick-help" {
			g.riverHelpFrame(true, false)
		}
		return nil
	case "controller-bag", "controller-help", "controller-help-back":
		g.inputHints.pad = true
		g.openRiverBag()
		g.inv.selected, g.inv.focus = r.QuickMaterials, invGrid
		if scene != "controller-bag" && !g.openRiverInventoryHelp() {
			return fmt.Errorf("river-debug: controller Help did not open from the bag")
		}
		if scene == "controller-help-back" {
			g.riverHelpFrame(false, true)
			if g.help || !g.inv.open || g.inv.selected != r.QuickMaterials || g.inv.focus != invGrid {
				return fmt.Errorf("river-debug: controller Help did not restore the bag")
			}
		}
		return nil
	case "warehouse-empty":
		for i, o := range s.Objects {
			if o.Kind != r.Shed {
				continue
			}
			s.Player, g.aim, s.Objects[i].Stored = o.Door().Center(), o.Foot, 1
			before := s.Wood
			if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
				return err
			}
			click := func(id int) {
				b := invBox(id)
				x, y := b.x+b.w/2, b.y+b.h/2
				g.invPointer(x, y, true, true, false)
				g.invPointer(x, y, false, false, true)
			}
			click(invWithdraw)
			click(invConfirm)
			if !g.inv.review || s.Wood != before {
				return fmt.Errorf("river-debug: warehouse preview did not open without transferring")
			}
			g.invAction(g.inv.focus)
			g.invAction(g.inv.focus) // A repeated keyboard/controller confirm must not transfer or open a disabled preview.
			click(invConfirm)
			if !g.inv.open || g.inv.review || g.inv.focus != invWithdraw || s.Wood != before+1 || s.Objects[i].Stored != 0 || g.inv.message != "Đã lấy 1 vật liệu." {
				return fmt.Errorf("river-debug: final warehouse transfer did not leave safe focus")
			}
			return nil
		}
		return fmt.Errorf("river-debug: warehouse not found")
	case "notice-stack-pair", "notice-stack-grid", "notice-stack-grid-edge", "notice-stack-grid-edge-plain", "notice-stack-save", "notice-stack-world", "notice-stack-bag", "notice-stack-exit":
		return g.prepareRiverNoticeStack(scene)
	case "save-notice-io":
		return g.prepareRiverSaveNoticeIO()
	case "save-modal":
		g.openFarmPanel(farmShipping, -1)
		before := g.farmPanel
		_, closing, err := g.beginRiverSaveFrame(true, false, func(string, *r.State) error {
			return fmt.Errorf("river-debug preview must never write")
		})
		if err != nil || closing || g.path != "" || g.farmPanel != before || g.saveNotice.failed || g.saveNotice.ticks == 0 {
			return fmt.Errorf("river-debug: manual-save feedback did not preserve the paused preview")
		}
		return nil
	case "visitor":
		for minute := 370; minute < 490; minute++ {
			s.Minutes = minute
			pos, _, _, exists := g.riverVisitorPose()
			if !exists {
				break
			}
			at := r.Locate(pos)
			for _, dir := range []r.Cell{r.At(0, 1), r.At(1, 0), r.At(0, -1), r.At(-1, 0)} {
				p := at.Add(-dir.Row, -dir.Col).Center()
				if !s.Fits(p) {
					continue
				}
				s.Player, g.dir, g.aim = p, dir, at
				if !g.aimedRiverVisitor() {
					continue
				}
				s.Can = 1
				if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
					return err
				}
				if g.notice <= 0 || s.Can != 1 || g.msg != "Khách: "+g.riverVisitorTip() {
					return fmt.Errorf("river-debug: visitor hint unexpectedly changed water or played the wrong interaction")
				}
				return nil
			}
		}
		return fmt.Errorf("river-debug: visitor could not be approached away from a doorway")
	case "order-journey":
		dir, err := os.MkdirTemp("", "river-order-journey-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		return qaRunRiverOrderSaveJourney(g, filepath.Join(dir, "synthetic.json"))
	case "farm-combined-feed", "farm-combined-receipt", "farm-combined-crop":
		return g.prepareRiverCombinedFarm(scene)
	case "recovery-journey":
		return qaRunRiverZeroResourceJourney(g)
	case "seed-slots", "seed-slots-bag":
		return g.prepareSeedSlotProof(scene == "seed-slots-bag")
	case "seed-slots-page2":
		return g.prepareSeedPageProof()
	case "seed-recovery-hint":
		if _, err := qaExhaustRiverStarterResources(g); err != nil {
			return err
		}
		g.notice = 0
		g.openFarmPanel(farmShop, -1)
		if riverSeedRecoveryHint(g.s) == "" {
			return fmt.Errorf("river-debug: zero-resource seed shop lost its free-fodder hint")
		}
		return nil
	case "seed-warehouse-hint", "seed-warehouse-bought":
		dir, err := os.MkdirTemp("", "river-seed-warehouse-proof-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		_, err = g.prepareRiverSeedWarehouseQA(filepath.Join(dir, "synthetic-legacy.json"), scene == "seed-warehouse-bought")
		return err
	case "legacy-recovery-journey":
		dir, err := os.MkdirTemp("", "river-legacy-recovery-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		return qaRunLegacyRiverRecoveryJourney(g, filepath.Join(dir, "legacy-v1.json"))
	case "help-paused", "help-resume":
		s.Advance(r.Day - 1)
		s.Economy.Bag[r.EggItem] = 1
		if !s.Ship(r.EggItem, 1) {
			return fmt.Errorf("river-debug: could not queue the synthetic pre-dawn egg")
		}
		g.frame = 3599
		if !g.riverHelpFrame(true, false) || !g.help {
			return fmt.Errorf("river-debug: could not open Help at 05:59")
		}
		return nil
	case "map-pointer-pin", "map-pointer-close":
		return g.prepareRiverMapPointerQA(scene == "map-pointer-close")
	case "map-pin", "map-pin-world":
		s.Advance(4 * 60)
		g.showRiverMap()
		bridge := r.At(-1, -1)
		for col := 155; col < 190; col++ {
			q := r.At(56, col)
			if r.Land(q) == r.Bridge && s.Fits(q.Center()) {
				bridge = q
				break
			}
		}
		if !bridge.Valid() {
			return fmt.Errorf("river-debug: map pin fixture could not find old walkable bridge")
		}
		before, pos := s.Minutes, s.Player
		x, y := riverMapCellPoint(bridge)
		g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), press: true})
		g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), release: true})
		distance := world.Dist2(pos, bridge.Center())
		if !g.mapPin.hasPin || g.mapPin.pin != bridge || s.Minutes != before || s.Player != pos || distance < 40*40*r.Tile*r.Tile {
			return fmt.Errorf("river-debug: far bridge pin didn't remain paused at the chosen tile")
		}
		if scene == "map-pin-world" {
			g.mapOpen = false
			for range 36 {
				if err := g.stepRiver(riverInput{dx: 1}, 0, 0, false); err != nil {
					return err
				}
			}
			if world.Dist2(s.Player, bridge.Center()) >= distance || !g.mapPin.hasPin || g.riverMapPinBearing() == "" {
				return fmt.Errorf("river-debug: pin didn't provide bearing after ordinary eastward walk")
			}
		}
		return nil
	case "save-conflict":
		dir, err := os.MkdirTemp("", "river-save-conflict-preview-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "synthetic.json")
		older, observed, err := save.OpenRiverObserved(path)
		if err != nil {
			return err
		}
		newer, revision, err := save.OpenRiverObserved(path)
		if err != nil {
			return err
		}
		newer.Coins += 7
		if err := save.SaveRiverObserved(path, newer, &revision); err != nil {
			return err
		}
		g.path, g.saveRevision = path, observed
		g.s.Coins = older.Coins + 24
		g.openFarmPanel(farmShipping, -1)
		_, _, err = g.beginRiverSaveFrame(true, false, g.writeRiverObserved)
		if err != nil || !g.saveConflict || g.saveExit.open {
			return fmt.Errorf("river-debug: stale F5 did not remain on current screen: %v", err)
		}
		_, closing, err := g.beginRiverSaveFrame(false, true, g.writeRiverObserved)
		if err != nil || !closing || !g.saveExit.open || g.saveExit.discard {
			return fmt.Errorf("river-debug: no safe-default close confirmation: %v", err)
		}
		latest, err := save.OpenRiver(path)
		if err != nil || latest.Coins != newer.Coins {
			return fmt.Errorf("river-debug: stale close altered the existing synthetic profile: %v", err)
		}
		g.path = ""
		return nil
	case "save-busy-exit":
		dir, err := os.MkdirTemp("", "river-save-busy-preview-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "synthetic.json")
		state, observed, err := save.OpenRiverObserved(path)
		if err != nil {
			return err
		}
		if err := save.SaveRiverObserved(path, state, &observed); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, ".synthetic.json.write.lock"), nil, 0600); err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		g.path, g.saveRevision = path, observed
		defer func() { g.path = "" }()
		g.s.Coins = state.Coins + 23
		g.openFarmPanel(farmShipping, -1)
		if err := g.writeRiverObserved(path, g.s); !errors.Is(err, save.ErrBusy) {
			return fmt.Errorf("river-debug: expected genuine busy save: %v", err)
		}
		_, closing, err := g.beginRiverSaveFrame(false, true, g.writeRiverObserved)
		if err != nil || !closing || !g.saveExit.open || g.saveExit.discard || g.saveExit.failure != riverSaveExitBusy || g.saveConflict {
			return fmt.Errorf("river-debug: no safe-default busy close confirmation: %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, after) {
			return fmt.Errorf("river-debug: busy close altered the existing synthetic profile: %v", err)
		}
		return nil
	case "sleep-dawn-key", "sleep-dawn-hud", "sleep-dawn-fresh":
		return g.prepareRiverSleepDawnQA(scene)
	case "sleep-hud-stale", "sleep-hud-fresh":
		return g.prepareRiverHUDSleepQA(scene == "sleep-hud-fresh")
	case "sleep-aim", "sleep-door":
		s.Advance(7 * 60)
		door := s.Objects[0].Door()
		s.Player = door.Add(1, 0).Center()
		g.dir = r.At(1, 0)
		if scene == "sleep-door" {
			g.dir = r.At(-1, 0)
		}
		before := s.Minutes
		if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
			return err
		}
		if scene == "sleep-aim" && (s.Minutes != before || g.msg != riverSleepHint) ||
			scene == "sleep-door" && (s.Minutes != r.Day+360 || s.Player != door.Center()) {
			return fmt.Errorf("river-debug: sleep targeting did not preserve explicit intention")
		}
		return nil
	case "coop-collect", "coop-collect-after":
		s.Advance(4 * 60)
		for i := range s.Objects {
			o := &s.Objects[i]
			if o.Kind != r.Coop || len(o.Herd) != 2 {
				continue
			}
			s.Player = o.Door().Add(1, 0).Center()
			g.dir = r.At(-1, 0)
			o.Herd[0].Goods, o.Herd[1].Goods = 3, 3
			s.Economy.Bag = map[r.FarmItem]int{r.SeedItem(r.CropWheat): (r.BagSlots - 1) * r.StackLimit, r.EggItem: r.StackLimit - 2}
			if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
				return err
			}
			if !g.farmPanel.open || g.farmPanel.mode != farmPen || g.farmPanel.object != i {
				return fmt.Errorf("river-debug: normal coop door interaction did not open the pen")
			}
			p := s.PenCollection(i)
			if p.Taken() != 2 || p.Left() != 4 || g.farmPanel.focus != fAct+1 {
				return fmt.Errorf("river-debug: exact partial collect quote unavailable")
			}
			if scene == "coop-collect-after" {
				b := farmActionBox(1)
				g.farmActivate(g.farmHit(b.x+1, b.y+1))
				if still := s.PenCollection(i); still.Taken() != 0 || still.Left() != 4 || s.BagQty(r.EggItem) != r.StackLimit || g.farmHit(b.x+1, b.y+1) != 0 {
					return fmt.Errorf("river-debug: partial take or full-bag disable failed")
				}
			}
			return nil
		}
		return fmt.Errorf("river-debug: starter coop missing")
	case "gate-orientation":
		return g.prepareRiverGateArt()
	case "build-mouse-buy-ready", "build-mouse-buy-fresh":
		return g.prepareRiverBuildMouseAcquireQA(scene == "build-mouse-buy-fresh")
	case "build-buy-preview", "build-buy-placed":
		return g.prepareRiverBuyPreview(scene == "build-buy-placed")
	case "build-cultivation-blocked", "build-cultivation-placed":
		return g.prepareRiverBuildCultivation(scene == "build-cultivation-placed")
	case "build-fence", "build-sealed":
		s.Advance(4 * 60)
		g.build, g.kind = true, r.Fence
		g.aim = r.At(55, 92)
		if scene == "build-sealed" {
			for _, col := range []int{91, 93} {
				if msg := s.Place(r.Object{Kind: r.Fence, Foot: r.At(50, col)}, -1, true); msg != "" {
					return fmt.Errorf("river-debug: could not prepare entrance preview: %s", msg)
				}
			}
			g.aim = r.At(51, 92)
		}
		s.Player = g.aim.Add(1, 0).Center()
		g.dir = r.At(-1, 0)
		g.follow.reset(s.Player)
		stock := s.Stock[r.Fence]
		for range 3 {
			g.construction(riverInput{}, 0, 0)
		}
		want := ""
		if scene == "build-sealed" {
			want = "Chặn lối vào: " + r.Catalog[r.House].Name
		}
		if g.problem != want || g.preview.Foot != g.aim || s.Index(g.aim) >= 0 || s.Stock[r.Fence] != stock {
			return fmt.Errorf("river-debug: preview changed placement result or inventory: %q, want %q", g.problem, want)
		}
		return nil
	case "controller-night":
		g.inputHints.pad = true
		s.Advance(16 * 60)
		start := r.At(56, 169).Center()
		s.Player = start
		var in riverInput
		in.applyRiverStick(.62, 0)
		for range 24 {
			if err := g.stepRiver(in, 0, 0, false); err != nil {
				return err
			}
		}
		if math.Abs(g.velocity.X-.875) > 1e-6 ||
			math.Abs((s.Player.X-start.X)-20.3) > 1e-6 ||
			math.Abs(s.Player.Y-start.Y) > 1e-6 ||
			!s.Fits(s.Player) || r.Land(r.Locate(s.Player)) != r.Bridge {
			return fmt.Errorf("river-debug: analog bridge replay did not keep half speed and collision; x %.3f, velocity %.3f", s.Player.X-start.X, g.velocity.X)
		}
		g.aim = r.At(-10, -10)
		g.say("Thử cần analog mô phỏng: giữ 50% tốc độ trên cầu.")
		return nil
	case "weather-onset-dry", "weather-onset-wet":
		return g.prepareRiverWeatherHUD(scene == "weather-onset-wet")
	case "map-rain":
		s.Minutes, s.Phase, s.Remaining, s.Seed = 23*60+54, 1, 42, 123456
		g.showRiverMap()
		if g.mapRain != (r.RainForecast{ChangeIn: 13}) || s.Minutes != 23*60+54 || s.Phase != 1 || s.Remaining != 42 || s.Seed != 123456 {
			return fmt.Errorf("river-debug: rain forecast did not predict the overnight ramp without advancing")
		}
		return nil
	case "map-crops", "map-crops-gray":
		return g.prepareRiverCropMapQA()
	case "map":
		g.showRiverMap()
		return nil
	case "guide", "guide-grow":
		g.guideOpen = true
		if scene == "guide-grow" {
			focus := r.At(59, 94)
			if err := qaSow(s, focus); err != nil {
				return err
			}
			if err := qaGrow(s, focus, .36); err != nil {
				return err
			}
			g.tool, g.aim = r.Pour, focus
		}
		return nil
	case "tile-atlas-soil-dry", "tile-atlas-soil-wet", "tile-atlas-soil-off", "tile-atlas-soil-bare", "tile-atlas-soil-edge":
		return g.prepareRiverSoilAtlas(scene)
	case "tile-atlas-land-rock", "tile-atlas-water-rock", "tile-atlas-water-rock-next":
		return g.prepareRiverRockAtlasQA(scene)
	case "rocks":
		// Use real generated shore objects, in daylight, without a save file.
		land, water, ok := riverRockShore(s)
		if !ok {
			return fmt.Errorf("river-debug: no clear view of a land rock and a water shoal")
		}
		s.Advance(4 * 60)
		// Stand beside the rock so both surfaces remain in the normal frame.
		for _, p := range []r.Cell{land.Add(1, -2), land.Add(1, -1), land.Add(1, 0), land.Add(-1, -1), land.Add(0, -2)} {
			if s.Fits(p.Center()) {
				s.Player = p.Center()
				camera := g.cameraPixels()
				x := func(c r.Cell) int { return 2*(c.Col*r.Tile+r.Tile/2) - camera.x }
				y := func(c r.Cell) int { return 2*(c.Row*r.Tile+r.Tile/2) - camera.y }
				fmt.Printf("River rocks: land %v at (%d,%d), water %v at (%d,%d)\n", land, x(land), y(land), water, x(water), y(water))
				return nil
			}
		}
		return fmt.Errorf("river-debug: no walkable shore near land rock")
	case "farm-gesture-seed-ready", "farm-gesture-seed", "farm-gesture-workshop-ready", "farm-gesture-workshop":
		return g.prepareFarmGestureQA(scene == "farm-gesture-seed" || scene == "farm-gesture-seed-ready", scene == "farm-gesture-seed" || scene == "farm-gesture-workshop")
	case "seed-picker", "seed-shop":
		g.tool = r.Hoe
		before := s.Coins
		if !g.tryOpenCropPicker(true) || g.tool != r.Hoe {
			return fmt.Errorf("river-debug: could not open seed picker from Hoe")
		}
		for i, c := range r.Crops() {
			if c == r.CropApple {
				g.cropFocus = i
				if scene == "seed-shop" {
					g.confirmRiverCrop(i)
					if g.farmPanel.mode != farmShop || !g.farmPanel.open || g.farmPanel.pick != c ||
						g.farmPanel.page != i/8 || s.Coins != before || s.SelectedCrop != r.CropWheat || g.tool != r.Hoe {
						return fmt.Errorf("river-debug: out-of-stock seed did not open its shop listing without purchase")
					}
				}
				return nil
			}
		}
		return fmt.Errorf("river-debug: crop purchase fixture could not find apple")
	case "orders", "orders-paid":
		offer := s.LocalOrder()
		for _, line := range offer.Lines {
			s.Economy.Bag[line.Item] = line.Quantity
		}
		g.openFarmPanel(farmOrders, -1)
		if !offer.Available || !s.CanFulfillLocalOrder(offer.Sequence) || s.Coins != 100 {
			return fmt.Errorf("river-debug: starter local order was not available")
		}
		if scene == "orders-paid" {
			g.farmActivate(fAct)
			if !g.farmPanel.confirm || s.Coins != 100 {
				return fmt.Errorf("river-debug: local order did not require confirmation")
			}
			g.farmActivate(fAct)
			if s.Coins != 100+offer.Reward || s.Economy.LatestReceipt != nil || s.LocalOrder().Available {
				return fmt.Errorf("river-debug: local order did not reward once or altered shipping")
			}
		}
		return nil
	case "stall-review", "stall-reviewed":
		if err := qaOpenRiverStall(g); err != nil {
			return err
		}
		g.farmActivate(fAct + 4)
		g.activateStallReview(stallFive)
		if !g.farmPanel.stall.open || g.farmPanel.stall.quantity != 5 || s.Wood != 12 || s.Coins != 50 {
			return fmt.Errorf("river-debug: stall didn't offer exact read-only sale")
		}
		if scene == "stall-reviewed" {
			g.activateStallReview(stallConfirm)
			if g.farmPanel.stall.open || s.Wood != 7 || s.Coins != 60 {
				return fmt.Errorf("river-debug: confirmed stall sale must leave seven materials and gain ten coins")
			}
		}
		return nil
	case "greenhouse-seeds", "greenhouse-seeds-after":
		_, err := qaOpenRiverGreenhouse(g)
		if err != nil {
			return err
		}
		s = g.s
		seed, produce := r.SeedItem(r.CropWheat), r.ProduceItem(r.CropWheat)
		count, coins, wood := s.BagQty(seed), s.Coins, s.Wood
		g.farmActivate(fAct)
		if !g.farmPanel.confirm || s.BagQty(seed) != count || s.BagQty(produce) != 1 || s.Coins != coins || s.Wood != wood {
			return fmt.Errorf("river-debug: extractor preview spent something")
		}
		if scene == "greenhouse-seeds-after" {
			g.farmActivate(fAct)
			if s.BagQty(seed) != count+2 || s.BagQty(produce) != 0 || s.Coins != coins || s.Wood != wood || g.farmPanel.confirm {
				return fmt.Errorf("river-debug: explicit greenhouse conversion failed")
			}
		}
		return nil
	case "legacy-start", "legacy-running", "legacy-sold":
		s.Minutes = r.Day + 359
		s.Acquire(r.Windmill, false)
		i := -1
		for row := 53; row <= 76 && i < 0; row++ {
			for col := 72; col <= 121 && i < 0; col++ {
				o := r.Object{Kind: r.Windmill, Foot: r.At(row, col)}
				if s.Fits(o.Door().Center()) && s.Place(o, -1, false) == "" && s.Place(o, -1, true) == "" {
					i = s.Index(o.Foot)
				}
			}
		}
		if i < 0 {
			return fmt.Errorf("river-debug: could not buy/place a reachable windmill")
		}
		s.Player = s.Objects[i].Door().Center()
		g.openFarmPanel(farmWorkshop, i)
		wood, coins := s.Wood, s.Coins
		g.farmActivate(fLegacyStart)
		if !g.farmPanel.legacyStartArmed || s.Wood != wood || s.Objects[i].Work != 0 {
			return fmt.Errorf("river-debug: start preview spent before confirmation")
		}
		if scene == "legacy-start" {
			return nil
		}
		g.farmActivate(g.farmPanel.focus)
		batch := s.PlanLegacyBatch(i)
		if s.Wood != wood-2 || batch.MinutesLeft != 301 || batch.FinishMinute != 660 {
			return fmt.Errorf("river-debug: legacy hourly quote not 05:59 → 11:00: %+v", batch)
		}
		if scene == "legacy-sold" {
			s.Advance(301)
			g.farmActivate(fLegacySell)
			g.farmActivate(g.farmPanel.focus)
			if s.Wood != wood-2 || s.Coins != coins+12 || s.Objects[i].Stored != 0 || s.Objects[i].Work != 0 {
				return fmt.Errorf("river-debug: sell repeat started another batch or paid twice")
			}
		}
		return nil
	case "workshop-fodder-ready", "workshop-fodder-wait", "workshop-fodder-full":
		return g.prepareRiverFodderWorkshop(scene)
	case "workshop-batch", "workshop-made":
		s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 12
		s.Economy.Bag[r.MilkItem] = 2
		g.openFarmPanel(farmWorkshop, -1)
		g.farmActivate(fWorkshopBatch + 1)
		plan := g.workshopBatchPlan(0)
		if plan.Need != 5 || plan.Give != 15 || plan.Status != r.FarmBatchReady || s.BagQty(r.RationItem) != 9 || s.Coins != 100 {
			return fmt.Errorf("river-debug: workshop preview spent materials or reported the wrong batch")
		}
		if scene == "workshop-made" {
			g.farmActivate(fAct)
			if s.BagQty(r.ProduceItem(r.CropWheat)) != 7 || s.BagQty(r.RationItem) != 24 || s.Coins != 100 {
				return fmt.Errorf("river-debug: selecting the milling action did not apply exactly one chosen batch")
			}
		}
		return nil
	case "tool-footprint", "tool-footprint-gray":
		s.Minutes, s.Level, s.Can = 720, 2, 2
		g.tool, g.held, g.dir, g.aim = r.Pour, 48, r.At(0, 1), r.At(60, 94)
		s.Player = r.At(60, 93).Center()
		for _, p := range []r.Cell{r.At(59, 94), r.At(60, 94), r.At(60, 95), r.At(61, 96)} {
			s.Fields[p.ID()] = r.Plot{Crop: r.CropWheat, Planted: true, Growth: .72, Moist: 25}
		}
		f := s.Fields[r.At(59, 94).ID()]
		f.Moist = 100
		s.Fields[r.At(59, 94).ID()] = f
		s.Fields[r.At(61, 95).ID()] = r.Plot{Bare: true}
		var counts [r.BagFull + 1]int
		for _, target := range s.Targets(g.tool, g.aim, g.dir, g.charge()) {
			counts[target.Status]++
		}
		if counts[r.Invalid] != 1 || counts[r.Full] != 1 || counts[r.Ready] != 2 || counts[r.DryCan] != 5 {
			return fmt.Errorf("river-debug: expected four watering states: %v", counts)
		}
		g.say("+ dùng được · × ô không hợp lệ · ! bình thiếu nước · = đất đủ ẩm")
		return nil
	case "tool-full-bag":
		s.Minutes = 720
		g.tool, g.dir, g.aim = r.Reap, r.At(0, 1), r.At(59, 94)
		s.Player = r.At(59, 93).Center()
		s.Fields[g.aim.ID()] = r.Plot{Crop: r.CropWheat, Planted: true, Growth: 1, Moist: 80}
		s.Economy.Bag = map[r.FarmItem]int{r.EggItem: r.StackLimit * r.BagSlots}
		if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
			return err
		}
		if g.swing != nil || len(g.effects) != 0 || g.notice <= 0 || !s.Fields[g.aim.ID()].Planted ||
			s.Targets(g.tool, g.aim, g.dir, 0)[0].Status != r.BagFull {
			return fmt.Errorf("river-debug: full bag tried to harvest or did not explain the block: %s", g.msg)
		}
		return nil
	case "feel-hoe-before", "feel-hoe-hit", "feel-hoe-settled", "feel-water-before", "feel-water-hit", "feel-water-empty", "feel-water-cancel", "feel-water-mixed":
		return g.prepareSoilContactQA(scene)
	case "tool-hint":
		focus := r.At(59, 94)
		if err := qaSow(s, focus); err != nil {
			return err
		}
		plot := s.Fields[focus.ID()]
		plot.Moist = 42
		s.Fields[focus.ID()], s.Can = plot, 0
		g.tool, g.aim = r.Pour, focus
		g.applyTool(0)
		if g.notice == 0 || s.Fields[focus.ID()].Moist != 42 || s.Can != 0 {
			return fmt.Errorf("river-debug: water failure changed the plot or omitted feedback")
		}
		return nil
	case "crop-hover", "crop-hover-off", "crop-hover-seed", "crop-hover-ripe", "crop-hover-fruit":
		return g.prepareCropHoverQA(scene)
	case "crop", "crop-keyboard", "crop-pad":
		ripe := r.At(59, 96)
		focus := r.At(59, 94)
		fresh := r.At(60, 95)
		// Prepare all stages using real seeding, watering, and time advance.
		if err := qaSow(s, ripe); err != nil {
			return err
		}
		if err := qaGrow(s, ripe, 1); err != nil {
			return err
		}
		if err := qaSow(s, focus); err != nil {
			return err
		}
		if err := qaGrow(s, focus, .62); err != nil {
			return err
		}
		if err := qaSow(s, fresh); err != nil {
			return err
		}
		if scene != "crop" {
			s.Advance((9*60 - s.Minutes%r.Day + r.Day) % r.Day)
		}
		// Show an otherwise identical plot requiring water, regardless of
		// which weather event the debug clock crossed while setting up.
		p := s.Fields[focus.ID()]
		p.Moist = 28
		s.Fields[focus.ID()] = p
		g.tool, g.aim = r.Pour, focus
		if scene != "crop" {
			s.Player = focus.Add(-1, 0).Center()
			g.follow.reset(s.Player)
			const x, y = 860, 634 // Real Interaction button.
			tick := func(in riverInput) error {
				over, _ := g.routeMouse(&in, x, y, false, false, false)
				g.hoveredHUD = g.hitHUD(x, y)
				g.routeRiverAim(in, x, y, over, false, false, false)
				return g.stepRiver(in, x, y, false)
			}
			if err := tick(riverInput{}); err != nil {
				return err
			}
			c := g.cameraPixels()
			if g.hoveredHUD != rhAct || g.farmInspectTarget(c.x, c.y).Valid() {
				return fmt.Errorf("river-debug: moving mouse over the toolbar did not hide mouse crop inspection")
			}
			in := riverInput{dy: 1}
			if scene == "crop-pad" {
				in = riverInput{}
				in.applyRiverStick(0, .62)
			}
			if err := tick(in); err != nil {
				return err
			}
			if err := tick(riverInput{}); err != nil {
				return err
			}
			c = g.cameraPixels()
			if g.hoveredHUD != rhAct || g.farmInspectTarget(c.x, c.y) != focus {
				return fmt.Errorf("river-debug: parked mouse hid keyboard/controller crop inspection")
			}
		}
		return nil
	case "annual-uproot-quote", "annual-uproot-replant":
		return g.prepareAnnualUprootProof(scene == "annual-uproot-replant")
	case "orchard", "orchard-clear":
		focus, dir := r.At(59, 94), r.At(0, 1)
		s.Advance(4 * 60)
		s.SelectedCrop = r.CropApple
		if !s.BuySeeds(r.CropApple, 1) || s.Use(r.Sow, focus, dir, 0) != 1 || s.Use(r.Pour, focus, dir, 0) != 1 {
			return fmt.Errorf("river-debug: could not plant the starter apple tree")
		}
		if err := qaGrow(s, focus, 1); err != nil {
			return err
		}
		if s.Use(r.Reap, focus, dir, 0) != 1 {
			return fmt.Errorf("river-debug: harvest did not pick one apple")
		}
		p := s.Fields[focus.ID()]
		if !p.Planted || p.Timing().Phase != r.CropCycleFruit || p.Timing().Fraction != 0 || s.BagQty(r.ProduceItem(r.CropApple)) != 1 {
			return fmt.Errorf("river-debug: harvest did not leave a mature tree with the next fruit batch at zero progress")
		}
		g.tool, g.aim = r.Reap, focus
		if scene == "orchard-clear" {
			g.tool, g.dir = r.Clear, dir
			if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
				return err
			}
			if !g.plantClear.active || !s.Fields[focus.ID()].Planted || g.swing != nil {
				return fmt.Errorf("river-debug: first Clear did not leave the orchard intact")
			}
		}
		return nil
	case "pen-feed-preview", "pen-feed-after":
		return g.prepareRiverPenFeed(scene)
	case "coop-forecast":
		barn, coop := -1, -1
		for i, o := range s.Objects {
			switch o.Kind {
			case r.Barn:
				barn = i
			case r.Coop:
				coop = i
			}
		}
		if barn < 0 || coop < 0 || s.FeedPen(coop) != 6 || s.FeedPen(barn) != 3 {
			return fmt.Errorf("river-debug: could not feed the starter pens")
		}
		s.Advance(3*r.Day + 4*60)
		if !s.BuyAnimal(coop) || !s.BuyAnimal(coop) || !s.BuyFeed(1) || s.FeedPen(coop) != 1 {
			return fmt.Errorf("river-debug: could not add two hens to the forecast fixture")
		}
		if p := s.NextPenDawn(coop); p.Producing != 1 || p.Full != 2 || p.NeedsFeed != 1 {
			return fmt.Errorf("river-debug: unexpected forecast %+v", p)
		}
		s.Player = s.Objects[coop].Door().Center()
		g.dir, g.aim = r.At(-1, 0), s.Objects[coop].Foot
		if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
			return err
		}
		if !g.farmPanel.open || g.farmPanel.mode != farmPen || g.farmPanel.object != coop {
			return fmt.Errorf("river-debug: coop interaction did not open the forecast")
		}
		return nil
	case "shipping-grid-neighbor":
		s.Advance(4 * 60)
		s.Economy.Bag[r.EggItem], s.Economy.Bag[r.MilkItem] = 1, 1
		g.openFarmPanel(farmShipping, -1)
		g.farmActivate(fShipFilter + int(shipAvailable))
		g.farmActivate(fCell)
		g.farmNavigate(1, 0)
		if g.farmPanel.focus != fCell+1 || g.farmPanel.item != r.MilkItem || s.BagQty(r.EggItem) != 1 || s.BagQty(r.MilkItem) != 1 {
			return fmt.Errorf("river-debug: right should select Milk, without changing contents")
		}
		return nil
	case "seed-grid-neighbor":
		s.Advance(4 * 60)
		g.openFarmPanel(farmShop, -1)
		g.farmActivate(fCell)
		g.farmNavigate(1, 0)
		if g.farmPanel.focus != fCell+1 || g.farmPanel.pick != r.CropTomato || s.Coins != 100 {
			return fmt.Errorf("river-debug: right should select tomato without a purchase")
		}
		return nil
	case "shipping-date-soon", "shipping-date-next":
		wait, wantDay := r.Day-1, 1
		if scene == "shipping-date-next" {
			wait, wantDay = r.Day, 2
		}
		s.Advance(wait)
		s.Economy.Bag[r.EggItem] = 2
		if !s.Ship(r.EggItem, 2) || s.NextDawnDay() != wantDay || s.ShipmentValue() != 10 {
			return fmt.Errorf("river-debug: unexpected queued shipment or next date")
		}
		g.openFarmPanel(farmShipping, -1)
		return nil
	case "shipping-send", "shipping-send-after":
		s.Minutes = r.Day + 359
		item := r.ProduceItem(r.CropWheat)
		s.Economy.Bag[item] = 23
		g.openFarmPanel(farmShipping, -1)
		g.farmActivate(fAct + 1)
		if !g.farmPanel.send.open || g.farmPanel.send.quantity != 23 || s.ShipQty(item) != 0 {
			return fmt.Errorf("river-debug: send review did not quote all without queueing")
		}
		for range 3 {
			g.activateShippingSend(sendLess)
		}
		if g.farmPanel.send.quantity != 20 || s.BagQty(item) != 23 || s.Coins != 100 {
			return fmt.Errorf("river-debug: send quantity selection spent goods")
		}
		if scene == "shipping-send-after" {
			b := box{676, 457, 238, 46}
			x, y := b.x+b.w/2, b.y+b.h/2
			g.shippingSendPointer(x, y, true, false)
			g.shippingSendPointer(x, y, false, true)
			g.farmActivate(g.farmPanel.focus)
			if s.BagQty(item) != 3 || s.ShipQty(item) != 20 || s.Coins != 100 || s.Economy.LatestReceipt != nil {
				return fmt.Errorf("river-debug: partial send did not leave three wheat in the bag")
			}
			g.openFarmPanel(farmOrders, -1)
			g.farmActivate(fAct)
			g.farmActivate(fAct)
			if s.Coins != 122 || s.BagQty(item) != 0 || s.ShipQty(item) != 20 {
				return fmt.Errorf("river-debug: local order did not use only the retained wheat")
			}
			s.Advance(1)
			s.Advance(1)
			if got := s.Economy.LatestReceipt; got == nil || got.Total != 120 || len(got.Lines) != 1 ||
				got.Lines[0].Item != item || got.Lines[0].Quantity != 20 || s.Coins != 242 || s.ShipQty(item) != 0 {
				return fmt.Errorf("river-debug: receipt did not pay twenty wheat only once")
			}
			g.openFarmPanel(farmReceipt, -1)
		}
		return nil
	case "shipping-withdraw", "shipping-withdraw-after":
		s.Economy.Bag = map[r.FarmItem]int{r.ProduceItem(r.CropWheat): 35 * r.StackLimit, r.EggItem: r.StackLimit - 5}
		s.Economy.Shipping[r.EggItem] = 20
		g.openFarmPanel(farmShipping, -1)
		g.selectShippingFilter(shipQueued)
		if g.farmPanel.item != r.EggItem || s.MaxWithdrawShip(r.EggItem) != 5 {
			return fmt.Errorf("river-debug: shipping must show room to retrieve five of twenty eggs")
		}
		if scene == "shipping-withdraw-after" {
			b := farmActionBox(3)
			x, y := b.x+b.w/2, b.y+b.h/2
			g.farmPointer(x, y, true, false)
			g.farmPointer(x, y, false, true)
			g.farmActivate(g.farmPanel.focus)
			if s.BagQty(r.EggItem) != r.StackLimit || s.ShipQty(r.EggItem) != 15 ||
				s.ShipmentValue() != 75 || s.Coins != 100 || g.farmPanel.focus != fCell || s.Economy.LatestReceipt != nil {
				return fmt.Errorf("river-debug: pickup did not leave exactly fifteen eggs queued with safe focus")
			}
		}
		return nil
	case "coop", "barn", "shipping", "shipping-filter", "receipt":
		barn, coop := -1, -1
		for i, o := range s.Objects {
			switch o.Kind {
			case r.Barn:
				barn = i
			case r.Coop:
				coop = i
			}
		}
		if barn < 0 || coop < 0 || s.FeedPen(barn) != 3 || s.FeedPen(coop) != 6 {
			return fmt.Errorf("river-debug: could not prepare the starter pens")
		}
		s.Advance(r.Day)
		if s.Objects[barn].Herd[0].Goods != 1 || s.Objects[coop].Herd[0].Goods != 1 || s.Objects[coop].Herd[1].Goods != 1 {
			return fmt.Errorf("river-debug: starter herd did not produce one item per animal")
		}
		// Move the clock to daylight for evidence; the next settlement is unchanged.
		s.Advance(4 * 60)
		if scene == "shipping" || scene == "shipping-filter" || scene == "receipt" {
			if !s.CollectPen(coop) || !s.CollectPen(barn) || !s.Ship(r.EggItem, 2) || !s.Ship(r.MilkItem, 1) || s.ShipmentValue() != 18 {
				return fmt.Errorf("river-debug: shipment fixture did not yield 2 eggs + 1 milk = 18 coins")
			}
			for _, o := range s.Objects {
				if o.Kind == r.House {
					s.Player = o.Door().Center()
					break
				}
			}
			mode := farmShipping
			if scene == "receipt" {
				s.Advance(2 * r.Day) // Pay once, then retain the nonempty receipt across an empty 06:00.
				receipt := s.Economy.LatestReceipt
				if receipt == nil || receipt.Total != 18 || s.Coins != 118 || s.Economy.LastPayment != 0 {
					return fmt.Errorf("river-debug: receipt fixture did not retain 18 earned coins")
				}
				mode = farmReceipt
			}
			g.openFarmPanel(mode, -1)
			if scene == "shipping-filter" {
				if !s.BuyFeed(1) || len(g.farmGridItems()) != 4 {
					return fmt.Errorf("river-debug: expected seed, ration, eggs, and milk in all items")
				}
				b := shippingFilterBox(int(shipQueued))
				button := g.farmHit(b.x+b.w/2, b.y+b.h/2)
				if button != fShipFilter+int(shipQueued) {
					return fmt.Errorf("river-debug: shipping filter hitbox mismatch")
				}
				g.farmActivate(button)
				if len(g.farmGridItems()) != 2 {
					return fmt.Errorf("river-debug: pending filter included unshippable items")
				}
			}
			for i, item := range g.farmGridItems() {
				if item == r.EggItem {
					b := farmCellBox(i)
					hit := g.farmHit(b.x+b.w/2, b.y+b.h/2)
					if hit != fCell+i {
						return fmt.Errorf("river-debug: shipment item hitbox does not match its slot")
					}
					g.farmActivate(hit)
					break
				}
			}
			if g.farmPanel.item != r.EggItem {
				return fmt.Errorf("river-debug: shipment item could not receive focus")
			}
			return nil
		}
		idx := coop
		if scene == "barn" {
			idx = barn
		}
		s.Player = s.Objects[idx].Door().Center()
		g.dir, g.aim = r.At(-1, 0), s.Objects[idx].Foot
		if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
			return err
		}
		if !g.farmPanel.open || g.farmPanel.mode != farmPen || g.farmPanel.object != idx {
			return fmt.Errorf("river-debug: door interaction did not open the expected pen")
		}
		return nil
	default:
		return fmt.Errorf("river-debug: unknown scene %q", scene)
	}
}

// Aim through the same pointer code and reach check as a player. The rock
// pair finder is only used to locate a fixture; the renderer records the source.
func (g *riverGame) prepareRiverRockAtlasQA(scene string) error {
	s := g.s
	land, water, ok := riverRockShore(s)
	if !ok {
		return fmt.Errorf("river-debug: cannot find the existing rock pair")
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	target := land
	if scene != "tile-atlas-land-rock" {
		target = water
	}
	if scene == "tile-atlas-water-rock-next" {
		g.frame = 13
	}
	// Shoals are surrounded by water, so choose a bank position where
	// the mouse can point beyond the first (non-shoal) water tile.
	for radius := 1; radius <= 4; radius++ {
		for dr := -radius; dr <= radius; dr++ {
			for dc := -radius; dc <= radius; dc++ {
				if dr*dr+dc*dc > radius*radius {
					continue
				}
				bank := target.Add(dr, dc)
				v := bank.Center()
				if !bank.Valid() || r.Land(bank) >= r.Water || !s.Fits(v) {
					continue
				}
				s.Player = v
				g.follow.reset(v)
				g.debugTileGrid = true
				g.tool = r.Clear
				t, cam := target.Center(), g.cameraPixels()
				x, y := int(2*t.X)-cam.x, int(2*t.Y)-cam.y
				if g.hitHUD(x, y) != 0 {
					continue
				}
				in := riverInput{}
				over, _ := g.routeMouse(&in, x, y, false, false, false)
				g.routeRiverAim(in, x, y, over, false, false, false)
				if err := g.stepRiver(in, x, y, false); err != nil {
					return err
				}
				if !g.pointer || g.aim != target {
					return fmt.Errorf("river-debug: normal pointer did not reach rock %v from bank %v", target, bank)
				}
				fmt.Printf("River rock atlas: aimed %v from bank %v at draw frame %d\n", target, bank, g.frame)
				return nil
			}
		}
	}
	return fmt.Errorf("river-debug: no bank position within normal pointer reach of %v", target)
}

// riverRockShore finds a clear pairing of an actual generated land object and
// the existing procedural Rock_3 water decoration. It never inserts objects.
func riverRockShore(s *r.State) (land, water r.Cell, ok bool) {
	best := 99
	for _, o := range s.Objects {
		p := o.Foot
		if o.Kind != r.Rock || r.Land(p) != r.Grass || p.Row < 16 || p.Row > 86 || p.Col < 152 || p.Col > 188 {
			continue
		}
		clear := true
		for dr := 0; dr <= 3; dr++ {
			for dc := -1; dc <= 1; dc++ {
				i := s.Index(p.Add(dr, dc))
				if i >= 0 && s.Objects[i].Kind >= r.Oak && s.Objects[i].Kind <= r.Spruce {
					clear = false
				}
			}
		}
		if !clear {
			continue
		}
		for dr := -3; dr <= 3; dr++ {
			for dc := -7; dc <= 7; dc++ {
				q := p.Add(dr, dc)
				n := r.Hash(q.ID())
				dist := absRiver(dr) + absRiver(dc)
				if dist >= best || q.Row >= 54 && q.Row <= 58 || r.Land(q) != r.Water || n%7 == 0 || n%17 != 0 {
					continue
				}
				shallow, edge := false, false
				for _, d := range []r.Cell{r.At(1, 0), r.At(-1, 0), r.At(0, 1), r.At(0, -1)} {
					edge = edge || r.Land(q.Add(d.Row, d.Col)) != r.Water
					shallow = shallow || r.Land(q.Add(2*d.Row, 2*d.Col)) != r.Water
				}
				if shallow && !edge {
					best, land, water, ok = dist, p, q, true
				}
			}
		}
	}
	return
}

func qaSow(s *r.State, q r.Cell) error {
	s.SelectedCrop = r.CropWheat
	dir := r.At(0, 1)
	if s.Use(r.Sow, q, dir, 0) != 1 || s.Use(r.Pour, q, dir, 0) != 1 {
		return fmt.Errorf("river-debug: could not sow and water cell %v", q)
	}
	return nil
}

func qaGrow(s *r.State, q r.Cell, target float64) error {
	for i := 0; i < 14*r.Day; i++ {
		f := s.Fields[q.ID()]
		if f.Growth >= target {
			return nil
		}
		if f.Moist < 60 {
			s.Can = s.Capacity()
			if s.Use(r.Pour, q, r.At(0, 1), 0) != 1 {
				break
			}
		}
		s.Advance(1)
	}
	return fmt.Errorf("river-debug: crop at %v did not reach %.0f%%", q, target*100)
}

// Native proof runs the desktop press/hold/release path against fresh soil.
func (g *riverGame) prepareAnnualUprootProof(replant bool) error {
	s := g.s
	focus, dir := r.At(59, 94), r.At(0, 1)
	s.Advance(4 * 60)
	s.SelectedCrop = r.CropWheat
	if s.Use(r.Sow, focus, dir, 0) != 1 || !s.BuySeeds(r.CropTomato, 1) {
		return fmt.Errorf("river-debug: could not prepare wrong seed and a replacement")
	}
	f := s.Fields[focus.ID()]
	f.Moist, f.Growth = 68, .44
	s.Fields[focus.ID()] = f
	wheat, tomato := r.SeedItem(r.CropWheat), r.SeedItem(r.CropTomato)
	wheatBefore, tomatoBefore, coins, harvest := s.BagQty(wheat), s.BagQty(tomato), s.Coins, s.Harvest
	g.tool, g.dir = r.Clear, dir
	step := func(in riverInput) error { return g.stepRiver(in, 0, 0, false) }
	pressRelease := func() error {
		if err := step(riverInput{use: true, down: true}); err != nil {
			return err
		}
		for range 6 {
			if err := step(riverInput{down: true}); err != nil {
				return err
			}
		}
		return step(riverInput{})
	}
	if err := pressRelease(); err != nil {
		return err
	}
	if !g.plantClear.active || g.swing != nil || s.Fields[focus.ID()] != f || s.BagQty(wheat) != wheatBefore {
		return fmt.Errorf("river-debug: first action must only warn")
	}
	if !replant {
		return nil
	}
	if err := pressRelease(); err != nil {
		return err
	}
	if g.plantClear.active || g.swing == nil || s.Fields[focus.ID()] != f {
		return fmt.Errorf("river-debug: second release must schedule exactly one uproot")
	}
	for range 6 * poseTicks {
		if err := step(riverInput{}); err != nil {
			return err
		}
	}
	if s.Fields[focus.ID()] != (r.Plot{Moist: f.Moist}) || s.Coins != coins ||
		s.Harvest != harvest || s.BagQty(wheat) != wheatBefore || s.BagQty(r.ProduceItem(r.CropWheat)) != 0 {
		return fmt.Errorf("river-debug: confirmed annual clear changed soil, harvest, coins or old seed balance")
	}
	if !s.EquipSeed(r.CropTomato, 2) {
		return fmt.Errorf("river-debug: cannot equip replacement seed")
	}
	if err := step(riverInput{number: int(r.Sow) + 1}); err != nil {
		return err
	}
	if err := pressRelease(); err != nil {
		return err
	}
	for range 7 * poseTicks {
		if err := step(riverInput{}); err != nil {
			return err
		}
	}
	want := r.Plot{Moist: f.Moist, Planted: true, Crop: r.CropTomato}
	if s.Fields[focus.ID()] != want || s.BagQty(tomato) != tomatoBefore-1 {
		return fmt.Errorf("river-debug: different seed did not replant on the same wet tile")
	}
	g.say("Đã gieo lại cà chua trên cùng luống; độ ẩm giữ nguyên.")
	return nil
}

// Native proof exercises the shared mouse and keyboard/controller semantic
// routes with a fresh farm. Only a new click may act on the new quote.
func (g *riverGame) prepareFarmGestureQA(seed, fresh bool) error {
	s := g.s
	id := fAct + 1
	if seed {
		id = fAct
		g.openFarmPanel(farmShop, -1)
	} else {
		s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 10
		g.openFarmPanel(farmWorkshop, -1)
		g.farmActivate(fWorkshopBatch)
	}
	b := farmActionBox(id - fAct)
	x, y := b.x+b.w/2, b.y+b.h/2
	if g.farmHit(x, y) != id {
		return fmt.Errorf("river-debug: stale gesture setup has no active action")
	}
	g.farmPointer(x, y, true, false)
	if g.farmPanel.pressed != id {
		return fmt.Errorf("river-debug: mouse press did not start")
	}
	g.farmNavigate(1, 0)
	if !seed {
		g.farmActivate(g.farmPanel.focus)
		if g.workshopBatchCount() != 5 {
			return fmt.Errorf("river-debug: actual batch selection did not change to five")
		}
	}
	g.farmPointer(x, y, false, true)
	if seed {
		crop, coins := r.CropTomato, s.Coins
		item := r.SeedItem(crop)
		if g.farmPanel.pick != crop || s.BagQty(item) != 0 || coins != 100 {
			return fmt.Errorf("river-debug: changing seed while held spent from the wrong quote")
		}
		if !fresh {
			return nil
		}
		g.farmPointer(x, y, true, false)
		g.farmPointer(x, y, false, true)
		if !g.mapOpen || g.townUI.want == nil || *g.townUI.want != crop || s.Coins != coins || s.BagQty(item) != 0 {
			return fmt.Errorf("river-debug: fresh farm click did not mark the town gate without charging")
		}
		g.closeRiverMap()
		if err := g.qaTownSeedTrip(crop, 5); err != nil {
			return err
		}
		if s.BagQty(item) != 5 || s.Coins != coins-5*r.SeedPrice(crop) {
			return fmt.Errorf("river-debug: fresh town counter did not buy exactly five tomatoes")
		}
		return nil
	}
	wheat := r.ProduceItem(r.CropWheat)
	if s.BagQty(wheat) != 10 || s.BagQty(r.FlourItem) != 0 {
		return fmt.Errorf("river-debug: changed batch consumed old held press")
	}
	if !fresh {
		return nil
	}
	g.farmPointer(x, y, true, false)
	g.farmPointer(x, y, false, true)
	if s.BagQty(wheat) != 5 || s.BagQty(r.FlourItem) != 5 || s.Coins != 100 {
		return fmt.Errorf("river-debug: fresh click did not mill exactly five units")
	}
	return nil
}

func (g *riverGame) prepareRiverMapPointerQA(close bool) error {
	s := g.s
	at, minutes := s.Player, s.Minutes
	g.showRiverMap()
	g.stepRiverMapPin(riverMapPinInput{cycle: true})
	target := g.mapPin.cursor
	x, y := riverMapCellPoint(target)
	click := riverMapPinInput{x: int(x), y: int(y), press: true}
	g.stepRiverMapPin(click)
	g.stepRiverMapPin(riverMapPinInput{set: true}) // Enter/A wins over the old mouse owner.
	g.stepRiverMapPin(riverMapPinInput{x: click.x, y: click.y, release: true})
	if !g.mapPin.hasPin || g.mapPin.pin != target {
		return fmt.Errorf("river-debug: stale map release undid the controller pin")
	}
	b := riverMapClose.b
	x2, y2 := b.x+b.w/2, b.y+b.h/2
	g.stepRiverMapPin(click)
	g.stepRiverMapPin(riverMapPinInput{x: x2, y: y2, release: true})
	if !g.mapOpen || !g.mapPin.hasPin || g.mapPin.pin != target {
		return fmt.Errorf("river-debug: map drag into Close changed the modal or pin")
	}
	if close {
		g.stepRiverMapPin(riverMapPinInput{x: x2, y: y2, press: true})
		g.stepRiverMapPin(riverMapPinInput{x: x2, y: y2, release: true})
		if g.mapOpen || !g.mapPin.hasPin || g.riverMapPinBearing() == "" {
			return fmt.Errorf("river-debug: a new deliberate Close failed or dropped the pin")
		}
	}
	if s.Minutes != minutes || s.Player != at {
		return fmt.Errorf("river-debug: map pointer advanced game time or moved the player")
	}
	return nil
}

func (g *riverGame) prepareRiverHUDSleepQA(fresh bool) error {
	s := g.s
	s.Advance(6 * 60)
	door := s.Objects[0].Door()
	s.Player, g.dir = door.Add(1, 0).Center(), r.At(1, 0)
	g.follow.reset(s.Player)
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		return fmt.Errorf("river-debug: could not queue one egg")
	}
	price, coins, minutes := r.EggItem.Price(), s.Coins, s.Minutes
	const x, y = 860, 634
	tick := func(in riverInput, press, down, release bool) error {
		over, _ := g.routeMouse(&in, x, y, press, down, release)
		g.routeRiverAim(in, x, y, over, press, down, false)
		return g.stepRiver(in, x, y, false)
	}
	if err := tick(riverInput{}, true, true, false); err != nil {
		return err
	}
	if err := tick(riverInput{dy: -1}, false, false, true); err != nil {
		return err
	}
	if g.aim != door || s.Minutes != minutes || s.Coins != coins || s.ShipQty(r.EggItem) != 1 ||
		s.Economy.LatestReceipt != nil || g.msg != riverSleepRetry {
		return fmt.Errorf("river-debug: a stale HUD release skipped noon or settled the shipment")
	}
	if !fresh {
		return nil
	}
	if err := tick(riverInput{}, true, true, false); err != nil {
		return err
	}
	if err := tick(riverInput{}, false, false, true); err != nil {
		return err
	}
	receipt := s.Economy.LatestReceipt
	if s.Minutes != r.Day+360 || s.Coins != coins+price || s.ShipQty(r.EggItem) != 0 ||
		receipt == nil || s.Economy.LastPayment != price {
		return fmt.Errorf("river-debug: deliberate new sleep did not pay the dawn shipment exactly once")
	}
	if err := tick(riverInput{}, false, false, true); err != nil {
		return err
	}
	if s.Minutes != r.Day+360 || s.Coins != coins+price || s.Economy.LatestReceipt != receipt {
		return fmt.Errorf("river-debug: repeated old release ran Sleep again")
	}
	return nil
}

// Use the real input-frame clock and house interaction against a fresh farm.
func (g *riverGame) prepareRiverSleepDawnQA(scene string) error {
	s := g.s
	s.Advance(r.Day - 1)
	expectedDawn := s.NextDawnDay()
	door := s.Objects[0].Door()
	s.Player, g.dir = door.Add(1, 0).Center(), r.At(-1, 0)
	g.follow.reset(s.Player)
	s.Economy.Bag[r.EggItem] = 1
	coop := -1
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			coop = i
			break
		}
	}
	if !s.Ship(r.EggItem, 1) || coop < 0 || s.FeedPen(coop) != 6 {
		return fmt.Errorf("river-debug: could not prepare the shipment and both hens")
	}
	coins, price := s.Coins, r.EggItem.Price()
	const x, y = 860, 634
	tick := func(in riverInput, press, down, release bool) error {
		over, _ := g.routeMouse(&in, x, y, press, down, release)
		g.advanceRiverInputFrame(&in)
		g.routeRiverAim(in, x, y, over, press, down, false)
		return g.stepRiver(in, x, y, false)
	}
	if scene == "sleep-dawn-key" {
		g.frame = 119
		if err := tick(riverInput{act: true}, false, false, false); err != nil {
			return err
		}
	} else {
		g.frame = 118
		if err := tick(riverInput{}, true, true, false); err != nil {
			return err
		}
		if g.mouseSleep.source != s || g.mouseSleep.dawn != expectedDawn {
			return fmt.Errorf("river-debug: valid 05:59 mouse press did not witness that morning")
		}
		if err := tick(riverInput{}, false, true, false); err != nil {
			return err
		}
		if err := tick(riverInput{}, false, false, true); err != nil {
			return err
		}
	}
	receipt := s.Economy.LatestReceipt
	if s.Minutes != r.Day+360 || s.Economy.LastPaidDay != expectedDawn || s.ShipQty(r.EggItem) != 0 ||
		s.Coins != coins+price || s.Economy.LastPayment != price || receipt == nil ||
		s.PenCollection(coop).Stored() != 2 || s.Objects[coop].Feed != 4 {
		return fmt.Errorf("river-debug: natural dawn must deliver the egg and feed both hens once")
	}
	if scene != "sleep-dawn-fresh" {
		return nil
	}
	if err := tick(riverInput{}, true, true, false); err != nil {
		return err
	}
	if err := tick(riverInput{}, false, false, true); err != nil {
		return err
	}
	if s.Minutes != 2*r.Day+360 || s.Economy.LastPaidDay != expectedDawn+1 ||
		s.PenCollection(coop).Stored() != 4 || s.Objects[coop].Feed != 2 ||
		s.Coins != coins+price || s.Economy.LastPayment != 0 || s.Economy.LatestReceipt != receipt {
		return fmt.Errorf("river-debug: fresh click at visible 06:00 must sleep once without repaying")
	}
	return nil
}

package desktop

import (
	"fmt"
	"math"
	"slices"
	"sync/atomic"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const poseTicks = 4
const seedLanding = 4 * poseTicks

type toolSwing struct {
	action      actors.Action
	tick, level int
	crop        r.Crop
	uproot      riverAnnualUproot
	mining      riverMiningSwing
	upgrade     riverUpgradeSwing
}

type riverGame struct {
	xpHUD                                       riverXPHUD
	farmCropScratch                             []riverFarmCropLayer
	farmDepthScratch                            []riverFarmDepthLayer
	soilChunks                                  riverSoilChunks
	grassBatch                                  riverGrassBatch
	realtimeSession                             riverRealtimeSession
	penRimAtlas                                 riverPenRimAtlas
	penPathCache                                riverPenPathCache
	soilAtlas                                   riverSoilAtlas
	treeFX                                      riverTreeFX
	treeRenderExport                            bool
	siloPanel                                   riverSiloPanel
	hivePanel                                   riverHivePanel
	hiveBees                                    riverHiveBees
	hiveBeeAtlas                                riverHiveBeeAtlas
	hiveBeeSources                              []riverHiveBeeSource
	hiveBuild                                   riverHiveBuild
	warehousePanel                              riverWarehousePanel
	motion                                      riverMotionPreference
	motionGate, motionCloseGate                 riverMotionGate
	motionFrameSeen                             bool
	motionViewport                              atomic.Uint64
	interiorUI                                  riverInteriorPanel
	interiorArt                                 interiorArtSet
	interiorArtReady                            bool
	interiorArtError                            error
	wind                                        riverWind
	footBrush                                   riverFootTrail
	brushShapes                                 map[brushShapeID]brushShape
	townLoops                                   map[string]townAnimatedArt
	townYards                                   []yardView
	townFrames                                  map[string]townNativeFrame
	townGround                                  townGroundCache
	townBoundaryImages                          map[string][16]*e.Image
	townUI                                      riverTownUI
	forge                                       riverForgePanel
	townTrade                                   riverTownTradePanel // transient, shopkeeper-bound review
	dockTrim                                    *e.Image            // same deck art, without its authored flat water matte on supports
	shoreDebug                                  shoreCollisionCache
	debugTileGrid, debugCollision               bool
	inputHints                                  riverInputHints
	farmPanel                                   riverFarmPanel
	timedFeel                                   timedWorkshopFeel
	originalFX                                  riverOriginalFX
	residentOrders                              riverResidentOrdersUI
	marketPanel                                 riverMarketPanel
	kitchenPanel                                riverKitchenPanel
	fishing                                     riverFishingUI
	journalUI                                   riverCollectionPanel
	gardenBoard                                 riverGardenBoard
	gardenCeremonyFlash                         int
	affinityPanel                               riverAffinityPanel
	affinityNoticeID                            string
	collectionNatureReady                       bool
	fishingSprites                              *actors.FishingSprites
	saveNotice                                  riverSaveNotice
	saveRevision                                save.RiverRevision
	browserWrite                                func(*r.State) error
	saveConflict                                bool
	saveExit                                    riverSaveExit
	systemMenu                                  riverSystemMenu
	plantClear                                  riverPlantClear
	pathReclaim                                 riverPathReclaim
	buildingReturn                              riverBuildingReturn
	forestryBuild                               riverForestryBuild
	penInspect                                  r.PenRef
	penInspectOn                                bool
	penBuild                                    riverPenBuildUI
	guideOpen, guidePaid, mapOpen               bool
	mapTexture                                  *e.Image
	farmJPEG                                    farmJPEGExport
	mapPin                                      riverMapPinState
	mapRain                                     r.RainForecast
	velocity                                    world.Vec
	detour                                      r.DetourAssist
	detourSeen                                  bool
	follow                                      riverFollow
	inv                                         riverInventory
	cropPicker                                  bool
	cropTarget                                  int
	slotMouse                                   riverSlotPress
	cropFocus                                   int
	quickOwner                                  *r.State
	quickActive                                 int
	hoveredHUD, pressedHUD, armedHUD            int
	mouseAcquire                                riverMouseAcquirePress
	mouseSleep                                  riverMouseSleepPress
	mouseWorld, inspectMouse                    bool
	miningFeel                                  riverMiningFeel
	miningReleaseDenied                         bool // interrupted held gesture cannot release on a surface node
	effects                                     []fieldEffect
	swing                                       *toolSwing
	stride, idle                                float64
	route                                       []r.Cell
	ui                                          *Game
	s                                           *r.State
	path                                        string
	check, drawn, walk, build, help, pointer    bool
	art                                         map[string]*e.Image
	shoreArtGeneration                          *r.ShoreStamp
	artSourcePaths                              map[string]string
	cast                                        *actors.TownCast
	actors                                      *actors.Sprites
	animals                                     *animalart.Art
	animalHeadings                              riverAnimalHeadings
	crop                                        *cropart.RiverArt
	cropReview                                  *riverCropReview
	view, ghost, foreground, playerLayer        *e.Image
	frame, held, moving, mouseX, mouseY, notice int
	msg                                         string
	dir, aim                                    r.Cell
	preview                                     r.Object
	problem                                     string
	kind                                        r.Kind
	tool                                        r.Tool
}

func RunRiver(root, path string, check bool) error {
	return runRiverGame(root, path, check, nil)
}

func runRiverGame(root, path string, check bool, review *riverCropReview) error {
	var s *r.State
	var revision save.RiverRevision
	if path == "" {
		s = r.New()
	} else {
		var err error
		s, revision, err = save.OpenRiverForPlay(path)
		if err != nil {
			return err
		}
	}
	return runRiverSession(root, path, check, review, s, revision, nil, nil, riverNativeSessionMotion(path, check, review != nil))
}

func runRiverSession(root, path string, check bool, review *riverCropReview, s *r.State, revision save.RiverRevision, browserWrite func(*r.State) error, font []byte, motion riverMotionPreference) error {
	if review != nil {
		if err := review.plant(s); err != nil {
			return err
		}
	}
	face, err := riverSessionFace(font)
	if err != nil {
		return err
	}
	g := &riverGame{motion: motion, cropReview: review, saveRevision: revision, browserWrite: browserWrite, s: s, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}, reduced: motion.reduced}, path: path, check: check, dir: r.At(1, 0), moving: -1, kind: r.Fence, tool: r.Sow, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
	if review == nil {
		s.SelectedCrop = s.PrimarySeed()
	}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(root); err != nil {
		return err
	}
	if review != nil {
		for _, k := range r.Crops() {
			if !g.crop.Available(k) {
				return fmt.Errorf("missing local crop art: %s", k.Name())
			}
		}
	}

	title := "Cozy Farm   •   Nông trại bên suối"
	if review != nil {
		e.SetRunnableOnUnfocused(true)
	}
	if path == "" {
		title += "   •   Xem thử, không lưu"
	}
	e.SetWindowTitle(title)
	e.SetWindowSize(1280, 720)
	e.SetWindowResizingMode(e.WindowResizingModeEnabled)
	e.SetWindowClosingHandled(true)

	g.initializeRiverGuide(check, review != nil)
	if !check && review == nil {
		if err = g.configureRiverRealtime(); err != nil {
			return err
		}
	}
	defer g.soilChunks.clear()
	defer g.soilAtlas.clear()
	err = e.RunGame(g)
	if err == nil && review != nil {
		return review.err
	}
	return err
}

const riverOutdoorStarterTip = "Chọn công cụ rồi nhấp vào ô đất gần bạn để làm vườn"
const riverInteriorStarterTip = "B/Y: Nội thất · E/X tại cửa: Ra sân"

func (g *riverGame) initializeRiverGuide(check, review bool) {
	if g.s.InInterior() {
		g.resetInteriorUI()
		return
	}
	s := g.s
	if !check && !review && s.Minutes == 360 && s.Harvest == 0 && s.Player == r.StarterPosition().Center() && s.SelectedCrop == r.CropWheat {
		g.dir = r.At(0, 1)
		g.guideOpen = true
	} else {
		g.say(riverOutdoorStarterTip)
	}
}

func (g *riverGame) Layout(outsideW, outsideH int) (int, int) {
	// Outside dimensions are available on desktop and browser, unlike WindowSize
	// (which always reports 0,0 on JS). This is presentation/input metadata only.
	if outsideW > 0 && outsideH > 0 {
		g.motionViewport.Store(uint64(uint32(outsideW))<<32 | uint64(uint32(outsideH)))
	}
	return 1280, 720
}
func (g *riverGame) say(msg string) {
	g.msg = msg
	g.notice = 195
	g.gardenCeremonyFlash = 0
	g.affinityNoticeID = ""
}

// Round once in world space. The camera and the player's feet must agree
// even when the simulation moves by a fractional pixel each tick.
// Two cascaded low-pass filters ease both starts and stops without overshoot.
// Keep their state at world precision and round only the final view.
type riverFollow struct {
	goal, center, last world.Vec
	ready              bool
}

func (f *riverFollow) reset(p world.Vec) {
	*f = riverFollow{goal: p, center: p, last: p, ready: true}
}

func (f *riverFollow) advance(p world.Vec) {
	const alpha = .30
	f.last = p
	f.goal = f.goal.Add(p.Sub(f.goal).Scale(alpha))
	f.center = f.center.Add(f.goal.Sub(f.center).Scale(alpha))
	if world.Dist2(f.center, p) < .0001 && world.Dist2(f.goal, p) < .0001 {
		f.reset(p)
	}
}

// Quantize after 2x scaling. The low bit scrolls the native scene by
// one display pixel without filtering the pixel art.
type riverCamera struct{ x, y, px, py int }

func (g *riverGame) cameraPixels() riverCamera {
	if g.s.InTown() {
		return g.townCamera()
	}
	return g.cameraPixelsAt(g.s.Player)
}

// Farm presentation math needs only a pose and the follow/review state. A
// caller displaying already-rendered feet must not borrow a whole State.
func (g *riverGame) cameraPixelsAt(pos world.Vec) riverCamera {
	px, py := int(math.Round(2*pos.X)), int(math.Round(2*pos.Y))
	center := pos
	if g.follow.ready && g.follow.last == pos {
		center = g.follow.center
	}
	x := max(0, min(2*r.Cols*r.Tile-1280, int(math.Round(2*center.X))-640))
	y := max(0, min(2*r.Rows*r.Tile-720, int(math.Round(2*center.Y))-360))
	if g.cropReview != nil {
		ox, oy := g.cropReview.origin()
		x, y = 2*ox, 2*oy
	}
	return riverCamera{x, y, px, py}
}

func (c riverCamera) worldAt(mx, my int) world.Vec {
	return world.Vec{X: float64(mx+c.x) / 2, Y: float64(my+c.y) / 2}
}
func (g *riverGame) animateStep(before world.Vec) {
	g.footBrush.walk(g.s, before, g.s.Player)
	distance := math.Sqrt(world.Dist2(before, g.s.Player))
	g.walk = distance > 0
	if !g.walk {
		g.stride = 0
		g.idle = math.Mod(g.idle+1.0/60, 2)
		return
	}
	g.idle = 0
	// Six frames per cycle, six ticks per frame at regular walking speed.
	g.stride = math.Mod(g.stride+distance, 63)
}
func (g *riverGame) playerTime() float64 {
	if !g.walk {
		return g.idle
	}
	// Start on the ground-contact pose, frame 2. DrawPlayer samples at 9 fps.
	return (2 + g.stride/10.5) / 9
}

type riverInput struct {
	dx, dy                                                           float64
	use, down, cancel, act, build, buy, craft, move, remove, upgrade bool
	cycle, number                                                    int
	padDpad                                                          riverPadDpad
	mouseAct                                                         bool
	mouseSleep                                                       riverMouseSleepPress
	treeMode                                                         bool
	keyDawn                                                          riverDawnPlan
	fishRaw                                                          riverFishingRawInput
}

// Convert the stick's circular deadzone to a proportional 0–1 input.
// Digital diagonals are normalized later by the shared movement simulation.
func riverStickAxes(x, y float64) (float64, float64) {
	const deadzone = .24
	length := math.Hypot(x, y)
	if math.IsNaN(length) || math.IsInf(length, 0) || length <= deadzone {
		return 0, 0
	}
	magnitude := (min(1., length) - deadzone) / (1 - deadzone)
	return x / length * magnitude, y / length * magnitude
}

func (in *riverInput) applyRiverStick(x, y float64) {
	if vx, vy := riverStickAxes(x, y); vx != 0 || vy != 0 {
		// Do not combine one stick axis with a previously read keyboard axis.
		in.dx, in.dy = vx, vy
	}
}

func riverControls() riverInput {
	key := e.IsKeyPressed
	tap := inpututil.IsKeyJustPressed
	axis := func(a, b bool) float64 {
		if a == b {
			return 0
		}
		if a {
			return 1
		}
		return -1
	}
	x := riverInput{dx: axis(key(e.KeyD) || key(e.KeyArrowRight), key(e.KeyA) || key(e.KeyArrowLeft)), dy: axis(key(e.KeyS) || key(e.KeyArrowDown), key(e.KeyW) || key(e.KeyArrowUp)),
		use: tap(e.KeySpace), down: key(e.KeySpace),
		cancel: tap(e.KeyEscape) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight), act: tap(e.KeyE), build: tap(e.KeyB), buy: tap(e.KeyP), craft: tap(e.KeyC), move: tap(e.KeyM), remove: tap(e.KeyR), upgrade: tap(e.KeyU)}
	for i, k := range []e.Key{e.Key1, e.Key2, e.Key3, e.Key4, e.Key5, e.Key6, e.Key7, e.Key8} {
		if tap(k) {
			x.number = i + 1
		}
	}
	_, wheel := e.Wheel()
	x.cycle = int(axis(tap(e.KeyX) || wheel < 0, tap(e.KeyZ) || wheel > 0))
	for _, id := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		hit := func(b e.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
		a := e.StandardGamepadButtonRightBottom
		x.use = x.use || hit(a)
		x.down = x.down || e.IsStandardGamepadButtonPressed(id, a)
		x.cancel = x.cancel || hit(e.StandardGamepadButtonRightRight)
		x.act = x.act || hit(e.StandardGamepadButtonRightLeft)
		x.build = x.build || hit(e.StandardGamepadButtonRightTop)
		x.cycle += int(axis(hit(e.StandardGamepadButtonFrontTopRight), hit(e.StandardGamepadButtonFrontTopLeft)))
		for _, d := range [...]struct {
			button e.StandardGamepadButton
			pad    riverPadDpad
		}{
			{e.StandardGamepadButtonLeftLeft, riverPadLeft},
			{e.StandardGamepadButtonLeftTop, riverPadUp},
			{e.StandardGamepadButtonLeftRight, riverPadRight},
			{e.StandardGamepadButtonLeftBottom, riverPadDown},
		} {
			if hit(d.button) {
				x.padDpad |= d.pad
			}
		}
		x.upgrade = x.upgrade || hit(e.StandardGamepadButtonCenterLeft)
		x.applyRiverStick(
			e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickHorizontal),
			e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickVertical),
		)
		break
	}
	return x
}
func (g *riverGame) charge() int { return min(g.s.Level, g.held/24) }
func (g *riverGame) Update() (updateErr error) {
	if !g.xpHUD.seen {
		g.observeRiverXP()
	}
	defer g.observeRiverXP()
	g.pollFarmJPEG()
	if g.systemMenu.blocks() && e.IsWindowBeingClosed() {
		// Even during a realtime catch-up, an explicit X inside Pause
		// opens/revisits the guarded review instead of exiting directly.
		g.requestRiverSystemExit()
		return nil
	}
	// Realtime reconciliation precedes every gameplay/pause/menu input.
	// Keep the failed-save overlay operable; the next normal frame reconciles.
	if g.realtimeSession.runner != nil && !g.saveExit.open {
		if inpututil.IsKeyJustPressed(e.KeyF5) {
			g.realtimeSession.retryTicks = 0
		}
		if g.stepRiverRealtime(g.writeRiverObserved) {
			g.velocity = world.Vec{}
			g.detour.Reset()
			if e.IsWindowBeingClosed() {
				if g.realtimeSession.failure != nil || g.saveConflict {
					f := classifyRiverSaveExit(g.realtimeSession.failure)
					if g.saveConflict {
						f = riverSaveExitConflict
					}
					// Do not overwrite the observed primary when migration/CAS failed.
					g.saveExit = riverSaveExit{open: true, failure: f}
				} else {
					// Input was blocked and the last offline chunk is already committed.
					return e.Termination
				}
			}
			return nil
		}
		if g.realtimeSession.adopted {
			// An input edge from the old state cannot be applied to the new owner.
			g.s.PreparePenLayouts()
			return nil
		}
	}
	// Pause consumes its own frames after the existing real-time
	// reconciliation. The guarded close confirmation is nested under it.
	if g.systemMenu.blocks() {
		return g.updateRiverSystemMenu()
	}
	defer func() {
		if g.s != nil {
			g.s.PreparePenLayouts()
		}
	}()
	g.detourSeen = false
	defer func() {
		if !g.detourSeen {
			if g.detour.Active() {
				g.velocity = world.Vec{}
			}
			g.detour.Reset()
		}
	}()
	focused := e.IsFocused()
	g.settleHiveBeeState(focused)
	defer g.settleHiveBeeState(focused)
	forestWasActive := g.forestryBuild.active
	hiveWasActive := g.hiveBuildActive()
	g.settleHiveBuild(focused)
	defer g.settleHiveBuild(focused)
	g.settleTreeFX(focused)
	g.settleForestryBuild(focused)
	defer g.settleForestryBuild(focused)
	defer g.settleTreeFX(focused)
	g.validatePenUIContext()
	g.motionFrameSeen = false
	if !g.help || !focused {
		g.motionGate, g.motionCloseGate = riverMotionGate{}, riverMotionGate{}
	}
	defer func() {
		if !g.motionFrameSeen {
			g.motionGate, g.motionCloseGate = riverMotionGate{}, riverMotionGate{}
		}
	}()
	before := g.beginOriginalFX(focused)
	defer func() { g.endOriginalFX(before, focused && updateErr == nil) }()
	if g.gardenCeremonyFlash > 0 && (!focused || !g.s.InTown() || g.townModalOpen()) {
		g.gardenCeremonyFlash = 0
	}
	g.settleMiningUpdate(focused)
	defer g.settleMiningUpdate(focused)
	g.fishingSyncOwner()
	if !e.IsFocused() && (g.fishing.selected || g.fishingModal()) {
		g.fishingInterruptOldModal()
	}
	if g.fishingOtherModal() {
		g.fishingInterruptOldModal()
	}
	defer func() {
		if g.fishingOtherModal() {
			g.fishingInterruptOldModal()
		}
	}()
	g.advanceTimedWorkshopFeel()
	g.consumeMarketClock()
	g.footBrush.advance(g.s)
	if !g.build || g.saveExit.open || g.mapOpen || g.help || g.inv.open || g.cropPicker || g.farmPanel.open {
		g.pathReclaim = riverPathReclaim{}
	}
	if g.buildingReturn.until != 0 {
		g.clearRiverBuildingReturnOutsideMode()
		defer g.clearRiverBuildingReturnOutsideMode()
	}
	g.trackRiverInputHints()
	g.settleForgeOverlay()
	defer g.settleForgeOverlay()
	if g.saveExit.open {
		g.interruptInteriorInput()
		g.interruptGardenInput()
		g.interruptAffinityInput()
		g.collectionInterrupt()
		g.interruptMarketInput()
		g.interruptKitchenInput()
		g.fishingInterruptOldModal()
		g.interruptFarmPanelInput()
		g.interruptSiloInput()
		g.interruptHivePanel()
		g.cancelHiveBuild()
		g.interruptWarehouseInput()
		g.inv.cancelPointer()
		g.plantClear = riverPlantClear{}
		g.mouseSleep = riverMouseSleepPress{}
		saveFirst := g.saveExit.saveBeforeExit
		return g.finishRiverSaveExit(g.updateRiverSaveExit(), saveFirst, g.writeRiverObserved)
	}
	manual, closingWindow := inpututil.IsKeyJustPressed(e.KeyF5), e.IsWindowBeingClosed()
	forestrySave := forestWasActive && (manual || closingWindow)
	hiveSave := (hiveWasActive || g.hivePanel.open) && (manual || closingWindow)
	if hiveSave {
		g.cancelHiveBuild()
		g.interruptHivePanel()
	}
	if manual || closingWindow {
		g.interruptForestryBuild()
	}
	warehouseSave := (manual || closingWindow) && g.warehousePanel.open
	if warehouseSave {
		g.interruptWarehouseInput()
	}
	siloSave := (manual || closingWindow) && g.siloPanel.open
	if siloSave {
		g.interruptSiloInput()
	}
	if (manual || closingWindow) && g.s.InInterior() {
		g.interruptInteriorInput()
	}
	gardenSave := (manual || closingWindow) && g.gardenModal()
	if gardenSave {
		g.interruptGardenInput()
	}
	affinitySave := (manual || closingWindow) && g.affinityModal()
	if affinitySave {
		g.interruptAffinityInput()
	}
	collectionSave := (manual || closingWindow) && g.collectionModal()
	if collectionSave {
		g.collectionInterrupt()
	}
	if (manual || closingWindow) && g.marketPanel.mode != 0 {
		g.interruptMarketInput()
	}
	kitchenSave := (manual || closingWindow) && g.kitchenPanel.owner != nil
	if kitchenSave {
		g.interruptKitchenInput()
	}
	fishSave := (manual || closingWindow) && (g.fishing.selected || g.fishingModal())
	if fishSave {
		g.fishingBeforeSave()
	}
	saveFrame, closing, saveErr := g.beginRiverSaveFrame(manual, closingWindow, g.writeRiverObserved)
	if closing || saveErr != nil || fishSave || collectionSave || kitchenSave || gardenSave || affinitySave || siloSave || warehouseSave || forestrySave || hiveSave {
		return saveErr
	}
	if (forestWasActive || hiveWasActive) && !focused {
		return nil
	}
	if focused && !g.check && !saveFrame.handled && (inpututil.IsKeyJustPressed(e.KeyEscape) || townPadTap(e.StandardGamepadButtonRightRight)) {
		if !g.riverEscapeExistingModal() {
			return g.routeRiverSystemEscape()
		}
		// Existing modal owns Escape; prevent subsequent held input from
		// leaking to a newly revealed screen after its cancellation.
		defer func() {
			g.systemMenu.neutral = true
			g.neutralizeRiverSystemInput()
		}()
	}
	if g.warehousePanel.open {
		g.updateWarehousePanel()
		return nil
	}
	if g.hivePanel.open {
		g.updateHivePanel()
		return nil
	}
	if g.siloPanel.open {
		g.updateSiloPanel()
		return nil
	}
	if g.gardenModal() {
		g.gardenInput()
		return nil
	}
	if g.affinityModal() {
		g.affinityInput()
		return nil
	}
	if g.collectionModal() {
		g.collectionInput()
		return nil
	}
	if g.s.InInterior() {
		return g.updateInterior(&saveFrame)
	}
	if !e.IsFocused() && g.fishing.selected {
		return nil
	}
	if g.fishingModal() {
		g.fishingPanelInput()
		return nil
	}
	if g.kitchenPanel.owner != nil {
		g.kitchenInput()
		return nil
	}
	if g.marketPanel.mode != 0 {
		g.marketInput()
		return nil
	}
	if g.residentOrders.open {
		g.residentOrderInput()
		return nil
	}
	if g.s.InTown() {
		return g.updateTown(&saveFrame)
	}
	if g.mapOpen || g.help || g.build || g.inv.open || g.cropPicker || g.farmPanel.open {
		g.plantClear = riverPlantClear{}
		g.mouseSleep = riverMouseSleepPress{}
	} else if g.mouseSleep.source != nil && !e.IsFocused() {
		g.mouseSleep = riverMouseSleepPress{}
	}
	if g.mapOpen {
		g.updateRiverMap()
		return nil
	}
	if g.inv.open || g.cropPicker || g.help || g.farmPanel.open {
		g.velocity = world.Vec{}
	}
	if p := g.cropReview; p != nil {
		return g.updateCropReview()
	}
	if g.farmPanel.open {
		g.farmPanelInput()
		return nil
	}
	if g.inv.open && !g.help {
		g.inventoryInput()
		return g.saveFromRiverBag(&saveFrame, g.writeRiverObserved)
	}
	if g.cropPicker {
		g.cropPickerInput()
		return nil
	}
	if g.tryOpenCropPicker(riverCropPickerTap()) {
		return nil
	}
	if riverMapToggleTap() && !g.help && !g.build && g.moving < 0 && g.swing == nil && g.held == 0 {
		g.showRiverMap()
		return nil
	}
	if farmToggleTap() && !g.help && !g.build && g.moving < 0 && g.swing == nil && g.held == 0 {
		g.openFarmPanel(farmShipping, -1)
		return nil
	}
	openBag := inpututil.IsKeyJustPressed(e.KeyI)
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonCenterRight) {
			openBag = true
			break
		}
	}
	if openBag && !g.help && g.moving < 0 && g.swing == nil {
		g.openRiverBag()
		return nil
	}
	if g.check {
		g.advanceRiverFrame()
		return g.probe()
	}
	tap := inpututil.IsKeyJustPressed
	in := riverControls()
	if g.build && tap(e.KeyJ) {
		in.treeMode = true
	}
	mx, my := e.CursorPosition()
	left := e.MouseButtonLeft
	leftPress, leftDown := inpututil.IsMouseButtonJustPressed(left), e.IsMouseButtonPressed(left)
	over, cmd := g.routeMouse(&in, mx, my, leftPress, leftDown, inpututil.IsMouseButtonJustReleased(left))
	if cmd != 0 && cmd != rhRemove {
		g.pathReclaim = riverPathReclaim{}
		g.buildingReturn = riverBuildingReturn{}
	}
	helpTap := tap(e.KeyF1) || cmd == rhHelp
	if g.help || helpTap {
		if cmd == rhGuide || (riverGuideToggleTap() && (!g.build || g.help)) {
			g.toggleRiverGuide()
		}
		g.riverHelpFrame(helpTap, in.cancel)
		g.runRiverMotionHelp(riverMotionFarmHelp, helpTap || in.cancel || saveFrame.handled || manual || closingWindow || cmd == rhGuide || riverGuideToggleTap())
		g.hoveredHUD = g.hitHUD(mx, my)
		return saveFrame.save(g, cmd == rhSave, false, false, g.writeRiverObserved)
	}
	if tap(e.KeyF6) {
		g.toggleRiverTileGrid()
	}
	if tap(e.KeyF8) {
		g.toggleRiverCollision()
	}
	if (tap(e.KeyF) || cmd == rhRod) && !in.act && !in.build && in.number == 0 && in.cycle == 0 {
		g.fishingToggle()
		return nil
	}
	if (g.fishingModeTap() || cmd == rhFishMode) && g.fishing.selected && !in.act && !in.build && in.number == 0 && in.cycle == 0 {
		g.fishingCycleMode()
		return nil
	}
	if cmd == rhSave && g.fishing.selected {
		g.fishingBeforeSave()
		return saveFrame.save(g, true, false, false, g.writeRiverObserved)
	}
	in.fishRaw = fishingRaw(g.mouseWorld && g.hitHUD(mx, my) == 0)
	g.advanceRiverInputFrame(&in)
	if cmd == rhMap && !g.help && !g.build && g.moving < 0 && g.swing == nil && g.held == 0 {
		g.showRiverMap()
		return nil
	}
	if cmd == rhFarm && !g.help && !g.build && g.moving < 0 && g.swing == nil && g.held == 0 {
		g.openFarmPanel(farmShipping, -1)
		return nil
	}
	if cmd == rhInventory && !g.help && g.moving < 0 && g.swing == nil {
		g.openRiverBag()
		return nil
	}
	if g.tryOpenCropPicker(cmd == rhCrop) {
		return nil
	}
	if err := saveFrame.save(g, cmd == rhSave, g.frame%3600 == 0, false, g.writeRiverObserved); err != nil {
		return err
	}
	if cmd == rhGuide || (riverGuideToggleTap() && (!g.build || g.help)) {
		g.toggleRiverGuide()
	}
	g.hoveredHUD = g.hitHUD(mx, my)
	g.routeRiverAim(in, mx, my, over, leftPress, leftDown, tap(e.KeySpace))
	return g.stepRiver(in, mx, my, e.IsKeyPressed(e.KeyShift))
}

// Bind a fresh E/X to the morning visible at input, before the regular
// gameplay tick can reach that dawn. A mouse release already owns the day
// it observed when the button was pressed.
func (g *riverGame) advanceRiverInputFrame(in *riverInput) {
	if in.act && !in.mouseAct {
		in.keyDawn = riverDawnPlan{day: g.s.NextDawnDay(), observed: true}
	}
	g.advanceRiverFrame()
}

// advanceRiverFrame advances presentation/input cadence. Only legacy fixture
// sessions retain the old 120-tick minute. Actual realtime play has already
// reconciled UTC before Update input, including while a menu is open.
func (g *riverGame) advanceRiverFrame() {
	g.frame++
	g.notice--
	if g.gardenCeremonyFlash > 0 {
		g.gardenCeremonyFlash--
	}
	if g.realtimeSession.runner == nil && g.s.Realtime == nil && g.frame%120 == 0 {
		previous := g.s.Economy.LastPaidDay
		g.s.Advance(1)
		g.revalidateRiverBuildingReturnAfterTime()
		g.farmPaymentNotice(previous)
	}
	g.updateRiverAnimalHeadings()
}

// Help consumes the opening and closing frames as other pause screens do.
// A held tool is not yet committed; don't resume that charge after help.
// An impact already scheduled by a released tool resumes on the next
// gameplay frame instead of producing an extra or lost tool action.
func (g *riverGame) riverHelpFrame(toggle, cancel bool) bool {
	if !g.help && !toggle {
		return false
	}
	if toggle || (g.help && cancel) {
		g.motionGate, g.motionCloseGate = riverMotionGate{}, riverMotionGate{}
		g.help = !g.help && !cancel
		if g.help {
			g.miningFeel.settle()
		}
		g.buildingReturn = riverBuildingReturn{}
		g.mouseWorld = false
		g.pressedHUD, g.armedHUD, g.held = 0, 0, 0
		g.plantClear = riverPlantClear{}
		g.mouseSleep = riverMouseSleepPress{}
	}
	g.velocity = world.Vec{}
	return true
}

func (g *riverGame) stepRiver(in riverInput, mx, my int, run bool) error {
	g.settleTreeFX(true)
	defer g.settleTreeFX(true)
	if g.s.InInterior() {
		g.stepInterior(riverInteriorInput{focused: true, build: in.build, act: in.act, cancel: in.cancel, use: in.use, buy: in.buy, move: in.move, remove: in.remove, dx: in.dx, dy: in.dy, run: run})
		return nil
	}
	defer func() {
		if g.held == 0 {
			g.miningReleaseDenied = false
		}
		g.settleMiningModal()
	}()
	if g.s.InTown() {
		g.stepTown(in, run)
		return nil
	}
	padQuick := g.routeRiverPadDpad(&in)
	g.fishingToolSwitch(&in, padQuick)
	if g.fishing.selected && in.cancel {
		g.fishingStep(in, int64(g.frame))
		return nil
	}
	if in.cancel || in.build || padQuick || in.use || g.swing != nil || in.act && !in.mouseAct {
		g.mouseSleep = riverMouseSleepPress{}
		in.mouseSleep = riverMouseSleepPress{}
	}
	if in.cancel || in.build || in.cycle != 0 || in.number > 0 || in.buy || in.craft || in.move || in.remove {
		g.disarmRiverMouseAcquire()
	}
	if in.cancel || in.build || in.cycle != 0 || in.number != 0 || in.move || in.buy || in.craft || in.dx != 0 || in.dy != 0 || in.use && !in.remove {
		g.pathReclaim = riverPathReclaim{}
		g.buildingReturn = riverBuildingReturn{}
	}
	if in.act || in.upgrade {
		g.buildingReturn = riverBuildingReturn{}
	}
	g.clearRiverBuildingReturnOutsideMode()
	if in.cancel || in.build || in.cycle != 0 || (in.number > 0 && in.number != int(r.Clear)+1) {
		g.plantClear = riverPlantClear{}
	}
	if in.cancel || in.build || in.cycle != 0 || in.number > 0 {
		g.armedHUD = 0
	}
	if !g.follow.ready || g.follow.last != g.s.Player {
		g.follow.reset(g.s.Player)
		g.velocity = world.Vec{}
	}
	g.advanceEffects()
	g.treeFX.advance(g.s)
	g.updateHiveBeeState()
	g.miningFeel.advance(g.s)
	g.s.StepWoodDrops()
	if a := g.swing; a != nil && (a.mining.farm != nil || a.upgrade.farm != nil) && a.tick < poseTicks &&
		(in.build || in.cycle != 0 || in.number != 0 || padQuick) {
		// Carry the selection through to the normal hotbar handler, including
		// bare-hand toggles. Never convert a simultaneous use into a new hit.
		g.swing = nil
		in.use, in.down, in.act = false, false, false
	}
	if a := g.swing; a != nil {
		a.tick++
		impact := poseTicks
		switch a.action {
		case actors.Water, actors.Harvest:
			impact = 2 * poseTicks
		case actors.Sow:
			impact = seedLanding
		}
		if in.cancel && a.tick <= impact {
			g.swing = nil
			g.follow.advance(g.s.Player)
			return nil
		}
		if a.tick == impact {
			if a.mining.farm != nil {
				g.strikeRiverMining(a.mining)
			} else if a.upgrade.farm != nil {
				g.impactRiverUpgrade(a.upgrade)
			} else if a.uproot.farm == nil {
				g.applyTool(a.level)
			} else if a.uproot.ready(g) {
				g.applyTool(a.level)
				g.say("Đã nhổ cây. Giữ luống và độ ẩm. Chọn Gieo hạt (2) để trồng lại.")
			} else if a.uproot.samePlant(g) {
				g.say(g.riverToolFailure(a.level))
			} else {
				g.say("Cây đã thay đổi. Nhắm lại trước khi dọn.")
			}
		}
		if a.tick < 6*poseTicks {
			g.follow.advance(g.s.Player)
			return nil
		}
		g.swing = nil
	}
	if in.cancel {
		if g.hiveBuild.ticket != nil || g.hiveBuild.moving.ID != 0 {
			g.cancelHiveBuild()
			g.say("Đã hủy")
			return nil
		}
		g.cancelHiveBuild()
		if g.forestryBuild.active && (g.forestryBuild.ticket != nil || g.forestryBuild.moving.ID != 0) {
			g.clearForestryTicket()
			g.forestryBuild.moving = r.TreeView{}
			g.say("Đã hủy")
			return nil
		}
		g.resetForestryBuild()
		if g.penInspectOn && !g.build {
			g.penInspectOn = false
			return nil
		}
		g.penBuild.armed = false
		g.velocity = world.Vec{}
		g.follow.advance(g.s.Player)
		g.animateStep(g.s.Player)
		switch {
		case g.held > 0:
			g.held = 0
		case g.moving >= 0:
			g.moving = -1
		default:
			if g.build && g.quickActive != 0 {
				g.emptyRiverHand()
			}
			g.build = false
		}
		g.say("Đã hủy")
		return nil
	}
	g.stowUnavailableRiverHand()
	if g.held == 0 && g.moving < 0 && in.number >= 1 && in.number <= 5+r.QuickSlotCount {
		if padQuick {
			// Preview the facing tile, not the stale cursor from before switching to a controller.
			g.pointer, g.inspectMouse = false, false
			g.aim = r.Locate(g.s.Player).Add(g.dir.Row, g.dir.Col)
		}
		g.cancelHiveBuild()
		g.resetForestryBuild()
		g.selectRiverHotbar(in.number)
		// A selection edge must not double as a world action.
		return nil
	}
	if in.build && g.held == 0 && g.moving < 0 {
		g.cancelHiveBuild()
		g.resetForestryBuild()
		build := !g.build
		if g.quickActive != 0 {
			g.emptyRiverHand()
		}
		g.build = build
		if !build {
			in.use, in.buy, in.move, in.remove, in.craft = false, false, false, false, false
		}
		g.penBuild = riverPenBuildUI{}
		g.notice = 0
	}
	if g.held == 0 && g.moving < 0 && in.cycle != 0 {
		g.cancelHiveBuild()
		if g.build {
			g.quickActive = 0
			idx := slices.Index(r.Buildable, g.kind)
			n := len(r.Buildable)
			if g.forestryBuild.active {
				idx = n + g.forestryBuild.row
			}
			total := n + len(r.TreeCatalog())
			idx = ((idx+in.cycle)%total + total) % total
			if idx >= n {
				g.selectForestryRow(idx - n)
			} else {
				g.resetForestryBuild()
				g.kind = r.Buildable[idx]
			}
			in.use, in.buy, in.move, in.remove, in.craft = false, false, false, false, false
		} else {
			n := len(r.Tools)
			i := int(g.tool)
			if g.tool == riverBareHand && in.cycle < 0 {
				i = 0 // From a bare hand, cycle backward to the last tool.
			}
			slot := ((i+in.cycle)%n+n)%n + 1
			g.selectRiverHotbar(slot)
		}
	}
	if in.upgrade && g.held == 0 {
		g.say(g.s.Upgrade())
	}
	before := g.s.Player
	if in.dx != 0 || in.dy != 0 {
		g.dir = riverDirection(in.dx, in.dy)
	}
	// Commit a stationary action on the tile the player aimed at, without coasting.
	if in.dx == 0 && in.dy == 0 && (in.use || in.act || in.move || in.remove) {
		g.velocity = world.Vec{}
	}
	g.detourSeen = true
	var sidestep bool
	g.velocity, sidestep = g.s.MoveWithDetour(g.velocity, world.Vec{X: in.dx, Y: in.dy}, run, g.held > 0,
		!g.build && g.moving < 0 && !g.fishing.selected && !in.use && !in.down && !in.act && !in.move && !in.remove, &g.detour)
	if sidestep {
		g.dir = riverDirection(g.s.Player.X-before.X, g.s.Player.Y-before.Y)
	}
	g.follow.advance(g.s.Player)
	g.animateStep(before)
	p := r.Locate(g.s.Player)
	g.aim = p.Add(g.dir.Row, g.dir.Col)
	subR, subC := 0, 0
	if g.pointer {
		v := g.cameraPixels().worldAt(mx, my)
		if world.Dist2(v, g.s.Player) <= 64*64 {
			g.aim = r.Locate(v)
			g.dir = riverDirection(v.X-g.s.Player.X, v.Y-g.s.Player.Y)
			subR, subC = int(v.Y)%16/4, int(v.X)%16/4
		} else {
			g.aim = r.At(-10, -10)
		}
	}
	if !g.plantClearMatches() {
		g.plantClear = riverPlantClear{}
	}
	if g.mouseSleep.source != nil && (g.mouseSleep.aim != g.aim || !g.mouseSleep.sameTarget(g.riverMouseSleepAt(g.aim))) {
		g.mouseSleep = riverMouseSleepPress{}
	}
	if g.fishingStep(in, int64(g.frame)) {
		return nil
	}
	if g.build {
		if in.treeMode && g.moving < 0 {
			g.cancelHiveBuild()
			if g.forestryBuild.active {
				g.resetForestryBuild()
			} else {
				g.selectForestryRow(0)
			}
			in.use, in.act, in.move, in.remove, in.buy, in.craft = false, false, false, false, false, false
		}
		if !g.forestryBuild.active && in.act && g.kind.Pen() && g.moving < 0 {
			g.penBuild.custom = !g.penBuild.custom
			g.penBuild.valid = false
			g.penBuild.armed = false
			in.use, in.remove, in.buy, in.craft = false, false, false, false
		}
		g.construction(in, subR, subC)
		g.stowUnavailableRiverHand()
		return nil
	}
	if g.held == 0 && (in.act || g.pointer && in.use) {
		if i := g.aimedHive(); i >= 0 {
			if !g.openHivePanel(i) {
				g.say("Đến gần đúng cửa tổ ong")
			}
			return nil
		}
	}
	if g.held == 0 && in.act && g.s.NearTravel() && (g.aim == r.FarmTownGate() || !g.pointer) {
		if !g.travelTown() {
			g.say("Lối sang phố đang bị chắn.")
		}
		return nil
	}
	if g.held == 0 && (in.act || (g.pointer && in.use)) {
		if idx, near := g.farmBinAt(g.aim); idx >= 0 {
			if near {
				g.openFarmPanel(farmShipping, idx)
			} else {
				g.say("Đến gần giỏ giao hàng cạnh cửa nhà")
			}
			return nil
		}
	}
	if in.act && g.held == 0 {
		if !in.mouseAct && g.s.NearInteriorEntrance() && (g.interiorArtReady || g.interiorArtError != nil) {
			if !g.enterRiverInterior() {
				if g.interiorArtError != nil {
					g.say("Không thể vào nhà: thiếu asset nội thất đã kiểm chứng.")
				} else {
					g.say("Không thể vào nhà; hãy kiểm tra lối cửa.")
				}
			}
			return nil
		}
		if g.s.CanRefillAt(g.aim) {
			g.say(g.s.Interact(g.aim))
			return nil
		}
		if g.aimedRiverVisitor() {
			g.say("Khách: " + g.riverVisitorTip())
			return nil
		}
		if i := g.s.Nearby(g.aim); i >= 0 && g.s.Objects[i].Kind == r.Shed {
			if _, ok := g.s.InventoryShedRef(i); !ok {
				g.say("Không thể mở kho • Không xác định được kho này")
			} else if !g.openWarehousePanel(i) {
				g.say("Đến gần đúng cửa kho để mở kho chung.")
			}
			return nil
		}
		if i := g.s.Nearby(g.aim); i >= 0 {
			o := g.s.Objects[i]
			switch o.Kind {
			case r.House:

				if !riverSleepAim(o, g.aim) {
					g.say(riverSleepHint)
					return nil
				}
				wake := in.keyDawn
				if in.mouseAct {
					if !in.mouseSleep.sameTarget(riverMouseSleepPress{source: g.s, house: o.Foot, aim: g.aim}) {
						g.say(riverSleepRetry)
						return nil
					}
					wake = riverDawnPlan{day: in.mouseSleep.dawn, observed: true}
				}
				if !g.riverRealClockActive() && wake.observed && wake.day != g.s.NextDawnDay() {
					g.riverSleepDawnReached(wake.day)
					return nil
				}
			case r.Barn, r.Coop:
				g.openFarmPanel(farmPen, i)
				return nil
			case r.Hive:
				if !g.openHivePanel(i) {
					g.say("Đến gần đúng cửa tổ ong")
				}
				return nil
			case r.Silo:
				if !g.openSiloPanel(i) {
					g.say("Đến gần điểm phục vụ của silo.")
				}
				return nil
			case r.Stall:
				g.openFarmPanel(farmShipping, i)
				return nil
			case r.Glass:
				g.openFarmPanel(farmShop, i)
				return nil
			case r.Mill, r.Windmill:
				g.openFarmPanel(farmWorkshop, i)
				return nil
			}
		}
		previous := g.s.Economy.LastPaidDay
		g.say(g.s.Interact(g.aim))
		g.farmPaymentNotice(previous)
		return nil
	}
	if in.use && g.held == 0 && g.tool != riverBareHand {
		g.miningReleaseDenied = false
		g.held = 1
	}
	if g.held > 0 {
		if in.down {
			g.held++
		} else {
			level := g.charge()
			g.held = 0
			var uproot riverAnnualUproot
			if g.tool == r.Clear {
				if g.queueRiverMining() {
					return nil
				}
				var warned bool
				warned, uproot = g.askRiverPlantClear()
				if warned {
					g.velocity = world.Vec{}
					return nil
				}
			}
			if a, ok := g.toolAction(); ok {
				for _, target := range g.toolTargets(level) {
					if target.Status == r.Ready {
						g.velocity = world.Vec{}
						g.swing = &toolSwing{action: a, level: level, crop: g.s.Fields[target.ID()].Crop, uproot: uproot, upgrade: g.lockRiverUpgradeSwing(a)}
						g.animateStep(g.s.Player)
						g.notice = 0
						return nil
					}
				}
			}
			g.applyTool(level)
		}
	}
	return nil
}
func (g *riverGame) applyTool(level int) {
	if g.tool == riverBareHand {
		return
	}
	start := len(g.effects)
	before := g.treeImpactSnapshot()
	g.captureEffects(level)
	result := g.useRiverTool(level)
	if result == 0 {
		g.effects = g.effects[:start]
		g.say(g.riverToolFailure(level))
	} else {
		g.finishTreeImpact(before, start, result)
		g.notice = 0
	}
}
func (g *riverGame) toolAction() (actors.Action, bool) {
	switch g.tool {
	case r.Sow:
		return actors.Sow, true
	case r.Reap:
		return actors.Harvest, true
	case r.Hoe:
		return actors.Till, true
	case r.Pour:
		return actors.Water, true
	case r.Clear:
		if i := g.s.Index(g.aim); i >= 0 {
			o := g.s.Objects[i]
			switch {
			case o.Kind == r.Rock:
				return actors.Mine, true
			case o.IsTree():
				return actors.Chop, true
			}
		}
		return actors.Till, true
	}
	return 0, false
}
func riverDirection(x, y float64) r.Cell {
	if math.Abs(x) > math.Abs(y) {
		if x < 0 {
			return r.At(0, -1)
		}
		return r.At(0, 1)
	}
	if y < 0 {
		return r.At(-1, 0)
	}
	return r.At(1, 0)
}
func (g *riverGame) construction(in riverInput, sr, sc int) {
	if g.hiveConstruction(in) {
		return
	}
	if g.forestryConstruction(in) {
		return
	}
	// Mouse players must travel to the Thu hồi button before deliberately
	// choosing the exact same tile again. Hover alone is not a new command.
	if g.pathReclaim.until <= g.frame {
		g.pathReclaim = riverPathReclaim{}
	}
	g.clearRiverBuildingReturnOutsideMode()
	s := g.s
	i := s.Index(g.aim)
	if g.moving < 0 {
		if in.remove {
			k, ok := g.previewPenBuild(r.Object{Kind: g.kind, Foot: g.aim}, true)
			if !g.penBuildConfirm(k, ok) {
				return
			}
			g.reclaimRiverBuild()
			g.penBuild.valid = false
			in.use = false // Never place (or spend) in the same frame as a reclaim.
		} else if in.buy || in.craft {
			g.say(s.Acquire(g.kind, in.craft))
			in.use = false // A purchase only changes stock; fresh input places it.
		} else if in.move {
			in.use = false
			if i >= 0 && s.Objects[i].Kind != r.Path && !s.Objects[i].Kind.Natural() {
				g.moving = i
				g.say("Đến vị trí mới • Space đặt • Esc hủy")
			}
		}
	}
	k := g.kind
	if g.moving >= 0 {
		k = s.Objects[g.moving].Kind
	}
	o := r.Object{Kind: k, Foot: g.aim}
	if g.moving >= 0 {
		o.Pen = s.Objects[g.moving].Pen
	}
	if g.moving < 0 && k.Pen() && g.penBuild.custom {
		if proposal, ok := s.NewCustomPenObject(k, g.aim); ok {
			o = proposal
		} else {
			// Never fall back to a different building mode after the user selected custom.
			g.preview = r.Object{Kind: k, Foot: r.At(-1, -1)}
			g.problem = "Không thể tạo sân tự do · Hết mã chuồng"
			g.penBuild.valid, g.penBuild.armed = false, false
			if in.use {
				g.say(g.problem)
			}
			return
		}
	}
	if k.Decor() {
		o.SubRow = sr
		o.SubCol = sc
	}
	g.preview = o
	key, preview := g.previewPenBuild(o, g.armedHUD == rhRemove)
	if in.use && !g.penBuildConfirm(key, preview) {
		g.problem = ""
		return
	}
	// Trial placement shares the authoritative geometry; the actual commit
	// always revalidates instead of trusting the cached hover.
	if preview && !in.use && g.armedHUD != rhRemove {
		g.problem = g.penBuild.change.Reason
	} else {
		g.problem = s.Place(o, g.moving, in.use)
	}
	if in.use {
		g.penBuild.valid = false
	}
	if in.use {
		if g.problem == "" {
			g.route = s.VisitorRoute()
			g.moving = -1
			g.say("Đã đặt " + r.Catalog[k].Name)
		} else {
			g.say(g.problem)
		}
	}
}

// Native smoke uses only a fresh temporary save and never exports artwork.
func (g *riverGame) probe() error {
	if !g.drawn {
		g.frame--
		return nil
	}
	g.drawn = false
	switch g.frame {
	case 1:
		if !g.quickLinks().Assign(g.s, 0, r.QuickConstruction(r.Fence)) {
			return fmt.Errorf("river check: could not assign quick slot")
		}
		g.build = true
		g.kind = r.Barn
		g.s.Stock[r.Barn] = 1
		g.aim = r.At(53, 92)
		g.construction(riverInput{}, 0, 0)
	case 2:
		g.kind = r.Fence
		g.build = true
		g.aim = r.At(55, 92)
		g.construction(riverInput{use: true}, 0, 0)
		if g.problem != "" {
			return fmt.Errorf("placement: %s", g.problem)
		}
	case 4:
		g.build = false
		g.s.Player = r.At(58, 94).Center()
		g.aim = r.At(59, 94)
		g.tool = r.Pour
		g.held = 12
	case 6:
		g.held = 0
		if g.s.Use(g.tool, g.aim, g.dir, 0) != 1 {
			return fmt.Errorf("watering")
		}
		g.s.Phase = 3
		g.s.Remaining = 45
	case 8:
		g.s.Player = r.At(56, 170).Center()
	case 9:
		g.s.Player = r.At(95, 145).Center()
		g.aim = r.At(56, 171)
	case 10:
		g.s.Player = r.At(56, 170).Center()
		g.help = true
	case 11:
		g.help = false
		g.s.Player = r.At(56, 170).Center()
	case 36:
		if !g.walk || math.Abs(g.s.Player.X-r.At(56, 170).Center().X-38.5) > 1e-6 {
			return fmt.Errorf("walking across bridge")
		}
		if err := g.writeRiverObserved(g.path, g.s); err != nil {
			return err
		}
		loaded, err := save.OpenRiver(g.path)
		if err != nil {
			return err
		}
		if loaded.Can != 19 || loaded.Index(r.At(55, 92)) < 0 || loaded.Hotbar[0] != r.QuickConstruction(r.Fence) {
			return fmt.Errorf("river save mismatch")
		}
		fmt.Println("PASS: River native draw, fence, watering, rain, bridge walk, help, save/reopen with quick slots")
		return e.Termination
	default:
		if g.frame >= 12 {
			return g.stepRiver(riverInput{dx: 1}, 0, 0, false)
		}
	}
	return nil
}

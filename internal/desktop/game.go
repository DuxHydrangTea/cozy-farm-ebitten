// Package desktop presents the Go farm simulation; it never locates Odin saves.
package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/bag"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/fieldart"
	"cozyfarm.local/golang/internal/itemart"
	"cozyfarm.local/golang/internal/meadow"
	"cozyfarm.local/golang/internal/penart"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/structureart"
	"cozyfarm.local/golang/internal/terrainart"
	"cozyfarm.local/golang/internal/townart"
	"cozyfarm.local/golang/internal/treeart"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

type Options struct {
	ProfileID                   string
	ListFarms                   func() ([]save.FarmProfile, error)
	SelectFarm                  func(id string, create bool, current farm.State) (farm.State, error)
	StartPractice               bool
	SavePhoto                   func(day, area int, composed bool, frame image.Image) (string, error)
	InitialPrefs                *save.Preferences
	SavePrefs                   func(save.Preferences) error
	PrefsProtected, StartHealth bool
	InspectHealth               func() (save.BackupReview, error)
	RestoreBackup               func(save.BackupReview) (farm.State, string, error)
	Demo, Vietnamese, Smoke     bool
	Initial                     *farm.State
	Save                        func(farm.State) error
	Load                        func() (farm.State, error)
	CapturePath                 string
	RequireLocalWorld           bool
	RequireLocalTerrain         bool
	RequireLocalArt             bool
	Assets                      string
	SmokeScene                  string
	Width, Height               int
}
type panel byte

const (
	playing panel = iota
	paused
	sleep
	help
	restore
	merchant
	neighbor
	chest
	care
	pairBench
	courier
	planning
	bagPanel
	preferences
	healthPanel
	rehomePanel
	navPanel
	studioPanel
	artisanPanel
	plazaPanel
	insightPanel
	practicePanel
	journalPanel
	focusPanel
	profilePanel
)

type LandscapeDrawStats struct{ MeadowStamps, RoadPasses, CultivatedPasses, TexturedPens, Basins, VisibleJets int }
type Game struct {
	bed                                               restView
	landscape                                         LandscapeDrawStats
	roadArt                                           groundM11Art
	meadow                                            *meadow.Art
	fieldArt                                          *fieldart.Art
	fieldEmpty                                        *ebiten.Image
	fieldEmptyTried                                   bool
	profile                                           profileView
	focus                                             focusPane
	reader                                            referenceView
	journal                                           journalView
	practice                                          practiceView
	plaza                                             plazaView
	insight                                           counterInsight
	air                                               ambientVisuals
	ground                                            *ebiten.Image
	visualAge                                         float64
	favor                                             favorsView
	photo                                             studioPane
	artisan                                           artisanView
	worldDrawMask                                     uint32
	pens                                              *penart.Art
	treeImages                                        *treeart.Art
	itemImages                                        *itemart.Art
	navView                                           navView
	townObjects                                       *townart.Art
	terrainRoles                                      terrainart.Report
	terrain                                           *terrainart.Art
	plantTile                                         *ebiten.Image
	plantTileChecked                                  bool
	prefsUI                                           prefsView
	pauseUI                                           pauseView
	health                                            healthView
	rehome                                            rehomeView
	reduced, highContrast, diagnostics, helpFromPause bool
	opt                                               Options
	questsView                                        questView
	planning                                          plannerView
	bag                                               bagView
	commerce                                          commerceView
	livestock                                         *animalart.Art
	plants                                            *cropart.Art
	buildings                                         *structureart.Art
	activities                                        activityView
	sprites                                           *actors.Sprites
	playerArtDrawn                                    bool
	market                                            shopView
	neighborIndex                                     int
	lastNPC                                           [2]world.Vec
	lastNPCValid                                      bool
	dockPressTarget                                   farm.Target
	dockPressAction                                   int
	dockX, dockY                                      int
	pressedButton                                     int
	state                                             farm.State
	camera                                            world.Camera
	surfaceW, surfaceH                                int
	w, h, ticks                                       int
	menu                                              panel
	safeChoice                                        bool
	notice                                            string
	ttl                                               int
	overview, activePad, vi                           bool
	padIDs                                            []ebiten.GamepadID
	requireNeutral                                    bool
	font                                              *text.GoTextFaceSource
	stage, bg                                         *ebiten.Image
	bgArea                                            int
	smokeReady                                        bool
	smokeW, smokeH, smokeSurfaceW, smokeSurfaceH      int
	captureDone                                       bool
	err                                               error
}

func Run(o Options) error {
	s := farm.New()
	if !o.Demo && !o.Smoke && o.Initial != nil {
		s = *o.Initial
	}
	if o.Smoke {
		o.Demo = true
	}
	if o.StartHealth || o.Demo {
		o.ListFarms = nil
		o.SelectFarm = nil
		o.SavePhoto = nil
	}
	if o.StartHealth {
		o.Save = nil
		o.Load = nil
	}
	if o.Demo {
		o.ProfileID = ""
		o.InitialPrefs = nil
		o.SavePrefs = nil
		o.InspectHealth = nil
		o.RestoreBackup = nil
		o.Save = nil
		o.Load = nil
	}
	fbytes := goregular.TTF
	// Prefer the system UI font when available for complete Vietnamese coverage.
	if dir := os.Getenv("WINDIR"); dir != "" {
		if data, e := os.ReadFile(filepath.Join(dir, "Fonts", "segoeui.ttf")); e == nil {
			fbytes = data
		}
	}
	face, e := text.NewGoTextFaceSource(bytes.NewReader(fbytes))
	if e != nil {
		return e
	}
	g := &Game{opt: o, state: s, w: 960, h: 600, vi: o.Vietnamese, font: face, bgArea: -1, requireNeutral: true}
	g.initializePrefs()
	if o.StartPractice && o.Demo && !o.StartHealth && !o.Smoke {
		_, _ = g.practicePreStep(input{slot: -1, openPractice: true})
	}
	if o.StartHealth {
		g.healthOpen()
	}
	if o.RequireLocalWorld && (!o.Smoke || o.Assets == "" || o.CapturePath != "" || (o.SmokeScene != "town-art" && o.SmokeScene != "pens")) {
		return fmt.Errorf("local world check requires no-capture Town or Farm smoke")
	}
	if o.RequireLocalTerrain {
		if !o.Smoke || o.CapturePath != "" || o.Assets == "" || o.SmokeScene != "terrain" {
			return fmt.Errorf("local terrain check requires the no-capture terrain smoke scene")
		}
		r := terrainart.Inspect(o.Assets)
		if r.Grass != 4 || r.Paths != 1 || r.Soils != 2 || r.Fences != 1 {
			return fmt.Errorf("expected terrain collections 4/1/2/1, got %d/%d/%d/%d", r.Grass, r.Paths, r.Soils, r.Fences)
		}
	}
	if o.RequireLocalArt && (!o.Smoke || o.CapturePath != "" || o.Assets == "") {
		return fmt.Errorf("local art check needs private art, smoke and no capture")
	}
	var report actors.Report
	g.sprites, report = actors.Load(o.Assets)
	if o.RequireLocalArt && (report.PlayerLayers != 6 || report.NPCs != 7) {
		g.sprites.Close()
		return fmt.Errorf("expected six player layers and seven NPCs; loaded %d and %d", report.PlayerLayers, report.NPCs)
	}
	defer g.sprites.Close()
	g.plants, _ = cropart.Load(o.Assets)
	defer g.plants.Close()
	g.livestock, _ = animalart.Load(o.Assets)
	defer g.livestock.Close()
	g.buildings, _ = structureart.Load(o.Assets)
	defer g.buildings.Close()
	g.townObjects, _ = townart.Load(o.Assets)
	defer g.townObjects.Close()
	g.pens, _ = penart.Load(o.Assets)
	defer g.pens.Close()
	g.treeImages, _ = treeart.Load(o.Assets)
	defer g.treeImages.Close()
	g.itemImages, _ = itemart.Load(o.Assets)
	defer g.itemImages.Close()
	g.roadArt = loadGroundM11(o.Assets)
	defer g.roadArt.close()
	g.meadow = meadow.Load(o.Assets)
	defer g.meadow.Close()
	g.fieldArt = fieldart.Load(o.Assets)
	defer g.fieldArt.Close()
	g.terrain = terrainart.Load(o.Assets)
	defer g.terrain.Close()
	g.air = loadAmbient(o.Assets)
	defer g.air.close()
	defer func() {
		if g.ground != nil {
			g.ground.Deallocate()
		}
		if g.bg != nil {
			g.bg.Deallocate()
		}
		if g.photo.frame != nil {
			g.photo.frame.Deallocate()
		}
		if g.fieldEmpty != nil {
			g.fieldEmpty.Deallocate()
		}
		if g.plantTile != nil {
			g.plantTile.Deallocate()
		}
	}()
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	ebiten.SetWindowTitle("Cozy Farm Golang")
	ww, wh := 960, 600
	if o.Smoke && o.Width >= 840 && o.Width <= 1920 && o.Height >= 480 && o.Height <= 1080 {
		ww, wh = o.Width, o.Height
	}
	ebiten.SetWindowSize(ww, wh)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetTPS(60)
	ebiten.SetRunnableOnUnfocused(true)
	if o.Smoke {
		ebiten.SetWindowPosition(-18000, -18000)
	}
	return ebiten.RunGameWithOptions(g, &ebiten.RunGameOptions{InitUnfocused: o.Smoke, SkipTaskbar: o.Smoke})
}
func (g *Game) Layout(w, h int) (int, int) {
	lw := 960
	if w > 0 && h > 0 {
		lw = int(math.Round(600 * float64(w) / float64(h)))
		if lw < 840 {
			lw = 840
		}
		if lw > 1440 {
			lw = 1440
		}
	}
	if lw != g.w || (g.surfaceW > 0 && (g.surfaceW != w || g.surfaceH != h)) {
		g.studioCancel()
		g.requireNeutral = true
		g.pressedButton = 0
		g.market.painted = false
		g.activityClear()
		g.questClear()
		g.favorClear()
		g.commerceClear()
		g.planClear()
		g.navCancelPointer()
		g.plazaCancelPointer()
		g.focusClear()
		g.profileClear()
		g.restClear()
		g.referenceClear()
		g.tradeVariantClear()
		g.journalClear()
		g.practiceClear()
		g.bagClear()
		g.healthClear()
		g.rehomeClear()
		g.pauseClear()
		g.pantryClear()
	}
	g.surfaceW, g.surfaceH = w, h
	g.w, g.h = lw, 600
	return lw, 600
}
func (g *Game) fit(cut bool, px, py float64) world.Camera {
	curr := world.Vec{X: g.state.Player.X, Y: g.state.Player.Y}
	return world.FitCamera(g.camera.Target, world.Vec{X: px, Y: py}, curr, 1.0/60, float64(g.w), float64(g.h), float64(g.w), float64(g.h), g.overview, cut)
}
func (g *Game) tr(en, vi string) string {
	if g.vi {
		return vi
	}
	return en
}
func (g *Game) note(msg string) {
	if msg != "" {
		g.notice = g.localized(msg)
		g.ttl = 220
	}
}
func just(k ebiten.Key) bool { return inpututil.IsKeyJustPressed(k) }
func held(k ebiten.Key) bool { return ebiten.IsKeyPressed(k) }
func (g *Game) save() {
	if g.opt.Save == nil {
		g.note(g.tr("Demo never writes progress.", "Demo không ghi tiến trình."))
		return
	}
	if e := g.opt.Save(g.state); e != nil {
		g.note(fmt.Sprintf("%s: %v", g.tr("Save failed", "Lưu thất bại"), e))
		return
	}
	g.note(g.tr("Saved to your separate Go profile.", "Đã lưu vào hồ sơ Go riêng."))
}
func (g *Game) enter(p panel) { g.menu = p; g.safeChoice = true; g.pressedButton = 0 }
func (g *Game) action(kind string, index int, point bool, bulk bool) {
	switch kind {
	case "gate":
		a, p := world.Destination(world.Area(g.state.Area))
		g.state.Area = int(a)
		g.state.Player = p
		g.lastNPCValid = false
		g.camera = g.fit(true, p.X, p.Y)
		if a == world.Town {
			g.note(g.tr("Visit Shop Town", "Đến phố chợ"))
		} else {
			g.note(g.tr("Return to the farm", "Trở về nông trại"))
		}
		return
	case "pen":
		g.note(g.state.WorkPen(index, g.state.SelectedItem(), bulk))
		return
	case "festival":
		g.openFestival(playing)
		return
	case "stall", "processor", "npc":
		g.openTown(kind, index)
		return
	case "bed":
		g.restStart(point)
		return
	case "plot":
		if point {
			p := g.state.PlotPos(index)
			if math.Hypot(p.X-g.state.Player.X, p.Y-g.state.Player.Y) > 24 {
				g.note(g.tr("Stand closer to that plot.", "Hãy đứng gần ô đất hơn."))
				return
			}
		}
		g.note(g.state.FieldWork(index, g.state.SelectedItem(), bulk))
		return
	}
	g.note(g.tr("Move closer to an object.", "Hãy đến gần mục tiêu."))
}

// Pointer selection and avatar reach are separate source checks. A clicked target
// must never silently become a different, nearer keyboard target.
func (g *Game) farmPointerInReach(t farm.Target) bool {
	var p world.Vec
	var r float64
	switch t.Kind {
	case "gate":
		p, r = world.GateFarm, 105
	case "bed":
		p, r = world.BedPos, 100
	case "processor":
		p, r = world.ProcessPos, 100
	case "pen":
		if t.Index < farm.Chicken || t.Index > farm.Bee {
			return false
		}
		p, r = world.PenPos(t.Index), 108
	case "plot":
		p, r = g.state.PlotPos(t.Index), world.PlotClickReach
	default:
		return false
	}
	return world.Dist2(p, g.state.Player) <= r*r
}

type input struct {
	parcelMix                                                                        bool
	openProfile                                                                      bool
	profileText                                                                      string
	focus                                                                            focusKeys
	readUI                                                                           referenceKeys
	marketSpare, marketFilter, marketBuyback, transplant                             bool
	insightLot                                                                       bool
	openJournal, journalSummary, journalFilter, journalNeighbor, openPractice        bool
	townUI                                                                           plazaKeys
	openInsight                                                                      bool
	trackFavor, openStories                                                          bool
	readChord                                                                        bool
	errand                                                                           errandKeys
	studio                                                                           studioKeys
	openPantry, openCompost, compostScraps                                           bool
	openMap, openChores, navLine, navVisit, navHome, navMarkClear, chCycle, navField bool
	openPrefs, openHealth, openRehome, toggleMotion, toggleDiagnostics               bool
	openCalendar, openPrep, openBag, find, erase, planPrev, planNext                 bool
	clearFind, bagHome, bagEnd, bagPagePrev, bagPageNext, bagLeft, bagRight          bool
	query                                                                            []rune
	commerceShortcut                                                                 bool
	mx, my                                                                           int
	openChest, openCare, collect, filter, sourceToggle                               bool
	up, down, batchEdge, release                                                     bool
	click, mouseHold, ok, back, nav, confirm, interact, padHeld, bulk, run, slow     bool
	dx, dy                                                                           float64
	slot, roll                                                                       int
	z, lang, guide, pause, save, load                                                bool
}

// Original read_panel_world_pad consumes ambiguous LT directions without opening
// a panel or leaking a movement/action. Right alone is not a reading shortcut.
func readingPanelDirection(up, down, left, right bool) (bool, panel) {
	if !up && !down && !left {
		return false, playing
	}
	n := 0
	for _, v := range []bool{up, down, left, right} {
		if v {
			n++
		}
	}
	if n != 1 {
		return true, playing
	}
	if up {
		return true, planning
	}
	if down {
		return true, artisanPanel
	}
	return true, profilePanel
}
func (g *Game) poll() input {
	i := input{slot: -1}
	i.townUI = plazaKeyboard()
	i.focus = focusKeys{open: just(ebiten.KeyTab), tab: just(ebiten.KeyTab), reverse: held(ebiten.KeyShift), prev: just(ebiten.KeyArrowLeft), next: just(ebiten.KeyArrowRight)}
	i.readUI = referenceKeyboard()
	i.marketSpare = just(ebiten.KeyR)
	i.marketFilter = just(ebiten.KeyF)
	i.marketBuyback = just(ebiten.KeyBackspace)
	i.transplant = just(ebiten.KeyG)
	i.parcelMix = just(ebiten.KeyT)
	i.openJournal, i.journalSummary, i.journalFilter, i.journalNeighbor = just(ebiten.KeyL), just(ebiten.KeyT), just(ebiten.KeyTab), just(ebiten.KeyR)
	i.openPractice = just(ebiten.KeyP)
	i.openInsight = just(ebiten.KeyTab)
	i.insightLot = just(ebiten.KeyQ)
	i.errand = g.errandKeyboard()
	i.studio = studioKeyboard()
	i.trackFavor, i.openStories = just(ebiten.KeyP), just(ebiten.KeyH)
	i.openPantry, i.openCompost, i.compostScraps = just(ebiten.KeyJ), just(ebiten.KeyK), just(ebiten.KeyR)
	i.mx, i.my = ebiten.CursorPosition()
	i.click = inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	i.mouseHold = ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	i.release = inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft)
	i.openChest = just(ebiten.KeyB)
	i.openCare = just(ebiten.KeyY)
	i.bagLeft = just(ebiten.KeyArrowLeft)
	i.bagRight = just(ebiten.KeyArrowRight)
	i.bagPagePrev = just(ebiten.KeyPageUp)
	i.bagPageNext = just(ebiten.KeyPageDown)
	i.openMap = just(ebiten.KeyM)
	i.openChores = just(ebiten.KeyH)
	i.navLine = just(ebiten.KeyN)
	i.navHome = just(ebiten.KeyHome)
	i.navVisit = i.navHome && held(ebiten.KeyShift)
	i.navMarkClear = just(ebiten.KeyDelete) || just(ebiten.KeyC)
	i.chCycle = just(ebiten.KeyTab)
	i.navField = just(ebiten.KeySpace)
	i.openBag = just(ebiten.KeyI)
	i.openCalendar = just(ebiten.KeyC)
	i.find = just(ebiten.KeySlash) || just(ebiten.KeyF)
	i.erase = just(ebiten.KeyBackspace)
	i.clearFind = i.erase && held(ebiten.KeyControl)
	i.bagHome = just(ebiten.KeyHome)
	i.bagEnd = just(ebiten.KeyEnd)
	i.planPrev = just(ebiten.KeyArrowLeft) || just(ebiten.KeyPageUp)
	i.planNext = just(ebiten.KeyArrowRight) || just(ebiten.KeyPageDown)
	if g.menu == bagPanel {
		i.query = ebiten.AppendInputChars(nil)
	}
	i.commerceShortcut = just(ebiten.KeyP)
	i.openPrep = i.commerceShortcut
	i.collect = just(ebiten.KeyG)
	i.filter = just(ebiten.KeyF)
	i.sourceToggle = just(ebiten.KeyV)
	i.up = just(ebiten.KeyArrowUp) || just(ebiten.KeyW)
	i.down = just(ebiten.KeyArrowDown) || just(ebiten.KeyS)
	i.batchEdge = just(ebiten.KeyX) || just(ebiten.KeyShift)
	i.ok = just(ebiten.KeyEnter) || just(ebiten.KeySpace)
	i.confirm = held(ebiten.KeyEnter) || held(ebiten.KeySpace) || held(ebiten.KeyE)
	i.back = just(ebiten.KeyEscape)
	i.nav = just(ebiten.KeyTab) || just(ebiten.KeyArrowLeft) || just(ebiten.KeyArrowRight)
	i.interact = just(ebiten.KeyE)
	i.bulk = held(ebiten.KeyShift)
	i.run = i.bulk
	i.slow = held(ebiten.KeyAlt)
	key := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	i.dx = key(held(ebiten.KeyD) || held(ebiten.KeyArrowRight)) - key(held(ebiten.KeyA) || held(ebiten.KeyArrowLeft))
	i.dy = key(held(ebiten.KeyS) || held(ebiten.KeyArrowDown)) - key(held(ebiten.KeyW) || held(ebiten.KeyArrowUp))
	keys := [...]ebiten.Key{ebiten.KeyDigit1, ebiten.KeyDigit2, ebiten.KeyDigit3, ebiten.KeyDigit4, ebiten.KeyDigit5, ebiten.KeyDigit6, ebiten.KeyDigit7, ebiten.KeyDigit8, ebiten.KeyDigit9}
	for n, k := range keys {
		if just(k) {
			i.slot = n
		}
	}
	_, wheel := ebiten.Wheel()
	if wheel > 0 {
		i.roll = -1
	} else if wheel < 0 {
		i.roll = 1
	}
	i.z = just(ebiten.KeyZ)
	i.openPrefs = just(ebiten.KeyF4)
	i.openHealth = just(ebiten.KeyF12)
	i.openProfile = just(ebiten.KeyF10)
	if g.menu == profilePanel {
		i.profileText = string(ebiten.AppendInputChars(nil))
	}
	i.openRehome = just(ebiten.KeyH)
	i.toggleMotion = just(ebiten.KeyF7)
	i.toggleDiagnostics = just(ebiten.KeyF3) && !held(ebiten.KeyControl)
	i.lang = just(ebiten.KeyF2)
	i.guide = just(ebiten.KeyF1)
	i.save = just(ebiten.KeyF5)
	i.load = just(ebiten.KeyF9)
	if i.openProfile || len(i.profileText) > 0 || i.readUI.any() || i.focus.open || i.marketSpare || i.marketFilter || i.marketBuyback || i.transplant || i.openJournal || i.journalSummary || i.journalNeighbor || i.openPractice || i.townUI.any() || i.openInsight || i.openPantry || i.openCompost || i.compostScraps || i.errand.any() || i.studio.any() || i.openMap || i.openChores || i.navLine || i.navVisit || i.navHome || i.navMarkClear || i.chCycle || i.navField || i.interact || i.click || i.dx != 0 || i.dy != 0 || i.ok || i.back || i.slot >= 0 || i.roll != 0 || i.openBag || i.openCalendar || i.openCare || i.openChest || i.openPrep || i.collect || i.filter || i.find || len(i.query) > 0 {
		g.activePad = false
	}
	g.padIDs = ebiten.AppendGamepadIDs(g.padIDs[:0])
	for _, id := range g.padIDs {
		if !ebiten.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		rk := referencePad(id)
		i.readUI.merge(rk)
		if rk.any() {
			g.activePad = true
		}
		pk := plazaPad(id)
		i.townUI.merge(pk)
		if pk.any() {
			g.activePad = true
		}
		padErrand := g.errandPad(id)
		i.errand.merge(padErrand)
		padStudio := studioPad(id)
		i.studio.merge(padStudio)
		if padErrand.any() || padStudio.any() {
			g.activePad = true
		}
		p := func(b ebiten.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
		h := func(b ebiten.StandardGamepadButton) bool { return ebiten.IsStandardGamepadButtonPressed(id, b) }
		a, b, menu := p(ebiten.StandardGamepadButtonRightBottom), p(ebiten.StandardGamepadButtonRightRight), p(ebiten.StandardGamepadButtonCenterRight)
		previous, next := p(ebiten.StandardGamepadButtonFrontTopLeft), p(ebiten.StandardGamepadButtonFrontTopRight)
		left := ebiten.StandardGamepadAxisValue(id, ebiten.StandardGamepadAxisLeftStickHorizontal)
		top := ebiten.StandardGamepadAxisValue(id, ebiten.StandardGamepadAxisLeftStickVertical)
		if math.Hypot(left, top) < .20 {
			left, top = 0, 0
		}
		if left == 0 && top == 0 {
			left = key(h(ebiten.StandardGamepadButtonLeftRight)) - key(h(ebiten.StandardGamepadButtonLeftLeft))
			top = key(h(ebiten.StandardGamepadButtonLeftBottom)) - key(h(ebiten.StandardGamepadButtonLeftTop))
		}
		if i.dx == 0 && i.dy == 0 {
			i.dx, i.dy = left, top
		}
		if a || b || menu || left != 0 || top != 0 || previous || next || p(ebiten.StandardGamepadButtonRightTop) || p(ebiten.StandardGamepadButtonRightLeft) || p(ebiten.StandardGamepadButtonCenterLeft) || p(ebiten.StandardGamepadButtonRightStick) {
			g.activePad = true
		}
		i.up = i.up || p(ebiten.StandardGamepadButtonLeftTop)
		i.down = i.down || p(ebiten.StandardGamepadButtonLeftBottom)
		i.batchEdge = i.batchEdge || p(ebiten.StandardGamepadButtonRightTop)
		i.openChest = i.openChest || (h(ebiten.StandardGamepadButtonFrontTopLeft) && b)
		faceX := p(ebiten.StandardGamepadButtonRightLeft)
		faceY := p(ebiten.StandardGamepadButtonRightTop)
		lb := h(ebiten.StandardGamepadButtonFrontTopLeft)
		i.openMap = i.openMap || (faceX && g.menu == playing && !lb)
		i.navLine = i.navLine || (faceX && lb)
		i.navVisit = i.navVisit || (faceY && lb)
		i.navHome = i.navHome || faceY
		i.navMarkClear = i.navMarkClear || faceX
		i.chCycle = i.chCycle || next
		i.navField = i.navField || p(ebiten.StandardGamepadButtonFrontBottomRight)
		i.openRehome = i.openRehome || (h(ebiten.StandardGamepadButtonFrontBottomRight) && p(ebiten.StandardGamepadButtonRightTop))
		i.openCare = i.openCare || (h(ebiten.StandardGamepadButtonFrontTopRight) && p(ebiten.StandardGamepadButtonRightTop))
		i.openBag = i.openBag || (!h(ebiten.StandardGamepadButtonFrontTopRight) && p(ebiten.StandardGamepadButtonRightTop))
		i.openCalendar = i.openCalendar || p(ebiten.StandardGamepadButtonCenterLeft)
		if g.menu == playing && h(ebiten.StandardGamepadButtonFrontBottomLeft) {
			up, down, left, right := p(ebiten.StandardGamepadButtonLeftTop), p(ebiten.StandardGamepadButtonLeftBottom), p(ebiten.StandardGamepadButtonLeftLeft), p(ebiten.StandardGamepadButtonLeftRight)
			ch, page := readingPanelDirection(up, down, left, right)
			if ch {
				i.readChord = true
				g.activePad = true
				i.openPantry = page == artisanPanel
				i.openCalendar = page == planning
				i.openProfile = page == profilePanel
			}
		}
		i.planPrev = i.planPrev || p(ebiten.StandardGamepadButtonLeftLeft)
		i.planNext = i.planNext || p(ebiten.StandardGamepadButtonLeftRight)
		i.bagPagePrev = i.bagPagePrev || previous
		i.bagPageNext = i.bagPageNext || next
		i.bagLeft = i.bagLeft || p(ebiten.StandardGamepadButtonLeftLeft)
		i.bagRight = i.bagRight || p(ebiten.StandardGamepadButtonLeftRight)
		i.clearFind = i.clearFind || previous
		i.find = i.find || p(ebiten.StandardGamepadButtonRightLeft)
		i.openPrep = i.openPrep || p(ebiten.StandardGamepadButtonRightStick)
		i.commerceShortcut = i.commerceShortcut || p(ebiten.StandardGamepadButtonRightStick)
		i.collect = i.collect || p(ebiten.StandardGamepadButtonRightStick)
		i.filter = i.filter || p(ebiten.StandardGamepadButtonRightLeft)
		i.sourceToggle = i.sourceToggle || p(ebiten.StandardGamepadButtonCenterLeft)
		if i.openChest && g.menu == playing {
			b = false
		}
		i.compostScraps = i.compostScraps || p(ebiten.StandardGamepadButtonLeftStick)
		i.openInsight = i.openInsight || next
		i.insightLot = i.insightLot || p(ebiten.StandardGamepadButtonLeftStick)
		i.focus.open = i.focus.open || (lb && a)
		i.focus.prev = i.focus.prev || previous || p(ebiten.StandardGamepadButtonLeftLeft)
		i.focus.next = i.focus.next || next || p(ebiten.StandardGamepadButtonLeftRight)
		i.marketSpare = i.marketSpare || p(ebiten.StandardGamepadButtonFrontBottomLeft)
		i.marketFilter = i.marketFilter || previous
		if g.menu == profilePanel && next {
			i.openHealth = true
		}
		i.marketBuyback = i.marketBuyback || p(ebiten.StandardGamepadButtonLeftStick)
		i.transplant = i.transplant || p(ebiten.StandardGamepadButtonFrontBottomLeft)
		parcelMixPressed := p(ebiten.StandardGamepadButtonLeftStick)
		i.parcelMix = i.parcelMix || parcelMixPressed
		if g.menu == courier && parcelMixPressed {
			g.activePad = true
		}
		i.openJournal = i.openJournal || (lb && p(ebiten.StandardGamepadButtonCenterLeft))
		i.journalSummary = i.journalSummary || next
		i.journalFilter = i.journalFilter || previous
		i.journalNeighbor = i.journalNeighbor || p(ebiten.StandardGamepadButtonLeftStick)
		i.openPractice = i.openPractice || (a && h(ebiten.StandardGamepadButtonFrontTopRight))
		i.trackFavor = i.trackFavor || next
		i.openStories = i.openStories || previous
		i.ok = i.ok || a
		i.interact = i.interact || a
		i.back = i.back || b
		i.pause = menu
		i.padHeld = h(ebiten.StandardGamepadButtonRightBottom) || h(ebiten.StandardGamepadButtonRightRight) || h(ebiten.StandardGamepadButtonCenterRight)
		i.nav = i.nav || p(ebiten.StandardGamepadButtonLeftLeft) || p(ebiten.StandardGamepadButtonLeftRight)
		if previous != next {
			if previous {
				i.roll = -1
			} else {
				i.roll = 1
			}
		}
		i.bulk = i.bulk || h(ebiten.StandardGamepadButtonFrontBottomRight)
		i.run = i.run || h(ebiten.StandardGamepadButtonLeftStick)
		break
	}
	return i
}
func (g *Game) Update() error {
	if g.err != nil {
		return g.err
	}
	if g.captureDone {
		return ebiten.Termination
	}
	g.ticks++
	if g.opt.Smoke {
		return nil
	}
	if !ebiten.IsFocused() {
		g.studioCancel()
		g.requireNeutral = true
		g.pressedButton = 0
		g.market.painted = false
		g.activityClear()
		g.questClear()
		g.favorClear()
		g.commerceClear()
		g.planClear()
		g.navCancelPointer()
		g.plazaCancelPointer()
		g.focusClear()
		g.profileClear()
		g.restClear()
		g.referenceClear()
		g.tradeVariantClear()
		g.journalClear()
		g.practiceClear()
		g.bagClear()
		g.healthClear()
		g.rehomeClear()
		g.pauseClear()
		g.pantryClear()
		return nil
	}
	i := g.poll()
	if g.requireNeutral {
		if !i.confirm && !i.padHeld && !i.mouseHold && !held(ebiten.KeyEscape) && !held(ebiten.KeyF5) && !held(ebiten.KeyF9) {
			g.requireNeutral = false
		}
		return nil
	}
	return g.step(i)
}
func (g *Game) step(i input) error {
	g.dockX, g.dockY = i.mx, i.my
	stamp := g.journalBefore()
	defer g.journalAfter(stamp)
	if g.opt.Demo && !g.opt.StartHealth {
		if handled, e := g.practicePreStep(i); handled {
			return e
		}
		if g.practiceRunning() {
			before, prev := g.state, g.menu
			defer g.practiceObserve(before, prev)
		}
	}
	if g.ttl > 0 {
		g.ttl--
	}
	if g.menu == playing && i.readChord && !i.save && !i.load {
		if i.openPantry {
			g.pantryOpen(false)
		} else if i.openCalendar {
			g.planOpen()
		} else if i.openProfile {
			g.profileOpen()
		}
		return nil
	}
	if g.menu == studioPanel {
		return g.studioInput(i)
	}
	if g.menu == playing && i.studio.open && !i.save && !i.load && !i.back {
		g.openStudio()
		return nil
	}
	if i.lang {
		g.vi = !g.vi
		g.pressedButton = 0
		g.activityClear()
		g.questClear()
		g.favorClear()
		g.commerceClear()
		g.planClear()
		g.navCancelPointer()
		g.plazaCancelPointer()
		g.focusClear()
		g.profileClear()
		g.restClear()
		g.referenceClear()
		g.tradeVariantClear()
		g.journalClear()
		g.practiceClear()
		g.bagClear()
		g.healthClear()
		g.rehomeClear()
		g.pauseClear()
		g.pantryClear()
		return nil
	}
	// An unsupported save/load chord inside a modal never confirms another action.
	if g.menu != playing && (i.save || i.load) {
		g.pressedButton = 0
		g.market.painted = false
		g.activityClear()
		g.questClear()
		g.favorClear()
		g.commerceClear()
		g.planClear()
		g.navCancelPointer()
		g.plazaCancelPointer()
		g.focusClear()
		g.profileClear()
		g.restClear()
		g.referenceClear()
		g.tradeVariantClear()
		g.journalClear()
		g.practiceClear()
		g.bagClear()
		g.healthClear()
		g.rehomeClear()
		g.pauseClear()
		g.pantryClear()
		return nil
	}
	if g.menu == sleep {
		return g.restInput(i)
	}
	if g.menu == profilePanel {
		return g.profileInput(i)
	}
	if g.menu == focusPanel {
		return g.focusInput(i)
	}
	if g.menu == help {
		return g.referenceStep(i)
	}
	if !i.save && !i.load && g.referenceEntry(i) {
		return nil
	}
	if g.menu == journalPanel {
		return g.journalInput(i)
	}
	if g.menu == plazaPanel {
		return g.plazaStep(i)
	}
	if g.menu == insightPanel {
		return g.insightInput(i)
	}
	if g.menu == artisanPanel {
		return g.pantryInput(i)
	}
	if g.menu == navPanel {
		return g.navStep(i)
	}
	if g.menu == healthPanel {
		return g.healthInput(i)
	}
	if g.menu == rehomePanel {
		return g.rehomeInput(i)
	}
	if g.menu == preferences {
		return g.prefsInput(i)
	}
	if g.menu == playing || g.menu == paused {
		if i.openProfile && !i.save && !i.load {
			g.profileOpen()
			return nil
		}
		if i.openPrefs {
			g.openPrefs()
			return nil
		}
		if i.openHealth {
			g.healthOpen()
			return nil
		}
		if i.toggleMotion {
			g.reduced = !g.reduced
			return nil
		}
		if i.toggleDiagnostics {
			g.diagnostics = !g.diagnostics
			return nil
		}
	}
	if g.menu == paused {
		return g.pauseInput(i)
	}
	if g.menu == planning {
		return g.planInput(i)
	}
	if g.menu == bagPanel {
		return g.bagInput(i)
	}
	if g.menu == pairBench || g.menu == courier {
		return g.commerceStep(i)
	}
	if g.menu == chest || g.menu == care {
		return g.activityInput(i)
	}
	if g.menu == merchant {
		return g.shopInput(i)
	}
	if g.menu == neighbor {
		return g.questInput(i)
	}
	if g.menu != playing {
		if i.back || i.pause {
			if g.menu == help && g.helpFromPause {
				g.helpFromPause = false
				g.enter(paused)
				return nil
			}
			g.menu = playing
			return nil
		}
		if i.nav {
			g.safeChoice = !g.safeChoice
			return nil
		}
		if i.click || i.release {
			a, b := modalButtons(g.w)
			hit := 0
			if a.contains(i.mx, i.my) {
				hit = 1
			} else if b.contains(i.mx, i.my) {
				hit = 2
			}
			if !g.clickButton(i, hit) {
				return nil
			}
			g.safeChoice = hit == 1
			i.ok = true
		}
		if i.ok || (g.menu == help && i.guide) {
			p := g.menu
			g.menu = playing
			if p == help && g.helpFromPause {
				g.helpFromPause = false
				g.enter(paused)
				return nil
			}
			if g.safeChoice || p == help {
				return nil
			}
			switch p {
			case paused:
				return ebiten.Termination
			case restore:
				if g.opt.Load != nil {
					s, e := g.opt.Load()
					if e != nil {
						g.note(fmt.Sprintf("%s: %v", g.tr("Load failed", "Tải thất bại"), e))
					} else {
						g.replaceProgress(s)
						g.note(g.tr("Go profile loaded.", "Đã tải hồ sơ Go."))
					}
				}
			}
		}
		return nil
	}
	if i.back || i.pause {
		g.openPause()
		return nil
	}
	if i.guide {
		g.enter(help)
		return nil
	}
	if i.save {
		g.save()
		return nil
	}
	if i.load {
		if g.opt.Load == nil {
			g.note(g.tr("Demo has no save to load.", "Demo không có bản lưu để tải."))
		} else {
			g.enter(restore)
		}
		return nil
	}
	if i.focus.open {
		g.focusStart(i.focus.reverse)
		return nil
	}
	if i.openJournal {
		g.openJournal()
		return nil
	}
	if i.townUI.festival {
		g.openFestival(playing)
		return nil
	}
	if i.openPantry || i.openCompost {
		g.pantryOpen(i.openCompost)
		return nil
	}
	if g.dockInput(&i) {
		return nil
	}
	if i.openMap || i.openChores {
		g.openNavigation(i.openChores)
		return nil
	}
	if i.navLine {
		g.navToggleLine()
		return nil
	}
	if i.openCalendar || i.openBag {
		if i.openCalendar {
			g.planOpen()
		} else {
			g.openBag()
		}
		return nil
	}
	if i.click || (i.release && (g.pressedButton == bagChip || g.pressedButton == calendarChip || g.pressedButton == mapChip)) {
		h := g.systemChipHit(i.mx, i.my)
		if h != 0 || g.pressedButton == bagChip || g.pressedButton == calendarChip || g.pressedButton == mapChip {
			if g.clickButton(i, h) {
				if h == mapChip {
					g.openNavigation(false)
				} else if h == bagChip {
					g.openBag()
				} else {
					g.planOpen()
				}
			}
			return nil
		}
	}
	if i.click || (i.release && g.pressedButton >= 81) {
		h := g.activityChip()
		r := g.chipRect()
		if !r.contains(i.mx, i.my) {
			h = 0
		}
		if h != 0 || g.pressedButton >= 81 {
			if g.clickButton(i, h) {
				g.openActivity(h == 81)
			}
			return nil
		}
	}
	if i.openChest || i.openCare {
		g.openActivity(i.openChest)
		return nil
	}
	if i.z {
		g.overview = !g.overview
		g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
		return nil
	}
	if i.click && g.navWorldHit(i.mx, i.my) {
		return nil
	}
	if i.slot < 0 && i.roll == 0 && g.plazaInteract(i) {
		return nil
	}
	old := g.state.Player
	area := g.state.Area
	defer func() { g.plazaWorldTick(old, area); g.favorSync(); g.navRefresh() }()
	g.visualAge += 1.0 / 60
	g.state.Step(1.0 / 60)
	g.state.Move(i.dx, i.dy, 1.0/60, i.run, i.slow)
	if i.slot >= 0 {
		bag.SelectSlot(&g.state, i.slot)
		return nil
	}
	if i.roll != 0 {
		bag.SelectSlot(&g.state, (g.state.Slot+i.roll+9)%9)
		return nil
	}
	if i.click {
		if slot := hitSlot(g.w, g.h, i.mx, i.my); slot >= 0 {
			bag.SelectSlot(&g.state, slot)
			return nil
		}
		if i.my >= g.h-114 || i.my < 74 {
			return nil
		}
		p := g.camera.World(world.Vec{X: float64(i.mx), Y: float64(i.my)})
		if g.state.Area == farm.Town {
			t, inReach := g.townPointer(p)
			if inReach {
				g.action(t.Kind, t.Index, true, i.bulk)
			}
			g.camera = g.fit(g.state.Area != area, old.X, old.Y)
			return nil
		}
		t := g.state.TargetAt(farm.Vec{X: p.X, Y: p.Y}, true)
		if t.Kind == "plot" || g.farmPointerInReach(t) {
			g.action(t.Kind, t.Index, true, i.bulk)
		}
	} else if i.interact {
		t := g.nearTarget()
		g.action(t.Kind, t.Index, false, i.bulk)
	}
	g.camera = g.fit(g.state.Area != area, old.X, old.Y)
	return nil
}

// Smoke fixtures are synthetic and must be staged after Ebitengine presents the final viewport.
// Normal Layout still cancels every pending review when a real window is resized.
func (g *Game) prepareSmokeFrame() error {
	if !g.opt.Smoke {
		return nil
	}
	if g.smokeReady && g.smokeW == g.w && g.smokeH == g.h && g.surfaceW == g.smokeSurfaceW && g.surfaceH == g.smokeSurfaceH {
		return nil
	}
	g.state = farm.New()
	g.navReset()
	g.enter(playing)
	g.planning = plannerView{}
	g.bag = bagView{}
	g.activities = activityView{}
	g.commerce = commerceView{}
	g.market = shopView{}
	g.questsView = questView{}
	if e := g.setupSmoke(g.opt.SmokeScene); e != nil {
		return e
	}
	g.camera = g.qaWorldCamera(g.opt.SmokeScene)
	g.smokeReady = true
	g.smokeW, g.smokeH, g.smokeSurfaceW, g.smokeSurfaceH = g.w, g.h, g.surfaceW, g.surfaceH
	return nil
}
func (g *Game) Draw(screen *ebiten.Image) {
	if e := g.prepareSmokeFrame(); e != nil {
		g.err = e
		return
	}
	dst := screen
	if g.opt.Smoke {
		if g.stage == nil || g.stage.Bounds() != screen.Bounds() {
			g.stage = ebiten.NewImageWithOptions(screen.Bounds(), nil)
		}
		dst = g.stage
	}
	if g.menu == studioPanel {
		// A focus or minimize change can occur between the input Update and its Draw.
		if !g.opt.Smoke && g.photo.pending && (!ebiten.IsFocused() || ebiten.IsWindowMinimized() || g.surfaceW < 1 || g.surfaceH < 1) {
			g.studioCancel()
		}
		g.drawStudio(dst)
	} else {
		g.render(dst)
	}
	if g.opt.Smoke {
		screen.DrawImage(dst, nil)
		if g.ticks >= 2 && !g.captureDone && g.err == nil {
			if g.opt.RequireLocalWorld {
				if e := g.worldRoleCheck(); e != nil {
					g.err = e
					return
				}
			}
			if g.opt.RequireLocalTerrain {
				r := g.terrainRoles
				if r.Grass == 0 || r.Paths == 0 || r.Soils == 0 || r.Fences == 0 {
					g.err = fmt.Errorf("no successful terrain draw: grass=%d paths=%d soil=%d fence=%d", r.Grass, r.Paths, r.Soils, r.Fences)
					return
				}
			}
			if g.opt.RequireLocalArt && !g.playerArtDrawn {
				g.err = fmt.Errorf("local player sprite did not draw")
				return
			}
			if g.opt.CapturePath != "" {
				b := dst.Bounds()
				im := image.NewRGBA(b)
				dst.ReadPixels(im.Pix)
				f, e := os.OpenFile(g.opt.CapturePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if e == nil {
					e = png.Encode(f, im)
					ce := f.Close()
					if e == nil {
						e = ce
					}
				}
				if e != nil {
					g.err = e
					return
				}
			}
			g.captureDone = true
		}
	}
}

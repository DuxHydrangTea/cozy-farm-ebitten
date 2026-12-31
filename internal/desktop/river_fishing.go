package desktop

import (
	"errors"
	"fmt"

	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverFishPanel uint8

const (
	fishPanelNone riverFishPanel = iota
	fishPanelIntro
	fishPanelCatch
	fishPanelConfirm
)
const (
	fishChoiceClaim   = 1
	fishChoiceRelease = 2
	fishChoiceLater   = 3
)

type riverFishingUI struct {
	owner                  *r.State
	selected               bool
	fixture                bool
	mode                   r.FishingMode
	gate                   riverFishingInputGate
	panel                  riverFishPanel
	confirm                riverFishingConfirmation
	focus, pressed, choice int
	neutral                bool
	castTick               int64
	phaseTick              int64
	phase                  r.FishingPhase
	last                   string
}

const fishDebugSeed uint64 = 1243

func (g *riverGame) fishingSyncOwner() {
	if g.fishing.owner != g.s {
		g.fishing = riverFishingUI{owner: g.s}
	}
}

func (g *riverGame) fishingStatus() (r.FishingView, bool) {
	scene := g.renderState()
	if scene == nil {
		return r.FishingView{}, false
	}
	view, rod, err := scene.FishingStatus()
	if err != nil {
		return r.FishingView{}, false
	}
	return view, rod
}

func fishingFacing(dir r.Cell) r.FishingFacing {
	switch {
	case dir.Row < 0:
		return r.FishNorth
	case dir.Row > 0:
		return r.FishSouth
	case dir.Col < 0:
		return r.FishWest
	default:
		return r.FishEast
	}
}

func fishingModeName(m r.FishingMode) string {
	switch m {
	case r.FishingAssist:
		return "Hỗ trợ"
	case r.FishingEasy:
		return "Dễ"
	default:
		return "Chuẩn"
	}
}

func (g *riverGame) fishingCycleMode() {
	g.fishing.mode = (g.fishing.mode + 1) % 3
	g.fishing.gate.disarm()
	_, _ = g.s.FishingCancel()
	g.say("Chế độ câu cá: " + fishingModeName(g.fishing.mode))
}
func (g *riverGame) fishingModal() bool { return g.fishing.panel != fishPanelNone }

func (g *riverGame) fishingDisarm(closePanel bool) {
	f := &g.fishing
	f.gate.disarm()
	f.confirm.interrupt()
	f.neutral, f.pressed = false, 0
	if closePanel {
		f.panel, f.choice = fishPanelNone, 0
	}
	g.mouseWorld, g.pointer, g.inspectMouse = false, false, false
	g.pressedHUD, g.armedHUD, g.townUI.pressed = 0, 0, 0
	if g.s != nil {
		_, _ = g.s.FishingCancel()
	}
}

// Every higher-priority modal interrupts the fishing gesture and aborts only
// an unlanded attempt. Never clear a durable pending catch on cancel/travel.
func (g *riverGame) fishingInterruptOldModal() {
	if g.fishingModal() || g.fishing.selected && g.fishing.gate.neutral {
		g.fishingDisarm(true)
	}
}
func (g *riverGame) fishingBeforeSave() {
	v, _ := g.fishingStatus()
	if v.Phase == r.FishingWaiting || v.Phase == r.FishingBite || v.Phase == r.FishingReeling {
		g.say("Đã thu dây trước khi lưu. Có thể thả câu lại sau khi lưu.")
	}
	g.fishingDisarm(true)
}
func (g *riverGame) fishingOtherModal() bool {
	scene := g.renderState()
	return scene.InInterior() || g.gardenModal() || g.affinityModal() || g.collectionModal() || g.kitchenPanel.owner != nil || g.marketPanel.mode != 0 || g.forge.owner != nil || g.help || g.mapOpen || g.build || g.inv.open || g.cropPicker || g.farmPanel.open || g.siloPanel.open || g.hivePanel.open || g.warehousePanel.open ||
		g.townTrade.open || g.townUI.bag || g.residentOrders.open || g.saveExit.open || g.cropReview != nil
}

func (g *riverGame) fishingOpenPanel(panel riverFishPanel) {
	g.fishingDisarm(true)
	g.fishing.panel = panel
	g.fishing.focus = fishChoiceLater
	g.fishing.last = ""
	g.velocity = world.Vec{}
	g.held = 0
}
func (g *riverGame) fishingToggle() {
	g.fishingSyncOwner()
	if g.build || g.moving >= 0 || g.swing != nil || g.held > 0 {
		g.say("Hoàn tất công cụ hoặc xây dựng trước khi chọn cần.")
		return
	}
	view, rod := g.fishingStatus()
	if view.Pending != nil {
		g.fishingOpenPanel(fishPanelCatch)
		return
	}
	if !rod {
		in := r.FishingInput{Facing: fishingFacing(g.dir)}
		if g.s.FishingCanIntroduce(in) {
			g.fishingOpenPanel(fishPanelIntro)
		} else if spot, nearby := g.fishingGuideSpot(view, rod); nearby {
			message, _ := g.fishingGuideCaption(spot, rod)
			g.say(message)
		} else if g.s.InTown() {
			g.say("F4 chỉ đường đến ao chú Đức. Tìm ô viền sáng ở bờ nam.")
		} else {
			g.say("Qua cổng sang phố bằng E/X. Đến ao gần chú Đức để nhận cần miễn phí.")
		}
		return
	}
	g.fishingDisarm(true)
	g.fishing.selected = !g.fishing.selected
	g.held = 0
	g.velocity = world.Vec{}
	if g.fishing.selected {
		g.say("Đã chọn cần câu · Đứng trên điểm câu, hướng mặt nước.")
	} else {
		g.say("Đã cất cần câu.")
	}
}

func fishingRaw(worldMouse bool) riverFishingRawInput {
	pad := false
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) {
			pad = e.IsStandardGamepadButtonPressed(id, e.StandardGamepadButtonRightBottom)
			break
		}
	}
	return riverFishingRawInput{
		Keyboard: e.IsKeyPressed(e.KeySpace), Pad: pad,
		Mouse: e.IsMouseButtonPressed(e.MouseButtonLeft), MouseWorld: worldMouse,
	}
}

func (g *riverGame) fishingToolSwitch(in *riverInput, padQuick bool) {
	if !g.fishing.selected {
		return
	}
	if in.cycle != 0 || in.number != 0 || in.build || padQuick || in.move || in.remove || in.buy || in.craft || in.upgrade || in.padDpad != 0 {
		g.fishingDisarm(true)
		g.fishing.selected = false
		if in.number != 0 || padQuick {
			// The rod, not the remembered tool, was focused. A numbered
			// selection must equip the requested slot instead of toggling it off.
			g.emptyRiverHand()
		}
		in.use, in.down = false, false
	}
}
func (g *riverGame) fishingCastError(err error) string {
	switch {
	case errors.Is(err, r.ErrFishingCooldown):
		return "Điểm câu đang nghỉ. Thử lại sau vài phút."
	case errors.Is(err, r.ErrFishingNoFish):
		return "Chưa có cá vào lúc này."
	case errors.Is(err, r.ErrFishingSpot):
		return "Đứng trong ô viền sáng và quay mặt về phía nước."
	default:
		return "Chưa thể thả câu. Hãy thử lại."
	}
}

// Called after movement / facing is resolved, only in active world Update.
// A selected rod owns use; an E/X remains the normal interact action.
func (g *riverGame) fishingStep(in riverInput, tick int64) bool {
	f := &g.fishing
	if !f.selected {
		return false
	}
	if in.act {
		f.gate.disarm()
		f.confirm.interrupt()
		_, _ = g.s.FishingCancel()
		return false
	}
	if in.cancel {
		g.fishingDisarm(true)
		g.velocity = world.Vec{}
		g.say("Đã thu dây câu. F để cất cần.")
		return true
	}
	sample := f.gate.sample(g.s, tick, false, in.fishRaw)
	if !sample.Accepted {
		return true
	}
	view, rod := g.fishingStatus()
	if !rod {
		f.selected = false
		return true
	}
	input := r.FishingInput{Facing: fishingFacing(g.dir), ActionDown: sample.Down}
	if view.Pending != nil {
		if sample.Pressed {
			g.fishingOpenPanel(fishPanelCatch)
		}
		return true
	}
	if view.Phase != r.FishingIdle {
		if in.dx != 0 || in.dy != 0 {
			g.fishingDisarm(true)
			g.say("Đã thu dây khi di chuyển.")
			return true
		}
		err := g.s.FishingAdvance(tick, input)
		after, _ := g.fishingStatus()
		if after.Phase != view.Phase {
			f.phase, f.phaseTick = after.Phase, tick
			if after.Phase == r.FishingPending {
				g.fishingOpenPanel(fishPanelCatch)
			} else if after.Phase == r.FishingIdle {
				g.say("Cá đã thoát. Thả câu lại khi sẵn sàng.")
			}
		}
		if err != nil {
			g.say(g.fishingCastError(err))
		}
		return true
	}
	if !sample.Pressed {
		return true
	}
	if in.dx != 0 || in.dy != 0 {
		return true
	}
	spot, ok := g.s.FishingSpotAt(input.Facing)
	if !ok || len(spot.Targets) != 1 {
		g.say("Tìm ô viền sáng ở ao phố, cầu hồ hoặc cầu sông và quay ra nước.")
		return true
	}
	if err := g.s.FishingCast(spot.ID, spot.Targets[0], input, f.mode, tick, true); err != nil {
		g.say(g.fishingCastError(err))
		return true
	}
	f.castTick, f.phaseTick, f.phase = tick, tick, r.FishingWaiting
	g.velocity = world.Vec{}
	g.notice = 0
	return true
}

func fishItem(c *r.FishingCatch) r.FarmItem {
	if c != nil {
		if id, ok := r.FishingItemForSpecies(c.Species); ok {
			return id
		}
	}
	return r.FarmItemCount
}
func fishSpotName(id string) string {
	switch id {
	case "town-pond":
		return "Ao phố"
	case "lake-pier":
		return "Cầu hồ"
	case "river-bridge":
		return "Cầu sông"
	default:
		return "Điểm câu"
	}
}

func (g *riverGame) fishingIntro(write riverSaveWriter) {
	if g.fishing.panel != fishPanelIntro || g.fishing.owner != g.s {
		return
	}
	seed := save.NewFishingSeed
	persist := func(s *r.State) error { return write(g.path, s) }
	if g.path == "" {
		if !g.fishing.fixture {
			g.fishingDisarm(true)
			g.say("Cần một bản lưu để nhận cần câu.")
			return
		}
		// Unsaved game and debug scenes deliberately have a fixed seed and
		// validation-only writer; never use this branch for a live profile.
		seed = func() (uint64, error) { return fishDebugSeed, nil }
		persist = func(s *r.State) error { return s.Validate() }
	}
	yes, err := g.s.FishingIntroduce(true, r.FishingInput{Facing: fishingFacing(g.dir)}, seed, persist)
	g.fishingDisarm(true)
	if errors.Is(err, r.ErrFishingSpot) {
		g.say("Chưa nhận cần · Trở lại ô viền sáng và quay về phía ao.")
		return
	}
	if err != nil || !yes {
		if err != nil {
			g.saveNotice = riverSaveNotice{text: classifyRiverSaveExit(err).toast(), ticks: 240, failed: true}
		}
		g.say("Chưa nhận cần · Không lưu được tiến trình. Hãy thử lại.")
		return
	}
	g.saveConflict = false
	if g.path != "" {
		g.saveNotice = riverSaveNotice{text: "Đã lưu cần câu", ticks: 195}
	}
	g.fishing.selected = true
	g.say("Đã nhận và trang bị cần · Space/A hoặc nhấp mặt nước để thả.")
}

func (g *riverGame) fishingPreview(action int) {
	v, _ := g.fishingStatus()
	if action == fishChoiceLater || v.Pending == nil {
		g.fishingDisarm(true)
		return
	}
	a := riverFishingClaim
	if action == fishChoiceRelease {
		a = riverFishingRelease
	}
	if !g.fishing.confirm.openPreview(g.s, v.Pending, a) {
		g.fishingDisarm(true)
		return
	}
	g.fishing.panel = fishPanelConfirm
	g.fishing.choice = action
	g.fishing.focus = fishChoiceLater
	g.fishing.pressed = 0
	g.fishing.neutral = false
}
func (g *riverGame) fishingCommitPending() {
	f := &g.fishing
	v, _ := g.fishingStatus()
	if v.Pending == nil {
		g.fishingDisarm(true)
		return
	}
	c := v.Pending
	if f.choice == fishChoiceRelease {
		ok, err := g.s.FishingRelease(c.CastID, true)
		g.fishingDisarm(true)
		if ok && err == nil {
			g.say("Đã thả cá về nước.")
		} else {
			g.say("Cá đang chờ đã thay đổi.")
		}
		return
	}
	event, err := g.s.FishingClaim(c.CastID)
	if err != nil {
		g.fishingOpenPanel(fishPanelCatch)
		f.last = "Túi không nhận thêm được. Cá vẫn đang chờ."
		if !errors.Is(err, r.ErrEconomyCapacity) {
			f.last = "Chưa nhận được cá. Hãy thử lại."
		}
		return
	}
	g.fishingDisarm(true)
	if event.Transaction.EventKind == r.EventFishCaught {
		g.say("Đã nhận " + fishItem(c).Name() + " ×1 vào túi.")
	} else {
		g.say("Đã nhận cá.")
	}
}

var fishPanelButtons = [...]box{{365, 464, 176, 54}, {552, 464, 176, 54}, {739, 464, 176, 54}}

func (g *riverGame) fishingPanelChoices() []int {
	if g.fishing.panel == fishPanelCatch {
		return []int{fishChoiceClaim, fishChoiceRelease, fishChoiceLater}
	}
	return []int{fishChoiceClaim, fishChoiceLater}
}
func (g *riverGame) fishingPanelButton(id int) box {
	if id < 1 || id > 3 {
		return box{}
	}
	return fishPanelButtons[id-1]
}
func (g *riverGame) fishingPanelHit(x, y int) int {
	for _, id := range g.fishingPanelChoices() {
		if g.fishingPanelButton(id).contains(x, y) {
			return id
		}
	}
	return 0
}
func (g *riverGame) fishingPanelAction(button int, mouse bool, press bool) {
	f := &g.fishing
	if f.owner != g.s {
		g.fishingDisarm(true)
		return
	}
	if button == fishChoiceLater {
		if !press {
			g.fishingDisarm(true)
		}
		return
	}
	switch f.panel {
	case fishPanelIntro:
		if !press {
			g.fishingIntro(g.writeRiverObserved)
		}
	case fishPanelCatch:
		if !press {
			g.fishingPreview(button)
		}
	case fishPanelConfirm:
		v, _ := g.fishingStatus()
		a := riverFishingClaim
		if f.choice == fishChoiceRelease {
			a = riverFishingRelease
		}
		if mouse {
			if press {
				f.confirm.press(g.s, v.Pending, a)
				return
			}
			if f.confirm.release(g.s, v.Pending, a) {
				g.fishingCommitPending()
			}
		} else if !press && f.confirm.activate(g.s, v.Pending, a, true) {
			g.fishingCommitPending()
		}
	}
}

// An Enter/click confirmation may already provide the neutral input sample.
// Do not swallow the next fresh Space just because the panel closed this
// tick. A Space/A used to confirm, or any held mouse/key, stays disarmed.
func (g *riverGame) fishingPanelAccept(button int, mouse bool, raw riverFishingRawInput) {
	wasIntro := g.fishing.panel == fishPanelIntro
	g.fishingPanelAction(button, mouse, false)
	if wasIntro && g.fishing.selected && g.fishing.panel == fishPanelNone &&
		!raw.Keyboard && !raw.Pad && !raw.Mouse {
		g.fishing.gate.sample(g.s, int64(g.frame), false, raw)
	}
}

func (g *riverGame) fishingPanelInput() {
	f := &g.fishing
	if !e.IsFocused() {
		g.fishingDisarm(true)
		return
	}
	tap := inpututil.IsKeyJustPressed
	if tap(e.KeyEscape) || tap(e.KeyF) || townPadTap(e.StandardGamepadButtonRightRight) {
		g.fishingDisarm(true)
		return
	}
	raw := fishingRaw(false)
	activateDown := raw.Keyboard || raw.Pad || e.IsKeyPressed(e.KeyEnter)
	if !f.neutral {
		if !activateDown && !raw.Mouse {
			f.neutral = true
		}
		return
	}
	choices := g.fishingPanelChoices()
	d := 0
	if tap(e.KeyArrowLeft) || townPadTap(e.StandardGamepadButtonLeftLeft) {
		d = -1
	}
	if tap(e.KeyArrowRight) || townPadTap(e.StandardGamepadButtonLeftRight) {
		d = 1
	}
	if d != 0 {
		f.pressed = 0
		for i, id := range choices {
			if id == f.focus {
				f.focus = choices[(i+d+len(choices))%len(choices)]
				return
			}
		}
		return
	}
	if tap(e.KeyEnter) || tap(e.KeySpace) || townPadTap(e.StandardGamepadButtonRightBottom) {
		f.pressed = 0
		g.fishingPanelAccept(f.focus, false, raw)
		return
	}
	x, y := e.CursorPosition()
	hit := g.fishingPanelHit(x, y)
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		f.pressed = hit
		if hit != 0 {
			f.focus = hit
			g.fishingPanelAction(hit, true, true)
		}
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		pressed := f.pressed
		f.pressed = 0
		if hit != 0 && pressed == hit {
			g.fishingPanelAccept(hit, true, raw)
		} else {
			f.confirm.pressed = riverFishingConfirmationKey{}
		}
	}
}

func (g *riverGame) fishingLabel() string {
	scene := g.renderState()
	v, rod := g.fishingStatus()
	switch {
	case v.Pending != nil:
		return "Cá đang chờ"
	case !rod:
		if scene != nil && scene.FishingCanIntroduce(r.FishingInput{Facing: fishingFacing(g.dir)}) {
			return "Nhận cần"
		}
		return "Tìm ao câu"
	case g.fishing.selected:
		return "Cất cần"
	default:
		return "Cần câu"
	}
}
func (g *riverGame) fishingModeTap() bool {
	return inpututil.IsKeyJustPressed(e.KeyJ) && g.fishing.selected
}

// Shared logical rectangles for Draw, world-pointer ownership and crop-card
// avoidance. Keep the taller reeling strip above both the farm tray and the
// town action bar; normal wait/pending hints need less world space.
var fishStatusHUD = box{326, 544, 628, 55}
var fishReelHUD = box{326, 510, 628, 89}
var fishReelBar = box{342, 559, 596, 28}

const fishReelTextSize = 24.

func fishingHUDForView(view r.FishingView, selected, rod, blocked bool) (box, bool) {
	if blocked || !rod || (!selected && view.Pending == nil) {
		return box{}, false
	}
	if view.Phase == r.FishingReeling {
		return fishReelHUD, true
	}
	return fishStatusHUD, true
}

func (g *riverGame) fishingHUDBounds() (box, bool) {
	view, rod := g.fishingStatus()
	return g.fishingHUDWithGuide(view, rod)
}

func (g *riverGame) fishingHUDWithGuide(view r.FishingView, rod bool) (box, bool) {
	b, visible := fishingHUDForView(view, g.fishing.selected, rod, g.fishingOtherModal() || g.fishingModal())
	if !visible {
		if _, nearby := g.fishingGuideSpot(view, rod); nearby {
			return fishStatusHUD, true
		}
	}
	return b, visible
}

func (g *riverGame) fishingHUDHit(x, y int) bool {
	b, visible := g.fishingHUDBounds()
	return visible && b.contains(x, y)
}

func fishingReelCaption(view r.FishingView) string {
	return fmt.Sprintf("Bấm trong vùng sáng · Lượt %d/3 · Đúng %d/2", view.ReelRound, view.ReelHits)
}

func (g *riverGame) drawFishingHUD(dst *e.Image) {
	f := &g.fishing
	view, rod := g.fishingStatus()
	b, visible := g.fishingHUDWithGuide(view, rod)
	if !visible {
		return
	}
	bx, by, bw, bh := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(dst, bx, by, bw, bh, rgb{25, 37, 29, 255})
	border(dst, bx, by, bw, bh, 2, cream)
	msg := "Đến ô viền sáng ở điểm câu · F4 xem bản đồ"
	if spot, nearby := g.fishingGuideSpot(view, rod); nearby {
		msg, _ = g.fishingGuideCaption(spot, rod)
	}
	if view.Pending != nil {
		msg = "Cá đang chờ · F / nút Cần câu để xem"
	}
	switch view.Phase {
	case r.FishingWaiting:
		msg = fmt.Sprintf("Đã thả câu · Chờ phao động (%s)", fishingModeName(f.mode))
	case r.FishingBite:
		msg = fmt.Sprintf("CẮN CÂU! Nhả rồi nhấn Space / A / chuột · %.1fs", max(0., float64(view.Deadline-view.Tick)/60))
	case r.FishingReeling:
		msg = fishingReelCaption(view)
	}
	if view.Phase != r.FishingReeling {
		g.ui.fitLabel(dst, bx+16, by+13, bw-32, msg, 22, white)
		return
	}
	g.ui.fitLabel(dst, bx+16, by+8, bw-32, msg, fishReelTextSize, white)
	start := view.Deadline - 90
	unit := func(n int64) float64 { return min(1., max(0., float64(n-start)/90)) }
	x, y, w, h := float64(fishReelBar.x), float64(fishReelBar.y), float64(fishReelBar.w), float64(fishReelBar.h)
	fill(dst, x, y, w, h, rgb{50, 56, 48, 255})
	border(dst, x, y, w, h, 2, white)
	a, z := unit(view.ReelTargetStart), unit(view.ReelTargetEnd)
	// Warm bright region, dark outline and a double-tone cursor remain clear
	// in grayscale and at 960×600. The cursor extends above/below the track
	// so a hit remains visible even over the bright target.
	fill(dst, x+a*w, y, (z-a)*w, h, maize)
	border(dst, x+a*w, y, (z-a)*w, h, 2, bark)
	cursor := x + unit(view.Tick)*w
	fill(dst, cursor-4, y-4, 8, h+8, bark)
	fill(dst, cursor-2, y-3, 4, h+6, white)
}

func (g *riverGame) drawFishingPanel(dst *e.Image) {
	if !g.fishingModal() {
		return
	}
	f := &g.fishing
	v, _ := g.fishingStatus()
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 335, 164, 610, 392, paper)
	fill(dst, 347, 176, 586, 66, invGreen)
	title := "Nhận cần câu"
	if f.panel != fishPanelIntro {
		title = "Cá đang chờ"
	}
	u.fitLabel(dst, 361, 193, 560, title, 29, white)
	if f.panel == fishPanelIntro {
		u.fitLabel(dst, 365, 268, 550, "Chú Đức tặng bạn một cần câu bằng gỗ.", 23, bark)
		u.fitLabel(dst, 365, 306, 550, "Nhận cần miễn phí và lưu trước lần thả đầu tiên.", 19, bark)
		if g.path == "" {
			u.fitLabel(dst, 365, 340, 550, "Bản xem thử: không lưu.", 19, bark)
		} else {
			u.fitLabel(dst, 365, 340, 550, "Nếu lưu thất bại, cần vẫn khóa.", 19, bark)
		}
		u.fitLabel(dst, 365, 379, 550, "Nhận xong, cần tự trang bị ngay.", 21, bark)
		u.fitLabel(dst, 365, 411, 550, "Space / A / chuột để thả câu · F để cất cần.", 19, bark)
	} else if v.Pending != nil {
		item := fishItem(v.Pending)
		if item.Valid() {
			g.farmIcon(dst, item, 398, 290)
		}
		name := item.Name()
		u.fitLabel(dst, 434, 267, 470, name+" ×1", 26, bark)
		u.fitLabel(dst, 434, 307, 470, fishSpotName(v.Pending.Spot), 19, bark)
		text := "Cá vẫn chờ khi túi đầy, đi xa hoặc lưu lại."
		if f.panel == fishPanelConfirm {
			if f.choice == fishChoiceRelease {
				text = "Xác nhận thả cá về nước? Bạn sẽ không nhận vật phẩm."
			} else {
				text = "Xác nhận nhận cá vào túi? Nếu túi đầy, cá vẫn chờ."
			}
		}
		u.fitLabel(dst, 365, 357, 550, text, 19, bark)
		u.fitLabel(dst, 365, 399, 550, f.last, 19, bark)
	}
	choices := g.fishingPanelChoices()
	names := [...]string{"", "Nhận cá", "Thả cá", "Để sau"}
	if f.panel == fishPanelIntro {
		names[1] = "Nhận và lưu"
		names[3] = "Hủy"
	}
	if f.panel == fishPanelConfirm {
		names[1] = "Xác nhận"
		names[3] = "Hủy"
	}
	for _, id := range choices {
		b := g.fishingPanelButton(id)
		color := invGreen
		if id == fishChoiceLater {
			color = deep
		}
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), color)
		if f.focus == id {
			border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 3, maize)
		}
		u.center(dst, float64(b.x+b.w/2), float64(b.y+17), names[id], 19, white)
	}
}

// Keep the farm's right rail reserved for existing waypoint/F8 and the
// approved mineral receipts. The guide above the left rail can remain open.
var fishFarmRodHUD = box{22, 282, 222, 44}
var fishFarmModeHUD = box{22, 334, 222, 44}
var fishTownRodHUD = box{1050, 251, 155, 40}
var fishTownModeHUD = box{1050, 298, 155, 40}

// riverButton draws a selected glow six pixels above its hitbox and may
// displace a pressed button two pixels downward.
func fishControlInkBounds(b box) box { return box{b.x, b.y - 6, b.w, b.h + 8} }

var fishTownBagRod = box{646, 200, 155, 39}
var fishTownBagMode = box{815, 200, 183, 39}

func (g *riverGame) townFishingHUDHit(x, y int) bool {
	if g.mmoChannelHUDHit(x, y) || g.fishingHUDHit(x, y) || fishTownRodHUD.contains(x, y) || g.fishing.selected && fishTownModeHUD.contains(x, y) || residentTownButton.contains(x, y) || riverMotionTownOpen.contains(x, y) {
		return true
	}
	for _, b := range townWorldButtons() {
		if b.contains(x, y) {
			return true
		}
	}
	return (box{28, 21, 260, 62}).contains(x, y) || (box{985, 21, 267, 55}).contains(x, y)
}
func (g *riverGame) drawFishingTownHUD(dst *e.Image) {
	g.riverButton(dst, riverControl{rhRod, fishTownRodHUD, g.fishingLabel(), "F"})
	if g.fishing.selected {
		g.riverButton(dst, riverControl{rhFishMode, fishTownModeHUD, fishingModeName(g.fishing.mode), "J"})
	}
}
func (g *riverGame) drawFishingTownBagButtons(dst *e.Image) {
	for i, b := range []box{fishTownBagRod, fishTownBagMode} {
		label := []string{g.fishingLabel(), fishingModeName(g.fishing.mode)}[i]
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invGreen)
		if g.townUI.fishingFocus == i+1 {
			border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 3, maize)
		}
		g.ui.center(dst, float64(b.x+b.w/2), float64(b.y+10), label, 17, white)
	}
}

// The pose selector is shared by real Draw and the capture regressions. Its
// age comes from the authority's accepted ticks, never from the render clock.
func fishingPoseFrame(v r.FishingView, castTick, phaseTick int64, reduced bool) (reel bool, frame int, active bool) {
	switch v.Phase {
	case r.FishingWaiting:
		frame = min(8, int(max(0, v.Tick-castTick))/6)
		if reduced {
			frame = 8
		}
		return false, frame, true
	case r.FishingBite, r.FishingReeling:
		frame = min(7, int(max(0, v.Tick-phaseTick))/9)
		if reduced {
			frame = 7
		}
		return true, frame, true
	default:
		return false, 0, false
	}
}

// Use the same anchored player depth layer as legacy walking/tool actions.
// No fishing sheet means the original dressed player and visible line remain.
func (g *riverGame) drawFishingPose(dst *e.Image, facing int) bool {
	v, _ := g.fishingStatus()
	reel, frame, active := fishingPoseFrame(v, g.fishing.castTick, g.fishing.phaseTick, g.ui != nil && g.ui.reduced)
	return active && g.fishingSprites.Draw(dst, 32, 41, facing, reel, frame)
}

func fishingActiveTarget(v r.FishingView) (r.Cell, bool) {
	if v.Phase != r.FishingWaiting && v.Phase != r.FishingBite && v.Phase != r.FishingReeling {
		return r.Cell{}, false
	}
	for _, s := range r.FishingSpots() {
		if s.ID == v.Spot && len(s.Targets) == 1 {
			return s.Targets[0], true
		}
	}
	return r.Cell{}, false
}

// Town chatter is painted after the actor layers. Reserve their actual
// projected 64×64 native rectangle (at 2×), plus a margin for the target
// cue. This uses the same sole anchor/camera as both world renderers.
func (g *riverGame) fishingVisualBounds(cam riverCamera) (box, bool) {
	v, _ := g.fishingStatus()
	target, ok := fishingActiveTarget(v)
	if !ok {
		return box{}, false
	}
	p := target.Center()
	tx, ty := int(2*p.X)-cam.x, int(2*p.Y)-cam.y
	left, top := min(cam.px-cam.x-64, tx-20)-4, min(cam.py-cam.y-82, ty-32)-4
	right, bottom := max(cam.px-cam.x+64, tx+20)+4, max(cam.py-cam.y+46, ty+20)+4
	return box{left, top, right - left, bottom - top}, true
}

// A persistent, high-contrast angular ripple and exclamation badge are
// visible even without animation or color. Reduced motion fixes the radius.
func fishingBiteRadius(tick, phaseTick int64, reduced bool) float64 {
	if reduced {
		return 8
	}
	return float64(6 + max(0, tick-phaseTick)/5%4)
}

func drawFishingBiteCue(dst *e.Image, x, y, radius float64) {
	points := [8][2]float64{{-radius, 0}, {-radius * .7, -radius * .4}, {0, -radius * .55}, {radius * .7, -radius * .4}, {radius, 0}, {radius * .7, radius * .4}, {0, radius * .55}, {-radius * .7, radius * .4}}
	for i, a := range points {
		b := points[(i+1)%len(points)]
		stroke(dst, x+a[0], y+a[1], x+b[0], y+b[1], 3, deep)
	}
	for i, a := range points {
		b := points[(i+1)%len(points)]
		stroke(dst, x+a[0], y+a[1], x+b[0], y+b[1], 1, white)
	}
	fill(dst, x-4, y-17, 8, 11, deep)
	border(dst, x-4, y-17, 8, 11, 1, gold)
	fill(dst, x-1, y-15, 2, 4, white)
	fill(dst, x-1, y-10, 2, 2, white)
}

// All authored spots face north at a one-tile wet target. Keep the line
// inside the actor layer and use an outlined bobber and "!" during bite,
// not an animation-only or color-only cue. This is vector feedback, not a
// fabricated sprite. Draw never advances any fishing clock.
func (g *riverGame) drawFishingLine(dst *e.Image) {
	scene := g.renderState()
	v, _ := g.fishingStatus()
	target, ok := fishingActiveTarget(v)
	if !ok {
		return
	}
	p := target.Center()
	x, y := 32+p.X-scene.Player.X, 41+p.Y-scene.Player.Y
	stroke(dst, 32, 26, x, y, 1, deep)
	stroke(dst, 32, 25, x, y-1, 1, white)
	if v.Phase == r.FishingBite {
		drawFishingBiteCue(dst, x, y, fishingBiteRadius(v.Tick, g.fishing.phaseTick, g.ui != nil && g.ui.reduced))
	}
	dot(dst, x, y, 2.5, deep)
	dot(dst, x, y-1, 1.5, gold)
}

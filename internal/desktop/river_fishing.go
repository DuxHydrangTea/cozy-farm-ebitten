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
	if g.s == nil {
		return r.FishingView{}, false
	}
	view, rod, err := g.s.FishingStatus()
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
	return g.help || g.mapOpen || g.build || g.inv.open || g.cropPicker || g.farmPanel.open ||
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
		} else {
			if g.s.InTown() {
				g.say("F4: tìm ao gần chú Đức, đứng bờ nam và nhìn bắc, bấm F.")
			} else {
				g.say("Qua cổng sang phố bằng E/X. Đến ao gần chú Đức để nhận cần miễn phí.")
			}
		}
		return
	}
	g.fishingDisarm(true)
	g.fishing.selected = !g.fishing.selected
	g.quickActive, g.held = 0, 0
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
		return "Đứng đúng bờ khô và hướng về ô nước phía bắc."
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
		g.say("Đứng đúng bờ khô của ao phố, cầu hồ hoặc cầu sông và nhìn về bắc.")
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
	if err != nil || !yes {
		if err != nil {
			g.saveNotice = riverSaveNotice{text: classifyRiverSaveExit(err).toast(), ticks: 240, failed: true}
		}
		g.say("Chưa nhận cần · Hãy thử lại sau khi lưu được.")
		return
	}
	g.saveConflict = false
	if g.path != "" {
		g.saveNotice = riverSaveNotice{text: "Đã lưu cần câu", ticks: 195}
	}
	g.fishing.selected = true
	g.say("Đã nhận cần miễn phí. Space/A hoặc nhấp mặt nước để câu.")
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
		g.fishingPanelAction(f.focus, false, false)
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
			g.fishingPanelAction(hit, true, false)
		} else {
			f.confirm.pressed = riverFishingConfirmationKey{}
		}
	}
}

func (g *riverGame) fishingLabel() string {
	v, rod := g.fishingStatus()
	switch {
	case v.Pending != nil:
		return "Cá đang chờ"
	case !rod:
		return "Nhận cần"
	case g.fishing.selected:
		return "Cất cần"
	default:
		return "Cần câu"
	}
}
func (g *riverGame) fishingModeTap() bool {
	return inpututil.IsKeyJustPressed(e.KeyJ) && g.fishing.selected
}

func (g *riverGame) drawFishingHUD(dst *e.Image) {
	if g.fishingOtherModal() || g.fishingModal() {
		return
	}
	f := &g.fishing
	view, rod := g.fishingStatus()
	if !rod || (!f.selected && view.Pending == nil) {
		return
	}
	bevel(dst, 414, 557, 452, 43, deep)
	msg := "Đứng đúng điểm câu · Space / A / chuột"
	if view.Pending != nil {
		msg = "Cá đang chờ · F / nút Cần câu để xem"
	}
	switch view.Phase {
	case r.FishingWaiting:
		msg = fmt.Sprintf("Đã thả câu · Chờ phao động (%s)", fishingModeName(f.mode))
	case r.FishingBite:
		msg = fmt.Sprintf("CẮN CÂU! Nhả rồi nhấn Space / A / chuột · %.1fs", max(0., float64(view.Deadline-view.Tick)/60))
	case r.FishingReeling:
		msg = fmt.Sprintf("Bấm trong vùng sáng · Lượt %d/3 · Đúng %d/2", view.ReelRound, view.ReelHits)
	}
	if view.Phase != r.FishingReeling {
		g.ui.fitLabel(dst, 426, 566, 428, msg, 19, white)
		return
	}
	g.ui.fitLabel(dst, 426, 558, 428, msg, 16, white)
	start := view.Deadline - 90
	unit := func(n int64) float64 { return min(1., max(0., float64(n-start)/90)) }
	x, y, w := 426., 579., 428.
	fill(dst, x, y, w, 13, bark)
	a, b := unit(view.ReelTargetStart), unit(view.ReelTargetEnd)
	fill(dst, x+a*w, y, (b-a)*w, 13, mint)
	// White border and vertical cursor do not rely on color alone. Static
	// timing information works with reduced motion; no screen shake.
	border(dst, x+a*w, y, (b-a)*w, 13, 1, white)
	fill(dst, x+unit(view.Tick)*w-2, y-2, 4, 17, white)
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
		u.fitLabel(dst, 365, 389, 550, "Space / A / chuột để câu · F chọn hoặc cất cần.", 19, bark)
	} else if v.Pending != nil {
		item := fishItem(v.Pending)
		if item.Valid() {
			g.farmIcon(dst, item, 398, 290)
		}
		name := item.Name()
		u.fitLabel(dst, 434, 267, 470, name+" ×1", 26, bark)
		u.fitLabel(dst, 434, 307, 470, fishSpotName(v.Pending.Spot), 19, bark)
		text := "Cá được giữ lại qua khi túi đầy, đi xa hoặc lưu lại."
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

var fishRodHUD = box{1050, 251, 155, 40}
var fishModeHUD = box{1050, 298, 155, 40}
var fishTownBagRod = box{646, 200, 155, 39}
var fishTownBagMode = box{815, 200, 183, 39}

func (g *riverGame) townFishingHUDHit(x, y int) bool {
	if (g.fishing.selected && (box{414, 557, 452, 43}).contains(x, y)) || fishRodHUD.contains(x, y) || g.fishing.selected && fishModeHUD.contains(x, y) || residentTownButton.contains(x, y) {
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
	g.riverButton(dst, riverControl{rhRod, fishRodHUD, g.fishingLabel(), "F"})
	if g.fishing.selected {
		g.riverButton(dst, riverControl{rhFishMode, fishModeHUD, fishingModeName(g.fishing.mode), "J"})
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

// Use the same anchored player depth layer as legacy walking/tool actions.
// No fishing sheet means the original dressed player and visible line remain.
func (g *riverGame) drawFishingPose(dst *e.Image, facing int) bool {
	v, _ := g.fishingStatus()
	switch v.Phase {
	case r.FishingWaiting:
		frame := min(8, int(max(0, v.Tick-g.fishing.castTick))/6)
		if g.ui != nil && g.ui.reduced {
			frame = 8
		}
		return g.fishingSprites.Draw(dst, 32, 41, facing, false, frame)
	case r.FishingBite, r.FishingReeling:
		frame := min(7, int(max(0, v.Tick-g.fishing.phaseTick))/9)
		if g.ui != nil && g.ui.reduced {
			frame = 7
		}
		return g.fishingSprites.Draw(dst, 32, 41, facing, true, frame)
	default:
		return false
	}
}

// All authored spots face north at a one-tile wet target. Keep the line
// inside the actor layer and use an outlined bobber and "!" during bite,
// not an animation-only or color-only cue. This is vector feedback, not a
// fabricated sprite. Draw never advances any fishing clock.
func (g *riverGame) drawFishingLine(dst *e.Image) {
	v, _ := g.fishingStatus()
	if v.Phase != r.FishingWaiting && v.Phase != r.FishingBite && v.Phase != r.FishingReeling {
		return
	}
	var target r.Cell
	found := false
	for _, s := range r.FishingSpots() {
		if s.ID == v.Spot && len(s.Targets) == 1 {
			target = s.Targets[0]
			found = true
			break
		}
	}
	if !found {
		return
	}
	p := target.Center()
	x, y := 32+p.X-g.s.Player.X, 41+p.Y-g.s.Player.Y
	stroke(dst, 32, 26, x, y, 1, deep)
	stroke(dst, 32, 25, x, y-1, 1, white)
	dot(dst, x, y, 2.5, deep)
	dot(dst, x, y-1, 1.5, gold)
	if v.Phase == r.FishingBite {
		fill(dst, x-2, y-12, 5, 9, deep)
		fill(dst, x, y-11, 1, 4, white)
		fill(dst, x, y-5, 1, 1, white)
	}
}

package desktop

import (
	"errors"
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// One actual room scene; all positions are native pixels. A uniform 3×
// integer camera makes the small room readable without changing relative
// sprite/actor/collider sizes. Build, preview, and Draw share this transform.
const interiorZoom = 3
const interiorScreenX = 74
const interiorScreenY = 146

var interiorRoomBox = box{interiorScreenX, interiorScreenY, 192 * interiorZoom, 160 * interiorZoom}

const (
	interiorBuyButton = iota + 1
	interiorPlaceButton
	interiorMoveButton
	interiorReclaimButton
	interiorBackButton
	interiorExitButton
	interiorBuildButton
	interiorSaveButton
	interiorCancelQuote
	interiorAcceptQuote
	interiorHelpButton
	interiorItemBase = 100
)

var interiorActionBoxes = map[int]box{
	interiorBuyButton: {700, 440, 250, 40}, interiorPlaceButton: {968, 440, 250, 40},
	interiorMoveButton: {700, 488, 250, 40}, interiorReclaimButton: {968, 488, 250, 40},
	interiorBackButton: {700, 536, 250, 38}, interiorExitButton: {700, 536, 250, 38},
	interiorBuildButton: {968, 536, 250, 38}, interiorSaveButton: {968, 584, 250, 38}, interiorHelpButton: {700, 584, 250, 38},
	interiorCancelQuote: {360, 442, 236, 46}, interiorAcceptQuote: {684, 442, 236, 46},
}

func interiorItemBox(i int) box { return box{700 + (i%2)*268, 184 + (i/2)*58, 250, 52} }

type riverInteriorPanel struct {
	owner           *r.State
	build           bool
	selected, focus int
	cursor          [2]int // native 4px grid; selected furniture aligns by its rule
	moving          uint64
	ticket          *r.InteriorTicket
	confirm         bool
	pressed         int
	pressOwner      *r.State
	repeat          int
	message         string
	previewReq      r.InteriorRequest
	previewSeq      uint64
	previewOK       bool
	previewKnown    bool
	previewReason   string
	mouseSeen       bool
	mouseX, mouseY  int
}
type riverInteriorInput struct {
	focused, build, act, cancel, use, buy, move, remove, save, debug bool
	help, prev, next, up, down, left, right                          bool
	dx, dy                                                           float64
	run                                                              bool
	mx, my                                                           int
	press, release                                                   bool
}

func interiorInput() riverInteriorInput {
	k := inpututil.IsKeyJustPressed
	in := riverControls()
	x, y := e.CursorPosition()
	return riverInteriorInput{
		help: k(e.KeyF1) || townPadTap(e.StandardGamepadButtonRightStick), focused: e.IsFocused(), build: in.build, act: in.act, cancel: in.cancel, use: in.use || k(e.KeyEnter),
		buy: in.buy, move: in.move, remove: in.remove, save: k(e.KeyF5), debug: k(e.KeyF8), prev: in.cycle < 0, next: in.cycle > 0,
		up: in.padDpad == riverPadUp, down: in.padDpad == riverPadDown, left: in.padDpad == riverPadLeft || k(e.KeyArrowLeft), right: in.padDpad == riverPadRight || k(e.KeyArrowRight),
		dx: in.dx, dy: in.dy, run: e.IsKeyPressed(e.KeyShift), mx: x, my: y, press: inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), release: inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft),
	}
}
func (g *riverGame) resetInteriorUI() {
	g.interiorUI.ticket.Cancel()
	v := g.s.InteriorPosition()
	g.interiorUI = riverInteriorPanel{owner: g.s, focus: interiorPlaceButton, cursor: [2]int{int(v.X) / 4 * 4, int(v.Y) / 4 * 4}}
	g.velocity = world.Vec{}
	if g.quickActive != 0 {
		g.emptyRiverHand()
	}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer, g.inspectMouse = false, false, false
	g.mouseSleep = riverMouseSleepPress{}
	g.swing = nil
	g.effects = nil
	g.walk = false
	if g.s.InInterior() {
		// Discard only the outdoor starter tutorial, not gameplay receipts or
		// the independent save notice (including sticky save conflicts).
		g.guideOpen = false
		if g.msg == riverOutdoorStarterTip || g.notice <= 0 || g.msg == "" {
			g.say(riverInteriorStarterTip)
		}
	}
}
func (g *riverGame) interruptInteriorInput() {
	p := &g.interiorUI
	p.ticket.Cancel()
	p.ticket = nil
	p.confirm = false
	p.pressed = 0
	p.pressOwner = nil
}
func (g *riverGame) enterRiverInterior() bool {
	if !g.interiorArtReady || !g.s.NearInteriorEntrance() || g.collectionModal() || g.kitchenPanel.owner != nil || g.fishingModal() || g.saveExit.open {
		return false
	}
	g.fishingDisarm(true)
	g.fishing.selected = false
	if !g.s.EnterInterior() {
		return false
	}
	g.resetInteriorUI()
	g.dir = r.At(-1, 0)
	return true
}
func (g *riverGame) leaveRiverInterior() bool {
	if !g.s.LeaveInterior() {
		return false
	}
	g.resetInteriorUI()
	g.follow.reset(g.s.Player)
	g.dir = r.At(1, 0)
	g.aim = r.Locate(g.s.Player).Add(1, 0)
	g.say("Đã ra sân nông trại.")
	return true
}
func (g *riverGame) updateInterior(f *riverSaveFrame) error {
	if f.handled {
		g.interruptInteriorInput()
		return nil
	}
	in := interiorInput()
	if g.help {
		closed := g.riverInteriorHelpFrame(in, g.riverInteriorCloseRuntime())
		g.runRiverMotionHelp(riverMotionInteriorHelp, closed || !in.focused)
		return nil
	}
	changed := g.stepInterior(in)
	if g.help {
		return nil
	}
	if changed {
		return f.save(g, true, false, false, g.writeRiverObserved)
	}
	if !g.interiorUI.build && !g.s.InTown() && g.s.InInterior() && in.focused && g.frame%3600 == 0 {
		return f.save(g, false, true, false, g.writeRiverObserved)
	}
	return nil
}
func (g *riverGame) interiorMovePlayer(in riverInteriorInput) {
	before := g.s.InteriorPosition()
	if in.dx != 0 || in.dy != 0 {
		g.dir = riverDirection(in.dx, in.dy)
	}
	speed := 1.75
	if in.run {
		speed = 2.9
	}
	v := world.Vec{X: in.dx, Y: in.dy}
	mag := math.Hypot(v.X, v.Y)
	target := v.Scale(speed / max(1., mag))
	accel := .35
	if target == (world.Vec{}) {
		accel = .48
	} else if g.velocity.X*target.X+g.velocity.Y*target.Y < 0 {
		accel = .62
	}
	delta := target.Sub(g.velocity)
	n := math.Hypot(delta.X, delta.Y)
	if n <= accel {
		g.velocity = target
	} else {
		g.velocity = g.velocity.Add(delta.Scale(accel / n))
	}
	g.s.MoveInterior(g.velocity.X, g.velocity.Y)
	after := g.s.InteriorPosition()
	if before.X == after.X {
		g.velocity.X = 0
	}
	if before.Y == after.Y {
		g.velocity.Y = 0
	}
	distance := math.Sqrt(world.Dist2(before, after))
	g.walk = distance > 0
	if g.walk {
		g.idle = 0
		g.stride = math.Mod(g.stride+distance, 63)
	} else {
		g.stride = 0
		g.idle = math.Mod(g.idle+1.0/60, 2)
	}
}
func (g *riverGame) stepInterior(in riverInteriorInput) bool {
	if !g.s.InInterior() {
		return false
	}
	if g.interiorUI.owner != g.s {
		g.resetInteriorUI()
	}
	defer g.refreshInteriorPreview()
	p := &g.interiorUI
	if g.help {
		g.velocity = world.Vec{}
		return false
	}
	if in.focused && !in.save && !g.saveExit.open && !p.build && p.ticket == nil && in.help {
		g.riverHelpFrame(true, false)
		g.interruptInteriorInput()
		return false
	}
	pointerMoved := p.mouseSeen && (absRiver(in.mx-p.mouseX) > 2 || absRiver(in.my-p.mouseY) > 2)
	p.mouseSeen = true
	p.mouseX, p.mouseY = in.mx, in.my
	if !in.focused {
		g.interruptInteriorInput()
		g.velocity = world.Vec{}
		return false
	}
	if g.saveExit.open || in.save {
		g.interruptInteriorInput()
		return false
	}
	if in.debug {
		g.toggleRiverCollision()
	}
	if p.ticket != nil {
		if in.cancel || in.build {
			g.interruptInteriorInput()
			p.message = "Đã hủy phiếu. Chưa đổi kho."
			return false
		}
		if in.left || in.right {
			p.confirm = in.right
			p.pressed = 0
			return false
		}
		if in.use || in.act {
			if p.confirm {
				return g.commitInteriorUI()
			}
			g.interruptInteriorInput()
			return false
		}
		return g.interiorPointer(in)
	}
	if in.build || in.cancel && p.build {
		g.interruptInteriorInput()
		p.moving = 0
		p.build = !p.build
		g.velocity = world.Vec{}
		if p.build {
			p.message = "Chọn đồ, chọn ô; xem trước rồi xác nhận."
		}
		return false
	}
	if !p.build {
		if in.act && g.s.NearInteriorExit() {
			return g.leaveRiverInterior()
		}
		if in.act {
			p.message = "Đến gần cửa ở phía dưới để ra ngoài."
			return false
		}
		if in.press || in.release {
			if g.interiorPointer(in) {
				return true
			}
			if g.help || p.build || p.pressed != 0 {
				return false
			}
		}
		g.advanceRiverFrame()
		g.interiorMovePlayer(in)
		return false
	}
	g.velocity = world.Vec{}
	if pointerMoved && in.dx == 0 && in.dy == 0 && p.pressed == 0 && !in.press && !in.release && interiorRoomBox.contains(in.mx, in.my) {
		p.cursor = [2]int{(in.mx - interiorScreenX) / interiorZoom / 4 * 4, (in.my - interiorScreenY) / interiorZoom / 4 * 4}
	}
	room := r.ActiveInteriorRoom()
	if room == nil {
		return false
	}
	if in.prev || in.next {
		delta := 1
		if in.prev {
			delta = -1
		}
		p.selected = max(0, min(len(room.Decor)-1, p.selected+delta))
		p.pressed = 0
		p.moving = 0
		return false
	}
	if in.up || in.down {
		actions := []int{interiorBuyButton, interiorPlaceButton, interiorMoveButton, interiorReclaimButton, interiorBackButton, interiorSaveButton}
		i := 0
		for k, a := range actions {
			if a == p.focus {
				i = k
				break
			}
		}
		delta := 1
		if in.up {
			delta = -1
		}
		p.focus = actions[(i+delta+len(actions))%len(actions)]
		p.pressed = 0
		return false
	}
	if in.buy {
		g.previewInteriorAction(interiorBuyButton)
		return false
	}
	if in.move {
		g.previewInteriorAction(interiorMoveButton)
		return false
	}
	if in.remove {
		g.previewInteriorAction(interiorReclaimButton)
		return false
	}
	if in.use || in.act {
		if p.moving != 0 {
			g.previewInteriorAction(interiorPlaceButton)
		} else {
			return g.activateInteriorButton(p.focus)
		}
		return false
	}
	if in.dx != 0 || in.dy != 0 {
		if p.repeat == 0 {
			dx, dy := 0, 0
			if in.dx > .3 {
				dx = 4
			} else if in.dx < -.3 {
				dx = -4
			}
			if in.dy > .3 {
				dy = 4
			} else if in.dy < -.3 {
				dy = -4
			}
			p.cursor = [2]int{max(0, min(room.Size[0]-4, p.cursor[0]+dx)), max(0, min(room.Size[1]-4, p.cursor[1]+dy))}
			p.repeat = 6
			p.pressed = 0
		} else {
			p.repeat--
		}
	} else {
		p.repeat = 0
	}
	return g.interiorPointer(in)
}
func (g *riverGame) interiorCursorPlacement() (r.InteriorPlacement, bool) {
	p := &g.interiorUI
	room := r.ActiveInteriorRoom()
	if room == nil {
		return r.InteriorPlacement{}, false
	}
	x, y := p.cursor[0], p.cursor[1]
	var pick r.InteriorPlacement
	depth := -1
	// Picking can use the visible frame (not its collision footprint) so
	// clicking a chair back is intuitive. Choose the front-most ground base
	// in exactly the same stable depth order as Draw.
	for _, o := range g.s.InteriorPlacements() {
		d, ok := room.Find(o.Decor)
		if !ok {
			continue
		}
		ax, ay := o.X-d.Art.Pivot[0], o.Y-d.Art.Pivot[1]
		if x < ax || x >= ax+d.Art.Source[2] || y < ay || y >= ay+d.Art.Source[3] {
			continue
		}
		f, ok := r.InteriorPlacementFoot(o)
		if !ok {
			continue
		}
		if f.Max.Y > depth || f.Max.Y == depth && o.ID > pick.ID {
			pick = o
			depth = f.Max.Y
		}
	}
	return pick, pick.ID != 0
}
func (g *riverGame) interiorPlacementRequest() r.InteriorRequest {
	p := &g.interiorUI
	room := r.ActiveInteriorRoom()
	if room == nil || len(room.Decor) == 0 {
		return r.InteriorRequest{}
	}
	d := room.Decor[p.selected]
	op := r.InteriorPlace
	if p.moving != 0 {
		for _, o := range g.s.InteriorPlacements() {
			if o.ID == p.moving {
				d, _ = room.Find(o.Decor)
				break
			}
		}
		op = r.InteriorMove
	}
	step := d.Step
	if step == 0 {
		return r.InteriorRequest{}
	}
	req := r.InteriorRequest{Operation: op, Decor: d.ID, X: p.cursor[0] / step * step, Y: p.cursor[1] / step * step}
	if p.moving != 0 {
		req.Decor = ""
		req.PlacementID = p.moving
	}
	return req
}
func (g *riverGame) previewInteriorAction(id int) {
	p := &g.interiorUI
	room := r.ActiveInteriorRoom()
	if room == nil {
		return
	}
	req := r.InteriorRequest{}
	switch id {
	case interiorBuyButton:
		req = r.InteriorRequest{Operation: r.InteriorBuy, Decor: room.Decor[p.selected].ID}
	case interiorPlaceButton:
		req = g.interiorPlacementRequest()
	case interiorMoveButton:
		o, ok := g.interiorCursorPlacement()
		if !ok {
			p.message = "Đặt con trỏ vào chân đồ cần di chuyển."
			return
		}
		p.moving = o.ID
		p.focus = interiorPlaceButton
		p.message = "Chọn vị trí mới · Space/A xem trước."
		return
	case interiorReclaimButton:
		o, ok := g.interiorCursorPlacement()
		if !ok {
			p.message = "Đặt con trỏ vào chân đồ cần thu hồi."
			return
		}
		req = r.InteriorRequest{Operation: r.InteriorReclaim, PlacementID: o.ID}
	default:
		return
	}
	ticket, err := g.s.PreviewInterior(req)
	if err != nil {
		p.message = interiorError(err)
		return
	}
	p.ticket = ticket
	p.confirm = false
	p.pressed = 0
	p.message = ""
}
func interiorError(err error) string {
	switch {
	case errors.Is(err, r.ErrInteriorBlocked):
		return "Đồ chắn lối đi/cửa hoặc điểm tương tác."
	case errors.Is(err, r.ErrInteriorInvalid):
		return "Vị trí trùng, sát tường, sai lưới hoặc không hợp lệ."
	case errors.Is(err, r.ErrInteriorStock):
		return "Kho nội thất thiếu đồ hoặc đã đầy."
	case errors.Is(err, r.ErrEconomyFunds):
		return "Không đủ xu mua nội thất."
	case errors.Is(err, r.ErrInteriorStale):
		return "Phiếu đã thay đổi. Xem lại trước khi xác nhận."
	}
	return "Chưa thể xử lý đồ nội thất."
}
func (g *riverGame) commitInteriorUI() bool {
	p := &g.interiorUI
	t := p.ticket
	p.ticket = nil
	p.confirm = false
	p.pressed = 0
	if t == nil {
		return false
	}
	_, err := g.s.CommitInterior(t)
	if err != nil {
		p.message = interiorError(err)
		return false
	}
	p.moving = 0
	p.message = "Đã cập nhật kho và vị trí."
	return true
}
func (g *riverGame) activateInteriorButton(id int) bool {
	p := &g.interiorUI
	switch id {
	case interiorBackButton:
		g.interruptInteriorInput()
		p.build = false
		p.moving = 0
	case interiorExitButton:
		if !g.leaveRiverInterior() {
			p.message = "Đến gần cửa để ra ngoài."
			return false
		}
		return true
	case interiorBuildButton:
		p.build = true
		p.focus = interiorPlaceButton
	case interiorSaveButton:
		return true
	case interiorHelpButton:
		if !p.build && p.ticket == nil {
			g.riverHelpFrame(true, false)
			g.interruptInteriorInput()
		}
	case interiorCancelQuote:
		g.interruptInteriorInput()
	case interiorAcceptQuote:
		return g.commitInteriorUI()
	default:
		g.previewInteriorAction(id)
	}
	return false
}
func (g *riverGame) interiorHit(x, y int) int {
	p := &g.interiorUI
	ids := []int{interiorExitButton, interiorBuildButton, interiorSaveButton, interiorHelpButton}
	if p.ticket != nil {
		ids = []int{interiorCancelQuote, interiorAcceptQuote}
	} else if p.build {
		ids = []int{interiorBuyButton, interiorPlaceButton, interiorMoveButton, interiorReclaimButton, interiorBackButton, interiorSaveButton}
		if room := r.ActiveInteriorRoom(); room != nil {
			for i := range room.Decor {
				if interiorItemBox(i).contains(x, y) {
					return interiorItemBase + i
				}
			}
		}
		if interiorRoomBox.contains(x, y) {
			return -1
		}
	}
	for _, id := range ids {
		if interiorActionBoxes[id].contains(x, y) {
			return id
		}
	}
	return 0
}
func (g *riverGame) interiorPointer(in riverInteriorInput) bool {
	p := &g.interiorUI
	hit := g.interiorHit(in.mx, in.my)
	if in.press {
		p.pressed = hit
		p.pressOwner = g.s
	}
	if !in.release {
		return false
	}
	armed, owner := p.pressed, p.pressOwner
	p.pressed = 0
	p.pressOwner = nil
	if owner != g.s || hit == 0 || hit != armed {
		return false
	}
	if hit == -1 {
		p.cursor = [2]int{(in.mx - interiorScreenX) / interiorZoom / 4 * 4, (in.my - interiorScreenY) / interiorZoom / 4 * 4}
		return false
	}
	if hit >= interiorItemBase {
		p.selected = hit - interiorItemBase
		p.moving = 0
		return false
	}
	return g.activateInteriorButton(hit)
}
func interiorQuoteSummary(q r.InteriorQuote) string {
	switch q.Request.Operation {
	case r.InteriorBuy:
		return fmt.Sprintf("Mua 1 món · %d xu · kho %d sang %d", q.Price, q.StockBefore, q.StockAfter)
	case r.InteriorPlace:
		return fmt.Sprintf("Đặt 1 món · kho %d sang %d", q.StockBefore, q.StockAfter)
	case r.InteriorMove:
		return "Di chuyển đồ · Không trừ xu hay vật liệu"
	case r.InteriorReclaim:
		return fmt.Sprintf("Thu hồi về kho · %d sang %d", q.StockBefore, q.StockAfter)
	}
	return ""
}

func (g *riverGame) refreshInteriorPreview() {
	if !g.s.InInterior() || !g.interiorUI.build {
		return
	}
	p := &g.interiorUI
	req := g.interiorPlacementRequest()
	seq := g.s.Economy.TransactionSeq
	if p.previewKnown && req == p.previewReq && seq == p.previewSeq {
		return
	}
	p.previewKnown, p.previewReq, p.previewSeq = true, req, seq
	q, err := g.s.PreviewInterior(req)
	p.previewOK = err == nil
	if err != nil {
		p.previewReason = interiorError(err)
	} else {
		p.previewReason = "Có thể đặt ở đây."
	}
	q.Cancel()
}

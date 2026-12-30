//go:build !js

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Device preference only. The offline profile remains in the normal
// UserConfigDir/CozyFarmGolang; online uses a separate fixed base and the
// existing versioned, observed, atomic River UI preference service.
const mmoMotionNamespace = "CozyFarmOnline"

func mmoMotionPreferenceAt(config string) riverMotionPreference {
	if !filepath.IsAbs(config) {
		return newNativeRiverMotionPreference("", false)
	}
	base := filepath.Join(config, mmoMotionNamespace)
	p := newNativeRiverMotionPreference(base, true)
	if p.write == nil {
		return p
	}
	write := p.write
	p.write = func(reduced bool) error {
		// Create the isolated namespace only on deliberate preference change.
		// Refuse symlink/non-directory ancestors; the save service additionally
		// protects the actual options file, observed revision and atomic write.
		for path := filepath.Clean(config); ; path = filepath.Dir(path) {
			i, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
				return errors.New("unsafe online preference location")
			}
			if path == filepath.Dir(path) {
				break
			}
		}
		root, err := os.OpenRoot(config)
		if err != nil {
			return err
		}
		defer root.Close()
		info, err := root.Lstat(mmoMotionNamespace)
		if errors.Is(err, os.ErrNotExist) {
			if x := root.Mkdir(mmoMotionNamespace, 0700); x != nil && !errors.Is(x, os.ErrExist) {
				return x
			}
			info, err = root.Lstat(mmoMotionNamespace)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe online preference directory")
		}
		return write(reduced)
	}
	return p
}
func nativeMMOMotionPreference() riverMotionPreference {
	config, err := os.UserConfigDir()
	if err != nil {
		return newNativeRiverMotionPreference("", false)
	}
	return mmoMotionPreferenceAt(config)
}

// Help scope describes only the currently verified mode and live connection.
// It authorizes no mutation, has no server payload and never retains a quote.
type mmoHelpScope struct {
	auth                   client.Auth
	mode                   string
	farm                   *client.FarmSocket
	town                   *client.TownConnection
	indoor                 *client.IndoorSocket
	connection, generation uint64
}
type mmoHelpUI struct {
	open, releaseBlocked, neutral bool
	scope                         mmoHelpScope
	viewport                      [2]int
	armed                         int
}
type mmoHelpInput struct {
	focused, ready, quiet bool
	viewport              [2]int
	press, release, down  bool
	hit                   int
	toggle, close         bool
}

const (
	mmoHelpToggle = 1 + iota
	mmoHelpClose
)

// Pure neutral/fresh edge gate. Held controls, focus loss, resize, drag-out,
// concurrent close/toggle and release after interruption cannot activate.
func (h *mmoHelpUI) step(in mmoHelpInput) int {
	if !h.open {
		return 0
	}
	if !in.focused || !in.ready || (h.viewport != ([2]int{}) && h.viewport != in.viewport) {
		h.neutral = false
		h.armed = 0
		h.viewport = in.viewport
		return 0
	}
	h.viewport = in.viewport
	if !h.neutral {
		if in.quiet && !in.press && !in.release && !in.down && !in.toggle && !in.close {
			h.neutral = true
		}
		return 0
	}
	if in.toggle || in.close {
		fire := 0
		if !in.press && !in.release && !in.down && h.armed == 0 && !(in.toggle && in.close) {
			if in.toggle {
				fire = mmoHelpToggle
			} else {
				fire = mmoHelpClose
			}
		}
		h.armed = 0
		h.neutral = false
		return fire
	}
	if in.press {
		h.armed = in.hit
	}
	if (in.down || in.release) && h.armed != in.hit {
		h.armed = 0
	}
	if in.release {
		fire := 0
		if h.armed != 0 && h.armed == in.hit {
			fire = h.armed
		}
		h.neutral = false
		h.armed = 0
		return fire
	}
	if !in.down {
		h.armed = 0
	}
	return 0
}
func (g *mmoShell) helpBlocksInput() bool {
	return g.helpUI.open || g.helpUI.releaseBlocked || g.systemMenu.blocks()
}
func (g *mmoShell) currentHelpScope() (mmoHelpScope, bool) {
	q := mmoHelpScope{auth: g.auth}
	if g.preview == nil || g.preview.s == nil || g.auth.AccessToken == "" || g.auth.Account.ID == "" || g.auth.FarmID == "" || g.loaded.Profile.Account != g.auth.Account || g.loaded.Profile.FarmID != g.auth.FarmID || g.loaded.Farm.FarmID != g.auth.FarmID || g.preview.s.InTown() || g.preview.s.InInterior() {
		return q, false
	}
	switch {
	case g.indoor.mode == "room" && g.town.mode == "":
		socket := g.indoor.socket
		if socket == nil {
			return q, false
		}
		l, ok := socket.Lease()
		p, live := socket.LatestPose()
		if !ok || !live || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID || l.Generation == 0 || l.Connection == 0 || p.Generation != l.Generation {
			return q, false
		}
		q.mode, q.indoor, q.connection, q.generation = "indoor", socket, l.Connection, l.Generation
	case g.town.mode == "town" && g.indoor.mode == "":
		t := &g.town
		if t.conn == nil || !t.hasFrame || t.frame.Generation != t.conn.Generation() || t.frame.Self.PublicActorID != t.joined.PublicActorID || t.frame.Snapshot.ChannelID != t.joined.ChannelID || !freshTownFrame(time.Now(), t.frame) {
			return q, false
		}
		lease, ok := t.conn.FishingModeLease()
		if !ok || lease.TownGeneration == 0 {
			return q, false
		}
		q.mode, q.town, q.connection, q.generation = "town", t.conn, t.conn.Generation(), lease.TownGeneration
	case g.town.mode == "" && g.indoor.mode == "":
		socket := g.movement.socket
		if socket == nil {
			return q, false
		}
		l, ok := socket.CadenceLease()
		p, live := socket.LatestPose()
		if !ok || !live || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID || l.Connection == 0 || l.Generation == 0 || p.Generation != l.Generation {
			return q, false
		}
		q.mode, q.farm, q.connection, q.generation = "farm", socket, l.Connection, l.Generation
	default:
		return q, false
	}
	return q, true
}
func (g *mmoShell) canOpenMMOHelp() bool {
	_, req := g.unresolved[g.commandOwner()]
	_, indoorReq := g.indoorUnresolved()
	if g.helpBlocksInput() || g.pending != nil || g.inputFocusBlocked || g.commands.busy || g.commands.retry != nil || req || indoorReq || g.cadencePending() || g.cadenceVisualActive() || g.refillAnomalyLocked() || g.fishingLocked() || g.shipping.open || g.shipping.armed || g.building.open || g.building.review != nil || g.building.source != nil || g.building.specialSource != nil || g.productive.open || g.journal.ui.open || g.journal.read != nil || g.farmMap.phase != "" || g.townShop.open || g.townMarket.open || g.townMarket.read != nil || g.indoor.build.panel.build || g.indoor.build.review != nil || g.town.panel != nil && g.town.panel.open {
		return false
	}
	_, ok := g.currentHelpScope()
	return ok && !g.preview.fishingModal() && !g.preview.fishing.selected && !g.preview.fishingOtherModal()
}
func (g *mmoShell) beginMMOHelp() bool {
	if !g.canOpenMMOHelp() {
		return false
	}
	q, ok := g.currentHelpScope()
	if !ok {
		return false
	}
	g.clearMMOFarmView()
	g.helpUI = mmoHelpUI{open: true, scope: q}
	g.stopMMOHelpMode()
	return true
}
func (g *mmoShell) stopMMOHelpMode() {
	// Keep actual connection heartbeats alive, not local animation/time or
	// movement-triggered GETs. Normal full reconcile resumes after closing.
	if socket := g.movement.socket; socket != nil {
		socket.SetDirection(protocol.DirectionStop)
		if p, ok := socket.LatestPose(); ok {
			g.acceptFarmPose(p)
		}
	}
	g.farmNeutral = true
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	if g.town.mode == "town" {
		g.pollTownStream()
	}
	if g.indoor.socket != nil {
		g.indoor.socket.SetDirection(protocol.DirectionStop)
	}
	g.indoor.neutral = true
}
func (g *mmoShell) closeMMOHelp() {
	if g.helpUI.open {
		g.stopMMOHelpMode()
		g.helpUI = mmoHelpUI{releaseBlocked: true}
		g.clearMMOFarmView()
	}
}
func (g *mmoShell) toggleMMOMotion() {
	if !g.helpUI.open || g.ui == nil {
		return
	}
	g.helpMotion.reduced = g.ui.reduced
	g.helpMotion.toggle()
	g.ui.reduced = g.helpMotion.reduced
	if g.preview != nil {
		g.preview.applyRiverMotion(&g.helpMotion)
	}
	if g.cachedPreview != nil && g.cachedPreview != g.preview {
		g.cachedPreview.applyRiverMotion(&g.helpMotion)
	}
}

var mmoHelpMotionBox = box{220, 545, 410, 58}
var mmoHelpCloseBox = box{650, 545, 410, 58}

func mmoHelpRuntimeInput(ready bool) mmoHelpInput {
	x, y := e.CursorPosition()
	w, h := e.WindowSize()
	hit := 0
	if mmoHelpMotionBox.contains(x, y) {
		hit = mmoHelpToggle
	}
	if mmoHelpCloseBox.contains(x, y) {
		hit = mmoHelpClose
	}
	press, release := inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft)
	down := e.IsMouseButtonPressed(e.MouseButtonLeft)
	quiet := len(inpututil.AppendPressedKeys(nil)) == 0 && len(inpututil.AppendJustReleasedKeys(nil)) == 0 && !down && !press && !release && !e.IsMouseButtonPressed(e.MouseButtonRight)
	toggles, closes := 0, 0
	if inpututil.IsKeyJustPressed(e.KeyF7) {
		toggles++
	}
	if inpututil.IsKeyJustPressed(e.KeyF1) {
		closes++
	}
	if inpututil.IsKeyJustPressed(e.KeyEscape) {
		closes++
	}
	for _, b := range []e.MouseButton{e.MouseButtonRight, e.MouseButtonMiddle} {
		if e.IsMouseButtonPressed(b) || inpututil.IsMouseButtonJustReleased(b) {
			quiet = false
		}
	}
	for _, pad := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(pad) {
			continue
		}
		for _, b := range []e.StandardGamepadButton{e.StandardGamepadButtonRightBottom, e.StandardGamepadButtonRightRight, e.StandardGamepadButtonRightLeft, e.StandardGamepadButtonRightTop, e.StandardGamepadButtonLeftTop, e.StandardGamepadButtonLeftBottom, e.StandardGamepadButtonLeftLeft, e.StandardGamepadButtonLeftRight, e.StandardGamepadButtonFrontTopLeft, e.StandardGamepadButtonFrontTopRight, e.StandardGamepadButtonFrontBottomLeft, e.StandardGamepadButtonFrontBottomRight, e.StandardGamepadButtonLeftStick, e.StandardGamepadButtonRightStick, e.StandardGamepadButtonCenterLeft, e.StandardGamepadButtonCenterRight} {
			if e.IsStandardGamepadButtonPressed(pad, b) || inpututil.IsStandardGamepadButtonJustReleased(pad, b) {
				quiet = false
			}
		}
		if ax := e.StandardGamepadAxisValue(pad, e.StandardGamepadAxisLeftStickHorizontal); ax > .25 || ax < -.25 {
			quiet = false
		}
		if ay := e.StandardGamepadAxisValue(pad, e.StandardGamepadAxisLeftStickVertical); ay > .25 || ay < -.25 {
			quiet = false
		}
		if inpututil.IsStandardGamepadButtonJustPressed(pad, e.StandardGamepadButtonRightBottom) {
			toggles++
		}
		if inpututil.IsStandardGamepadButtonJustPressed(pad, e.StandardGamepadButtonRightRight) || inpututil.IsStandardGamepadButtonJustPressed(pad, e.StandardGamepadButtonRightStick) {
			closes++
		}
	}
	return mmoHelpInput{focused: e.IsFocused(), ready: ready, quiet: quiet, viewport: [2]int{w, h}, press: press, release: release, down: down, hit: hit, toggle: toggles > 0 || closes > 1, close: closes > 0 || toggles > 1}
}
func mmoHelpOpenEdge() bool {
	return inpututil.IsKeyJustPressed(e.KeyF1) || farmPadTap(e.StandardGamepadButtonRightStick)
}
func (g *mmoShell) updateMMOHelp(ready bool) bool {
	h := &g.helpUI
	if !h.open && !h.releaseBlocked {
		if ready && mmoHelpOpenEdge() && g.beginMMOHelp() {
			return true
		}
		return false
	}
	in := mmoHelpRuntimeInput(ready)
	if h.releaseBlocked {
		g.stopMMOHelpMode()
		if in.focused && in.ready && in.quiet {
			h.releaseBlocked = false
		}
		return true
	}
	g.stopMMOHelpMode()
	q, ok := g.currentHelpScope()
	if !ok || q != h.scope {
		g.closeMMOHelp()
		return true
	}
	switch h.step(in) {
	case mmoHelpToggle:
		g.toggleMMOMotion()
	case mmoHelpClose:
		g.closeMMOHelp()
	}
	return true
}

type mmoHelpLine struct{ key, text string }

func mmoHelpContent(mode string) (string, []mmoHelpLine) {
	switch mode {
	case "town":
		return "Phố chung", []mmoHelpLine{
			{"WASD / mũi tên", "Di chuyển trong kênh đang kết nối."},
			{"E tại quầy", "Liên: hạt giống/cây; Hải: nông sản; Sơn: nâng cấp công cụ."},
			{"E tại điểm phục vụ", "Quầy của bạn, hội chợ, đơn cư dân, bếp và vườn cộng đồng."},
			{"F3", "Sổ nhật ký: bộ sưu tập, cư dân và nhiệm vụ."},
			{"F", "Câu cá tại vị trí hợp lệ; theo hướng dẫn trạng thái câu."},
			{"F6", "Chọn kênh phố khác. E tại cổng: về trang trại."},
			{"Tự kết nối / Esc", "Mất kết nối sẽ tự xác minh lệnh cũ; Esc mở menu, xác nhận riêng để đăng xuất."},
		}
	case "indoor":
		return "Trong nhà", []mmoHelpLine{
			{"WASD / cần trái", "Di chuyển trong phòng đã được server xác nhận."},
			{"B / Y", "Mở trang trí nội thất."},
			{"P / M / R", "Nhận đồ, chọn di chuyển hoặc thu hồi trong bảng trang trí."},
			{"Z / X", "Đổi mục nội thất; bấm ô hợp lệ để xem trước."},
			{"Enter / A", "Xác nhận phiếu; chọn Hủy để không đổi dữ liệu."},
			{"E / X tại cửa", "Trở ra sân nông trại khi đã đứng yên."},
			{"Tự kết nối / Esc", "Tự xác minh phòng hoặc lệnh cũ; Esc mở menu, xác nhận riêng để đăng xuất."},
		}
	default:
		return "Nông trại riêng", []mmoHelpLine{
			{"WASD / mũi tên", "Di chuyển; dừng trước khi thực hiện thao tác."},
			{"1–5 / C", "Gieo, tưới, thu hoạch, cuốc, dọn; C đổi hạt giống."},
			{"Chuột", "Chọn ô trong tầm với; giữ/thả theo hướng dẫn công cụ."},
			{"I / F2 / B", "Túi cá nhân và kho / giao hàng, nông vụ / xây và thu hồi."},
			{"E tại công trình", "Chuồng, tổ ong, kho, silo, trạm, châm bình hoặc vào nhà."},
			{"F3 / F4", "Sổ nhật ký / bản đồ, điểm ghim và ảnh JPEG toàn nông trại."},
			{"F / F6 tại cổng", "Câu cá ở vị trí hợp lệ / chọn kênh phố chung."},
			{"Tự kết nối / Esc", "Tự xác minh tiến trình và lệnh cũ; Esc mở menu, xác nhận riêng để đăng xuất."},
		}
	}
}

// The help sheet shares the approved Mộc & Lá 9-slice atlas. Keep the
// actual hitboxes and input/recovery bindings in the existing help controller.
func (g *mmoShell) drawMMOHelp(dst *e.Image) bool {
	if !g.helpUI.open || g.ui == nil {
		return false
	}
	dst.Fill(mocLaBack)
	panel := box{128, 58, 1024, 600}
	mocLaDraw(dst, "panel_paper", panel)
	mocLaDraw(dst, "panel_forest", box{144, 74, 992, 50})
	title, lines := mmoHelpContent(g.helpUI.scope.mode)
	g.ui.center(dst, 640, 76, "TRỢ GIÚP ONLINE · "+title, 28, mocLaCream)
	g.ui.fitLabel(dst, 175, 130, 930, "Server giữ tiến trình và đồng hồ; mở trợ giúp không dừng thời gian ngoài đời.", 19, mocLaInk)
	for i, v := range lines {
		y := 166 + i*42
		key := box{170, y, 250, 36}
		mocLaDrawScale(dst, "keycap", key, 1)
		g.ui.fitLabel(dst, float64(key.x+12), mocLaLabelY(key, 20), float64(key.w-24), v.key, 20, mocLaInk)
		if i%2 == 0 {
			fill(dst, 432, float64(y+2), 681, 32, rgb{230, 220, 188, 255})
		}
		g.ui.fitLabel(dst, 443, float64(y+7), 660, v.text, 19, mocLaInk)
	}
	fill(dst, 174, 524, 932, 2, mocLaMuted)
	p := &g.helpMotion
	g.drawMocLaHelpButton(dst, mmoHelpMotionBox, p.label()+" · F7 / A", p.reduced, g.helpUI.armed == mmoHelpToggle)
	g.drawMocLaHelpButton(dst, mmoHelpCloseBox, "Đóng · F1 / Esc / B / R3", true, g.helpUI.armed == mmoHelpClose)
	status := p.status
	if status == "" {
		status = "Tùy chọn hiển thị riêng trên thiết bị."
	}
	g.ui.fitLabel(dst, 181, 615, 918, fmt.Sprintf("%s · Chỉ thay đổi hiệu ứng hình ảnh, không đổi thưởng hay tiến trình.", status), 16, mocLaInk)
	return true
}

func (g *mmoShell) drawMocLaHelpButton(dst *e.Image, b box, label string, primary, armed bool) {
	x, y := e.CursorPosition()
	fg := mocLaButton(dst, b, primary, true, false, b.contains(x, y))
	if armed {
		mocLaDraw(dst, "button_pressed", b)
		fg = mocLaCream
	}
	g.ui.center(dst, float64(b.x+b.w/2), mocLaLabelY(b, 23), label, 23, fg)
}

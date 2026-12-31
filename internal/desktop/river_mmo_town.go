package desktop

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/townclient"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// A nil presentation is the regular offline mode. The future M3 adapter
// installs this only after authenticated town access. No transport, credential
// or durable state is owned by the renderer. Callback results must be marshaled
// back to the game thread; epoch and WS generation prevent stale results.
type riverMMOTown struct {
	streamEpoch   uint64 // active generation, 0 means none
	peers         *townclient.Buffer
	channels      townclient.Selector
	clock         func() time.Time
	join          func(epoch uint64, channel string)
	refresh       func()
	open, loading bool
	page, focus   int
	press         string
}

func newRiverMMOTown(width, height float64, clock func() time.Time) *riverMMOTown {
	if clock == nil {
		clock = time.Now
	}
	return &riverMMOTown{peers: townclient.NewBuffer(width, height), clock: clock, focus: -1}
}

func (m *riverMMOTown) channelsResponse(v protocol.ChannelsResponse) error {
	m.loading = false
	if err := m.channels.SetResponse(v); err != nil {
		m.channels.ListFailed("INVALID_CHANNEL_LIST")
		return err
	}
	return nil
}
func (m *riverMMOTown) channelsError(code string) {
	m.loading = false
	if code != "UNAUTHENTICATED" {
		code = "LIST_UNAVAILABLE"
	}
	m.channels.ListFailed(code)
}
func (m *riverMMOTown) refreshChannels() {
	if !m.loading && m.refresh != nil {
		m.loading = true
		m.refresh()
	}
}

func (m *riverMMOTown) leave() {
	m.peers.Leave()
	m.streamEpoch = 0
	m.channels.Disconnect()
	m.open = false
	m.loading = false
	m.press = ""
	m.focus = -1
	m.page = 0
}

// Call from the game thread on the accepted WS generation only.
func (m *riverMMOTown) joined(epoch uint64, channel, self, code string) bool {
	if code == "" && self == "" {
		code = "INVALID_RESPONSE"
	}
	if !m.channels.CompleteJoin(epoch, channel, code) {
		return false
	}
	if code == "" {
		if err := m.peers.Join(channel, self); err != nil {
			m.leave()
			m.open = true
			return false
		}
		m.streamEpoch = epoch
	}
	return true
}

// acceptSnapshot is called only by the game thread after dispatching a WS
// message. A stale old connection cannot resurrect avatars after a rejoin.
func (m *riverMMOTown) acceptSnapshot(generation uint64, snapshot protocol.TownSnapshot, received time.Time) (bool, error) {
	if generation == 0 || generation != m.streamEpoch {
		return false, nil
	}
	return m.peers.ApplySnapshot(snapshot, received)
}

func (g *riverGame) mmoTownPoses() []townclient.Pose {
	scene := g.renderState()
	if g.renderTown() == nil || scene == nil || !scene.InTown() {
		return nil
	}
	return g.renderTown().peers.Poses(g.renderTown().clock())
}

func mmoTownLayers(layers []townLayer, peers []townclient.Pose, ox, oy int) []townLayer {
	for i, p := range peers {
		// Use sprite footprint/camera margin, not the nameplate, for culling.
		if p.X < float64(ox-64) || p.X > float64(ox+704) || p.Y < float64(oy-64) || p.Y > float64(oy+424) {
			continue
		}
		layers = append(layers, townLayer{y: int(math.Round(p.Y)), index: i, remote: true})
	}
	sort.SliceStable(layers, func(i, j int) bool {
		a, b := layers[i], layers[j]
		if a.y != b.y {
			return a.y < b.y
		}
		rank := func(l townLayer) int {
			if l.player {
				return 3
			}
			if l.remote {
				return 2
			}
			if l.yard {
				return 1
			}
			return 0
		}
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if a.remote && b.remote {
			return peers[a.index].ID < peers[b.index].ID
		}
		return false
	})
	return layers
}

func mmoFacing(dir string) int {
	switch protocol.Direction(dir).CardinalFacing() {
	case protocol.DirectionUp:
		return farm.North
	case protocol.DirectionLeft:
		return farm.West
	case protocol.DirectionRight:
		return farm.East
	default:
		return farm.South
	}
}

func (g *riverGame) drawMMOTownActor(dst *e.Image, p townclient.Pose, ox, oy int) {
	x, y := math.Round(p.X)-float64(ox), math.Round(p.Y)-float64(oy)
	walk, elapsed := p.Motion == "walk", p.AnimationSeconds
	if g.ui.reduced {
		walk = false
		elapsed = 0
	}
	// The default player art is the same validated existing actor atlas. No
	// network-provided filename or path is allowed, and no new art is loaded.
	if !g.actors.DrawPlayer(dst, x, y, 1, mmoFacing(p.Facing), walk, elapsed) {
		// Slim installations may lack licensed art. Match the basic player
		// marker rather than rendering a missing texture or reading another path.
		fill(dst, x-3, y-12, 6, 10, farmGreen)
		fill(dst, x-2, y-16, 4, 4, farmCream)
	}
}

type mmoNameplate struct {
	id, name string
	b        box
}

func mmoOverlap(a, b box) bool {
	return a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y
}
func mmoTrimName(name string, width float64, measure func(string) float64) string {
	if measure(name) <= width {
		return name
	}
	runes := []rune(name)
	for len(runes) > 0 {
		for len(runes) > 0 && unicode.IsMark(runes[len(runes)-1]) {
			runes = runes[:len(runes)-1]
		}
		if len(runes) > 0 {
			runes = runes[:len(runes)-1]
		}
		// Drop dangling combining marks at the truncation boundary.
		t := string(runes) + "…"
		if measure(t) <= width {
			return t
		}
	}
	return "…"
}
func layoutMMONameplates(peers []townclient.Pose, cam riverCamera, avoid []box, measure func(string) float64) []mmoNameplate {
	ordered := append([]townclient.Pose(nil), peers...)
	// Actual default atlas envelope: x25..39/y19..41 in 64px frame,
	// foot (32,41), native scale 2x. Reserve every avatar body,
	// including local player, so a remote label cannot cover a face.
	blockedBodies := append([]box(nil), avoid...)
	blockedBodies = append(blockedBodies, box{cam.px - cam.x - 16, cam.py - cam.y - 46, 32, 48})
	for _, p := range peers {
		x, y := int(math.Round(p.X))*2-cam.x, int(math.Round(p.Y))*2-cam.y
		blockedBodies = append(blockedBodies, box{x - 16, y - 46, 32, 48})
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		dist := func(p townclient.Pose) float64 {
			dx, dy := p.X*2-float64(cam.px), p.Y*2-float64(cam.py)
			return dx*dx + dy*dy
		}
		a, b := dist(ordered[i]), dist(ordered[j])
		if a != b {
			return a < b
		}
		return ordered[i].ID < ordered[j].ID
	})
	out := make([]mmoNameplate, 0, len(peers))
	for _, p := range ordered {
		x, y := int(math.Round(p.X))*2-cam.x, int(math.Round(p.Y))*2-cam.y
		name := mmoTrimName(p.Name, 158, measure)
		w := max(58, int(math.Ceil(measure(name)))+18)
		b := box{x - w/2, y - 76, w, 26}
		// Leave the top status and bottom action strips clear. Omit a tag
		// rather than detaching it from the avatar or overlapping another one.
		if b.x < 12 || b.x+b.w > 1268 || b.y < 95 || b.y+b.h > 615 {
			continue
		}
		blocked := false
		for _, v := range blockedBodies {
			if mmoOverlap(b, v) {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		for _, v := range out {
			if mmoOverlap(b, v.b) {
				blocked = true
				break
			}
		}
		if !blocked {
			out = append(out, mmoNameplate{id: p.ID, name: name, b: b})
		}
	}
	return out
}
func (g *riverGame) drawMMONameplates(dst *e.Image, cam riverCamera, peers []townclient.Pose, life r.TownLifeFrame, town *c.TownSpec) {
	if len(peers) == 0 || g.townModalOpen() {
		return
	}
	avoid := []box{mmoChannelHUD}
	fishing, fishingActive := g.fishingVisualBounds(cam)
	if fishingActive {
		avoid = append(avoid, fishing, fishReelHUD)
	}
	if town != nil {
		for _, f := range town.Fixtures {
			if f.Approach == nil || (f.Service != "seed_shop" && f.Service != "produce_market" && f.Service != "talk" && f.Service != "blacksmith") {
				continue
			}
			im, shift := g.townFrame(f.Sprite)
			if im == nil {
				continue
			}
			x, y := townProject(cam, townPt(f.Cell))
			x += float64(2 * shift.X)
			y += float64(2 * shift.Y)
			ly := y + 16 - 2*float64(im.Bounds().Dy()) - 30
			if ly < 89 {
				ly = y + 53
			}
			w := min(185., g.ui.measure(f.Name, 15)+24)
			avoid = append(avoid, box{int(math.Round(x - w/2)), int(ly), int(math.Ceil(w)) + 2, 29})
		}
	}
	for _, a := range life.Actors[:life.Count] {
		if a.Line == "" {
			continue
		}
		px, py := 2*math.Round(a.Pos.X)-float64(cam.x), 2*math.Round(a.Pos.Y)-float64(cam.y)
		if x, y, w, ok := townFishingBubbleBox(px, py, g.ui.measure(a.Line, 17), fishing, fishingActive); ok {
			avoid = append(avoid, box{int(x), int(y), int(w) + 2, 43})
		}
	}
	for _, p := range layoutMMONameplates(peers, cam, avoid, func(s string) float64 { return g.ui.measure(s, 17) }) {
		b := p.b
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		fill(dst, x+1, y+2, w, h, rgb{23, 38, 32, 125})
		fill(dst, x, y, w, h, rgb{38, 60, 50, 240})
		fill(dst, x+2, y+2, w-4, h-4, rgb{57, 83, 67, 245})
		g.ui.center(dst, x+w/2, y+3, p.name, 17, farmCream)
	}
}

// Center the channel button in the available top-row gap: the town title
// ends at x=288 and F2 begins at x=748. Draw and hit testing share this box.
var mmoChannelHUD = box{388, 21, 260, 44}

func (g *riverGame) mmoChannelHUDHit(x, y int) bool {
	return g.mmoTown != nil && mmoChannelHUD.contains(x, y)
}

var mmoChannelClose = box{860, 100, 116, 44}
var mmoChannelPrev = box{304, 536, 118, 42}
var mmoChannelNext = box{858, 536, 118, 42}
var mmoChannelRefresh = box{496, 536, 288, 42}

const mmoChannelRows = 6

func mmoChannelRow(i int) box { return box{304, 190 + 54*i, 672, 48} }
func (m *riverMMOTown) pageRows() ([]townclient.Channel, int) {
	all := m.channels.Channels()
	pages := max(1, (len(all)+mmoChannelRows-1)/mmoChannelRows)
	m.page = max(0, min(m.page, pages-1))
	start := m.page * mmoChannelRows
	rows := all[start:min(len(all), start+mmoChannelRows)]
	if m.focus >= len(rows) {
		m.focus = -1
	}
	return rows, pages
}
func mmoChannelStatus(s string) string {
	switch s {
	case "CHANNEL_FULL":
		return "Kênh vừa đủ người. Hãy chọn kênh khác."
	case "DISCONNECTED":
		return "Mất kết nối. Hãy chọn lại kênh."
	case "UNAUTHENTICATED":
		return "Phiên hết hạn. Cần đăng nhập lại."
	case "LIST_UNAVAILABLE", "INVALID_CHANNEL_LIST":
		return "Không tải được danh sách kênh. Hãy làm mới."
	case "":
		return ""
	default:
		return "Không thể vào kênh. Vui lòng thử lại."
	}
}
func (g *riverGame) drawMMOTownHUD(dst *e.Image) {
	if g.renderTown() == nil {
		return
	}
	m := g.renderTown()
	label := "Chọn kênh"
	if c := m.channels.Current(); c != "" {
		name := strings.TrimPrefix(c, "town-")
		label = "Kênh " + name
		for _, v := range m.channels.Channels() {
			if v.ID == c {
				label = fmt.Sprintf("Kênh %s · %d/%d", name, v.Online, v.Capacity)
				break
			}
		}
	}
	b := mmoChannelHUD
	mocLaDraw(dst, "panel_forest", b)
	g.ui.label(dst, float64(b.x+12), float64(b.y+11), "F6", 17, townSeed)
	label = mmoTrimName(label, 190, func(s string) float64 { return g.ui.measure(s, 21) })
	g.ui.label(dst, float64(b.x+57), float64(b.y+10), label, 21, farmCream)
}
func (g *riverGame) drawMMOChannelPanel(dst *e.Image) {
	m := g.renderTown()
	if m == nil || !m.open {
		return
	}
	u := g.ui
	rows, pages := m.pageRows()
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 168})
	mocLaDraw(dst, "panel_paper", box{280, 78, 720, 564})
	mocLaDraw(dst, "panel_forest", box{292, 90, 696, 68})
	u.label(dst, 310, 107, "Kênh phố chung", 30, farmCream)
	drawBtn := func(b box, label string, enabled bool) {
		x, y := e.CursorPosition()
		fg := mocLaButton(dst, b, true, enabled, false, b.contains(x, y))
		u.center(dst, float64(b.x+b.w/2), mocLaLabelY(b, 18), label, 18, fg)
	}
	drawBtn(mmoChannelClose, "Đóng · Esc", true)
	u.label(dst, 310, 166, "KÊNH", 14, bark)
	u.label(dst, 717, 166, "ONLINE", 14, bark)
	for i, c := range rows {
		b := mmoChannelRow(i)
		full, current, pending := c.Online == c.Capacity, c.ID == m.channels.Current(), c.ID == m.channels.Pending()
		row := "slot_normal"
		if current {
			row = "slot_selected"
		}
		mocLaDrawScale(dst, row, b, 1)
		// The current channel uses the amber selected fill; navigation focus
		// adds a separate dark-green inset instead of replacing selection.
		if m.focus == i {
			border(dst, float64(b.x+4), float64(b.y+3), float64(b.w-9), float64(b.h-8), 2, invGreen)
		}
		name := mmoTrimName(c.ID, 330, func(s string) float64 { return u.measure(s, 20) })
		u.label(dst, float64(b.x+14), float64(b.y+11), name, 20, bark)
		u.center(dst, 757, float64(b.y+11), fmt.Sprintf("%d / %d", c.Online, c.Capacity), 20, bark)
		button := box{b.x + b.w - 146, b.y + 5, 136, 38}
		caption, enabled := "Vào kênh", m.channels.Pending() == "" && !full && !current
		switch {
		case pending:
			caption = "Đang vào…"
		case current:
			caption = "Đang ở đây"
		case full:
			caption = "Đã đầy"
		}
		drawBtn(button, caption, enabled)
	}
	if len(rows) == 0 {
		label := "Chưa nhận được danh sách kênh."
		if m.loading {
			label = "Đang tải danh sách kênh…"
		}
		u.center(dst, 640, 300, label, 22, bark)
	}
	drawBtn(mmoChannelPrev, "‹ Trước", m.page > 0)
	drawBtn(mmoChannelNext, "Tiếp ›", m.page+1 < pages)
	drawBtn(mmoChannelRefresh, fmt.Sprintf("Làm mới · %d/%d", m.page+1, pages), m.channels.Pending() == "" && !m.loading)
	msg := mmoChannelStatus(m.channels.Message())
	if m.channels.Pending() != "" {
		msg = "Đang kết nối tới kênh đã chọn…"
	}
	if msg == "" {
		msg = "Mỗi kênh tối đa 50 người. Chọn một kênh để vào phố."
	}
	u.fitLabel(dst, 312, 598, 656, msg, 18, bark)
}

// The shared offline adapter may run without a native MMO input frame.
func (g *riverGame) tickMMOTown() bool {
	if g.mmoTown == nil {
		return false
	}
	x, y := e.CursorPosition()
	return g.stepChannelPanel(g.mmoTown, channelPanelInput{
		focused: e.IsFocused(), x: x, y: y, tap: inpututil.IsKeyJustPressed,
		press:   inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft),
		release: inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft),
		held:    e.IsMouseButtonPressed(e.MouseButtonLeft),
	})
}

type channelPanelInput struct {
	focused, press, release, held bool
	x, y                          int
	tap                           func(e.Key) bool
}

func (g *riverGame) stepChannelPanel(m *riverMMOTown, in channelPanelInput) bool {
	if m == nil {
		return false
	}
	if !in.focused {
		m.press = ""
		return m.open
	}
	x, y, key := in.x, in.y, in.tap
	if !m.open {
		if !g.townModalOpen() && key(e.KeyF6) {
			m.open = true
			m.focus = -1
			m.press = ""
			m.refreshChannels()
			return true
		}
		if !g.townModalOpen() && mmoChannelHUD.contains(x, y) {
			if in.press {
				m.press = "open"
				g.townUI.pressed = 0
				return true
			}
			if in.release && m.press == "open" {
				m.press = ""
				m.open = true
				m.refreshChannels()
				return true
			}
			if m.press == "open" && in.held {
				return true
			}
		}
		m.press = ""
		return false
	}
	g.velocity = world.Vec{}
	rows, pages := m.pageRows()
	if key(e.KeyEscape) || key(e.KeyF6) {
		m.open = false
		m.press = ""
		return true
	}
	if key(e.KeyArrowDown) && len(rows) > 0 {
		m.focus = (m.focus + 1) % len(rows)
	}
	if key(e.KeyArrowUp) && len(rows) > 0 {
		if m.focus <= 0 {
			m.focus = len(rows) - 1
		} else {
			m.focus--
		}
	}
	hit := ""
	switch {
	case mmoChannelClose.contains(x, y):
		hit = "close"
	case mmoChannelPrev.contains(x, y):
		hit = "prev"
	case mmoChannelNext.contains(x, y):
		hit = "next"
	case mmoChannelRefresh.contains(x, y):
		hit = "refresh"
	default:
		for i, c := range rows {
			if mmoChannelRow(i).contains(x, y) {
				hit = "join:" + c.ID
				break
			}
		}
	}
	action := ""
	if key(e.KeyPageUp) {
		action = "prev"
	}
	if key(e.KeyPageDown) {
		action = "next"
	}
	if key(e.KeyEnter) && m.focus >= 0 && m.focus < len(rows) {
		action = "join:" + rows[m.focus].ID
	}
	if in.press {
		m.press = hit
	}
	if in.release {
		if hit == m.press {
			action = hit
		}
		m.press = ""
	}
	switch action {
	case "close":
		m.open = false
	case "prev":
		if m.page > 0 {
			m.page--
			m.focus = -1
		}
	case "next":
		if m.page+1 < pages {
			m.page++
			m.focus = -1
		}
	case "refresh":
		if m.channels.Pending() == "" {
			m.refreshChannels()
		}
	default:
		for _, c := range rows {
			if action == "join:"+c.ID && m.join != nil {
				if n, err := m.channels.BeginJoin(c.ID); err == nil {
					m.join(n, c.ID)
				}
				break
			}
		}
	}
	return true
}

package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// The Nature group is enabled only for the four authored, locally loaded
// approved crops. An absent, transparent or identical placeholder never counts.
// The fixture registration is checked as well as the PNG, without copying art.
type collectionNatureAsset struct {
	fixture, sprite, path string
	cell                  [2]int
	source                [4]int
}

var collectionNatureAssets = [...]collectionNatureAsset{
	{"central-cluster-a", "town.pink-bells", "Outdoor decoration/Flowers.png", [2]int{19, 18}, [4]int{0, 96, 16, 16}},
	{"central-cluster-b", "town.blue-spikes", "Outdoor decoration/Flowers.png", [2]int{19, 29}, [4]int{64, 64, 16, 16}},
	{"meadow-gold", "town.gold-blooms", "Outdoor decoration/Flowers.png", [2]int{19, 11}, [4]int{48, 64, 16, 16}},
	{"garden-butterfly", "town.garden-butterfly", "Animals/Butterfly/Butterfly.png", [2]int{19, 11}, [4]int{0, 16, 8, 8}},
}

func collectionCropVisible(im *image.NRGBA) bool {
	if im == nil {
		return false
	}
	for y := 0; y < im.Bounds().Dy(); y++ {
		for x := 0; x < im.Bounds().Dx(); x++ {
			if im.NRGBAAt(x, y).A > 0 {
				return true
			}
		}
	}
	return false
}
func collectionNativeAssetsReady(root *os.Root, t *rc.TownSpec) bool {
	if root == nil || t == nil {
		return false
	}
	var flowers [][]byte
	for _, spec := range collectionNatureAssets {
		found := false
		for _, f := range t.Fixtures {
			if f.ID == spec.fixture {
				found = f.Sprite == spec.sprite && f.Cell == spec.cell && f.Solid == ([4]int{}) && f.Approach == nil && f.Service == "none"
				break
			}
		}
		if !found {
			return false
		}
		var art *rc.TownArt
		for i := range t.Art {
			if t.Art[i].ID == spec.sprite {
				art = &t.Art[i]
				break
			}
		}
		if art == nil || art.Asset != spec.path || art.Source != spec.source || len(art.Solids) != 0 {
			return false
		}
		im := townSourceRegion(root, art.Asset, art.Source)
		if !collectionCropVisible(im) {
			return false
		}
		if spec.fixture == "garden-butterfly" {
			a := art.Loop
			if a == nil || a.Asset != spec.path || a.Source != spec.source || a.Frames != 2 || a.Stride != ([2]int{8, 0}) || a.HoldTicks != 9 || a.VisibleMinutes == nil || *a.VisibleMinutes != ([2]int{420, 1080}) {
				return false
			}
			next := townSourceRegion(root, a.Asset, a.Frame(1))
			if !collectionCropVisible(next) || bytes.Equal(im.Pix, next.Pix) {
				return false
			}
		} else {
			if art.Loop != nil {
				return false
			}
			for _, prior := range flowers {
				if bytes.Equal(prior, im.Pix) {
					return false
				}
			}
			flowers = append(flowers, im.Pix)
		}
	}
	return true
}

const collectionPageSize = 8
const (
	collectionAll = iota
	collectionKnown
	collectionUnknown
)

type riverCollectionKey struct {
	owner         *r.State
	journal       *collection.State
	cursor        uint64
	coins, minute int
	player        world.Vec
	town, nature  bool
}
type riverCollectionPreview struct {
	action, label string
	key           riverCollectionKey
}
type riverCollectionPanel struct {
	owner                                       *r.State
	group, selected, focus                      string
	filter, page                                int
	neutral                                     bool
	pressed                                     string
	pointerKey                                  riverCollectionKey
	preview                                     riverCollectionPreview
	message                                     string
	viewport                                    [2]int
	mouseX, mouseY                              int
	returnTown, returnBag, wasRunnable, fixture bool
}

func (g *riverGame) collectionModal() bool { return g.journalUI.owner != nil }
func (g *riverGame) collectionKey() riverCollectionKey {
	if g.s == nil {
		return riverCollectionKey{}
	}
	var cursor uint64
	if g.s.Collection != nil {
		cursor = g.s.Collection.Cursor
	}
	return riverCollectionKey{owner: g.s, journal: g.s.Collection, cursor: cursor, coins: g.s.Coins, minute: g.s.Minutes, player: g.s.Player, town: g.s.InTown(), nature: g.collectionNatureReady}
}
func (g *riverGame) collectionOtherModal() bool {
	return g.s.InInterior() || g.gardenModal() || g.affinityModal() || g.help || g.mapOpen || g.build || g.inv.open || g.cropPicker || g.farmPanel.open || g.forge.owner != nil || g.marketPanel.mode != 0 || g.townTrade.open || g.townUI.bag || g.residentOrders.open || g.saveExit.open || g.cropReview != nil || g.fishingModal()
}
func (g *riverGame) openCollectionPanel() bool {
	if g.s == nil || g.collectionModal() || g.collectionOtherModal() {
		return false
	}
	g.interruptMiningInput()
	g.fishingDisarm(true)
	g.fishing.selected = false
	g.velocity = world.Vec{}
	g.held = 0
	g.swing = nil
	g.mouseWorld = false
	g.pointer = false
	g.inspectMouse = false
	g.pressedHUD, g.armedHUD, g.townUI.pressed = 0, 0, 0
	g.plantClear = riverPlantClear{}
	g.mouseSleep = riverMouseSleepPress{}
	g.mouseAcquire = riverMouseAcquirePress{}
	g.pathReclaim = riverPathReclaim{}
	g.buildingReturn = riverBuildingReturn{}
	previous := e.IsRunnableOnUnfocused()
	e.SetRunnableOnUnfocused(true)
	g.journalUI = riverCollectionPanel{owner: g.s, group: "crops", focus: "group:crops", returnBag: true, returnTown: g.s.InTown(), wasRunnable: previous}
	g.collectionSync()
	return true
}
func (g *riverGame) collectionInterrupt() {
	p := &g.journalUI
	p.preview = riverCollectionPreview{}
	p.pressed = ""
	p.pointerKey = riverCollectionKey{}
	p.neutral = false
	if p.focus == "accept" || p.focus == "back" {
		p.focus = "group:" + p.group
	}
}
func (g *riverGame) closeCollectionPanel(returnBag bool) {
	p := g.journalUI
	if p.owner == nil {
		return
	}
	g.journalUI = riverCollectionPanel{}
	e.SetRunnableOnUnfocused(p.wasRunnable)
	g.velocity = world.Vec{}
	g.mouseWorld = false
	g.pressedHUD, g.armedHUD, g.held, g.townUI.pressed = 0, 0, 0, 0
	if !returnBag || !p.returnBag || p.owner != g.s || p.returnTown != g.s.InTown() || g.collectionOtherModal() {
		return
	}
	if p.returnTown {
		g.townUI.bag = true
		g.townUI.fishingFocus = 3
		return
	}
	g.openRiverBag()
	g.inv.focus = invCollection
}

type collectionProjection struct {
	groups                         []r.CollectionGroupView
	group                          r.CollectionGroupView
	rows                           []r.CollectionEntryView
	selected                       r.CollectionEntryView
	page, pages, total, discovered int
	hasSelected                    bool
	obs                            []r.CollectionObservationOption
}

func (g *riverGame) collectionProject() collectionProjection {
	p := &g.journalUI
	var v collectionProjection
	if g.s == nil {
		return v
	}
	v.groups = g.s.CollectionGroups(g.collectionNatureReady)
	for _, group := range v.groups {
		v.total += group.Total
		v.discovered += group.Discovered
		if group.ID == p.group {
			v.group = group
		}
	}
	if v.group.ID == "" && len(v.groups) > 0 {
		v.group = v.groups[0]
	}
	var filtered []r.CollectionEntryView
	for _, entry := range v.group.Entries {
		if p.filter == collectionKnown && !entry.Discovered || p.filter == collectionUnknown && entry.Discovered {
			continue
		}
		filtered = append(filtered, entry)
	}
	v.pages = max(1, (len(filtered)+collectionPageSize-1)/collectionPageSize)
	v.page = max(0, min(p.page, v.pages-1))
	first := min(len(filtered), v.page*collectionPageSize)
	last := min(len(filtered), first+collectionPageSize)
	v.rows = filtered[first:last]
	for _, entry := range v.rows {
		if entry.ID == p.selected {
			v.selected = entry
			v.hasSelected = true
			break
		}
	}
	if !v.hasSelected && len(v.rows) > 0 {
		v.selected = v.rows[0]
		v.hasSelected = true
	}
	if v.group.ID == "nature" {
		v.obs = g.s.CollectionObservations(g.collectionNatureReady)
	}
	return v
}
func (g *riverGame) collectionSync() {
	p := &g.journalUI
	if p.owner == nil {
		return
	}
	v := g.collectionProject()
	p.group, p.page = v.group.ID, v.page
	p.selected = v.selected.ID
	if p.preview.action != "" && p.preview.key != g.collectionKey() {
		g.collectionInterrupt()
		p.message = "Tiến trình đã đổi. Hãy mở xác nhận mới."
	}
	if !slices.ContainsFunc(g.collectionControls(v), func(c riverCollectionControl) bool { return c.id == p.focus && c.enabled }) {
		p.focus = "group:" + p.group
		if p.group == "" {
			p.focus = "close"
		}
	}
}

type riverCollectionControl struct {
	id, label         string
	b                 box
	enabled, selected bool
}

var collectionPanelBox = box{65, 44, 1150, 632}
var collectionCloseBox = box{1058, 62, 126, 44}
var collectionBackBox = box{373, 437, 235, 52}
var collectionAcceptBox = box{672, 437, 235, 52}

func collectionGroupBox(i int) box       { return box{91 + i*219, 125, 207, 43} }
func collectionFilterBox(i int) box      { return box{91 + i*212, 184, 202, 38} }
func collectionEntryBox(i int) box       { return box{91 + (i%2)*333, 237 + (i/2)*68, 321, 62} }
func collectionMilestoneBox(i int) box   { return box{91 + i*222, 563, 208, 56} }
func collectionObservationBox(i int) box { return box{781, 361 + i*47, 373, 42} }

const collectionClose = "close"

func (g *riverGame) collectionCanWrite() bool {
	return (g.path != "" && !g.saveConflict) || g.path == "" && g.journalUI.fixture
}
func (g *riverGame) collectionControls(v collectionProjection) []riverCollectionControl {
	return g.collectionControlsFor(v, g.journalUI)
}
func (g *riverGame) collectionControlsFor(v collectionProjection, p riverCollectionPanel) []riverCollectionControl {
	add := func(id, label string, b box, enabled, selected bool) riverCollectionControl {
		return riverCollectionControl{id, label, b, enabled, selected}
	}
	if p.preview.action != "" {
		return []riverCollectionControl{add("back", "Quay lại", collectionBackBox, true, false), add("accept", "Xác nhận và lưu", collectionAcceptBox, g.collectionCanWrite(), false)}
	}
	out := []riverCollectionControl{add(collectionClose, "Về túi", collectionCloseBox, true, false)}
	for i, group := range v.groups {
		if i >= 5 {
			break
		}
		out = append(out, add("group:"+group.ID, fmt.Sprintf("%s  %d/%d", group.Name, group.Discovered, group.Total), collectionGroupBox(i), true, group.ID == v.group.ID))
	}
	for i, label := range []string{"Tất cả", "Đã khám phá", "Chưa khám phá"} {
		out = append(out, add(fmt.Sprintf("filter:%d", i), label, collectionFilterBox(i), true, p.filter == i))
	}
	for i, entry := range v.rows {
		label := "Chưa khám phá"
		if entry.Discovered {
			label = entry.Name
		}
		out = append(out, add("entry:"+entry.ID, label, collectionEntryBox(i), true, entry.ID == p.selected))
	}
	out = append(out, add("prev", "‹ Trước", box{91, 515, 139, 38}, v.page > 0, false), add("next", "Tiếp ›", box{606, 515, 139, 38}, v.page+1 < v.pages, false))
	for i, m := range v.group.Milestones {
		if i >= 3 {
			break
		}
		label := fmt.Sprintf("%d%% · %d xu", m.Percent, m.Coins)
		out = append(out, add("claim:"+m.ID, label, collectionMilestoneBox(i), m.Earned && !m.Claimed && g.collectionCanWrite(), false))
	}
	for i, obs := range v.obs {
		if i >= 4 {
			break
		}
		label := "Quan sát · " + obs.Name
		if obs.AlreadyObserved {
			label = "Đã xem hôm nay · " + obs.Name
		}
		out = append(out, add("observe:"+obs.ID, label, collectionObservationBox(i), !obs.AlreadyObserved && g.collectionCanWrite(), false))
	}
	return out
}
func collectionFind(controls []riverCollectionControl, id string) (riverCollectionControl, bool) {
	for _, c := range controls {
		if c.id == id && c.enabled {
			return c, true
		}
	}
	return riverCollectionControl{}, false
}
func collectionHit(controls []riverCollectionControl, x, y int) string {
	for _, c := range controls {
		if c.enabled && c.b.contains(x, y) {
			return c.id
		}
	}
	return ""
}
func collectionNeighbour(controls []riverCollectionControl, focus string, dx, dy int) string {
	here, ok := collectionFind(controls, focus)
	if !ok {
		for _, c := range controls {
			if c.enabled {
				return c.id
			}
		}
		return ""
	}
	x, y := here.b.x+here.b.w/2, here.b.y+here.b.h/2
	best := focus
	score := 1 << 30
	for _, c := range controls {
		if !c.enabled || c.id == focus {
			continue
		}
		ax, ay := c.b.x+c.b.w/2-x, c.b.y+c.b.h/2-y
		p, cross := ax*dx+ay*dy, ax*dy-ay*dx
		if p <= 0 {
			continue
		}
		if cross < 0 {
			cross = -cross
		}
		if n := 32*p + 70*cross; n < score {
			score = n
			best = c.id
		}
	}
	return best
}
func (g *riverGame) collectionFocus(id string) {
	p := &g.journalUI
	p.focus = id
	if strings.HasPrefix(id, "entry:") {
		p.selected = strings.TrimPrefix(id, "entry:")
	}
}
func (g *riverGame) collectionCancel() {
	if g.journalUI.preview.action != "" {
		g.collectionInterrupt()
		return
	}
	g.closeCollectionPanel(true)
}
func (g *riverGame) collectionActivate(id string, write riverSaveWriter) {
	p := &g.journalUI
	if p.owner != g.s || g.collectionOtherModal() {
		g.closeCollectionPanel(false)
		return
	}
	v := g.collectionProject()
	c, ok := collectionFind(g.collectionControls(v), id)
	if !ok {
		return
	}
	if id == "back" {
		g.collectionInterrupt()
		return
	}
	if id == collectionClose {
		g.closeCollectionPanel(true)
		return
	}
	if id == "accept" {
		g.collectionCommit(write)
		return
	}
	if strings.HasPrefix(id, "group:") {
		p.group = strings.TrimPrefix(id, "group:")
		p.page, p.filter = 0, collectionAll
		p.selected = ""
		p.message = ""
		g.collectionSync()
		return
	}
	if strings.HasPrefix(id, "filter:") {
		p.filter = int(id[len(id)-1] - '0')
		p.page = 0
		p.selected = ""
		g.collectionSync()
		return
	}
	if id == "prev" || id == "next" {
		if id == "prev" {
			p.page--
		} else {
			p.page++
		}
		p.selected = ""
		g.collectionSync()
		return
	}
	if strings.HasPrefix(id, "entry:") {
		p.selected = strings.TrimPrefix(id, "entry:")
		return
	}
	if strings.HasPrefix(id, "claim:") || strings.HasPrefix(id, "observe:") {
		p.preview = riverCollectionPreview{action: id, label: c.label, key: g.collectionKey()}
		p.focus = "back"
		p.neutral = false
		p.pressed = ""
		p.message = ""
	}
}
func (g *riverGame) collectionCommit(write riverSaveWriter) {
	p := &g.journalUI
	preview := p.preview
	if preview.action == "" || preview.key != g.collectionKey() || !g.collectionCanWrite() || g.collectionOtherModal() {
		g.collectionInterrupt()
		p.message = "Xác nhận đã hết hiệu lực."
		return
	}
	var writerErr error
	called := false
	persist := func(s *r.State) error {
		called = true
		if g.path == "" && p.fixture {
			writerErr = s.Validate()
		} else if write == nil {
			writerErr = fmt.Errorf("missing observed writer")
		} else {
			writerErr = write(g.path, s)
		}
		return writerErr
	}
	var yes bool
	var err error
	if id, ok := strings.CutPrefix(preview.action, "claim:"); ok {
		yes, err = g.s.ClaimCollectionMilestone(id, true, g.collectionNatureReady, persist)
	} else if id, ok := strings.CutPrefix(preview.action, "observe:"); ok {
		yes, err = g.s.ObserveCollection(id, true, g.collectionNatureReady, persist)
	}
	g.collectionInterrupt()
	if err != nil || !yes {
		switch {
		case errors.Is(err, collection.ErrWalletCapacity):
			p.message = "Ví đã đầy. Phần thưởng vẫn đang chờ."
		case errors.Is(err, collection.ErrAlreadyObserved):
			p.message = "Đã quan sát hôm nay. Hãy quay lại ngày mai."
		case called && writerErr != nil:
			failure := classifyRiverSaveExit(writerErr)
			p.message = failure.toast()
			g.saveNotice = riverSaveNotice{text: p.message, ticks: 240, failed: true}
			if failure == riverSaveExitConflict {
				g.saveConflict = true
			}
		default:
			p.message = "Chưa hoàn tất. Kiểm tra lại điều kiện hoặc thử lại."
		}
		return
	}
	if g.path != "" {
		g.saveConflict = false
		g.saveNotice = riverSaveNotice{text: "Đã lưu bộ sưu tập", ticks: 195}
	}
	if strings.HasPrefix(preview.action, "observe:") {
		p.message = "Đã ghi nhận quan sát."
	} else {
		p.message = "Đã nhận phần thưởng vào ví."
	}
	g.collectionSync()
}

type riverCollectionInput struct {
	focused, back, confirmTap, confirmDown, press, down, release bool
	viewport                                                     [2]int
	dx, dy, x, y                                                 int
}

func (g *riverGame) stepCollectionInput(in riverCollectionInput, write riverSaveWriter) {
	p := &g.journalUI
	if p.owner == nil {
		return
	}
	if p.owner != g.s || p.returnTown != g.s.InTown() || g.collectionOtherModal() {
		g.closeCollectionPanel(false)
		return
	}
	p.mouseX, p.mouseY = in.x, in.y
	if in.viewport != ([2]int{}) {
		old := p.viewport
		p.viewport = in.viewport
		if old != ([2]int{}) && old != in.viewport {
			g.collectionInterrupt()
			return
		}
	}
	g.velocity = world.Vec{}
	if !in.focused {
		g.collectionInterrupt()
		return
	}
	g.collectionSync()
	if in.back {
		g.collectionCancel()
		return
	}
	if !p.neutral {
		if !in.confirmDown && !in.down && !in.press && !in.release && !in.confirmTap {
			p.neutral = true
		}
		return
	}
	controls := g.collectionControls(g.collectionProject())
	hit := collectionHit(controls, in.x, in.y)
	if in.dx != 0 || in.dy != 0 {
		p.pressed = ""
		p.pointerKey = riverCollectionKey{}
		g.collectionFocus(collectionNeighbour(controls, p.focus, in.dx, in.dy))
		return
	}
	if in.confirmTap {
		if in.press || in.down || in.release || p.pressed != "" {
			p.pressed = ""
			p.neutral = false
			return
		}
		g.collectionActivate(p.focus, write)
		return
	}
	if in.confirmDown {
		p.pressed = ""
		return
	}
	if in.press {
		p.pressed = hit
		p.pointerKey = g.collectionKey()
		if hit != "" {
			g.collectionFocus(hit)
		}
	}
	if (in.down || in.release) && p.pressed != "" && (hit != p.pressed || p.pointerKey != g.collectionKey()) {
		p.pressed = ""
	}
	if in.release {
		old := p.pressed
		p.pressed = ""
		p.pointerKey = riverCollectionKey{}
		if old != "" && old == hit {
			g.collectionActivate(hit, write)
		}
	} else if !in.down && !in.press {
		p.pressed = ""
	}
}
func (g *riverGame) collectionInput() {
	tap := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	left := e.MouseButtonLeft
	in := riverCollectionInput{focused: e.IsFocused(), back: tap(e.KeyEscape) || tap(e.KeyI) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight), confirmTap: tap(e.KeyEnter) || tap(e.KeySpace), confirmDown: e.IsKeyPressed(e.KeyEnter) || e.IsKeyPressed(e.KeySpace), press: inpututil.IsMouseButtonJustPressed(left), down: e.IsMouseButtonPressed(left), release: inpututil.IsMouseButtonJustReleased(left), x: x, y: y}
	for _, d := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1}} {
		if tap(d.k) || townPadTap(d.b) {
			in.dx, in.dy = d.dx, d.dy
			break
		}
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		in.confirmDown = in.confirmDown || e.IsStandardGamepadButtonPressed(id, e.StandardGamepadButtonRightBottom)
		in.confirmTap = in.confirmTap || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightBottom)
		in.back = in.back || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightRight) || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonCenterRight)
		break
	}
	w, h := e.WindowSize()
	in.viewport = [2]int{w, h}
	g.stepCollectionInput(in, g.writeRiverObserved)
}

func (g *riverGame) drawCollectionControl(dst *e.Image, c riverCollectionControl) {
	p := &g.journalUI
	b := c.b
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg, ink := invLight, bark
	if !c.enabled {
		bg, ink = invField, invInk
	} else if c.selected {
		bg, ink = invGreen, white
	} else if b.contains(p.mouseX, p.mouseY) {
		bg = white
	}
	fill(dst, x, y, w, h, bg)
	border(dst, x, y, w, h, 1, invLine)
	if c.enabled && p.focus == c.id {
		border(dst, x, y, w, h, 3, oak)
	}
	if !strings.HasPrefix(c.id, "entry:") && !strings.HasPrefix(c.id, "claim:") {
		g.ui.fitLabel(dst, x+9, y+(h-23)/2, w-18, c.label, 21, ink)
	}
}
func (g *riverGame) drawCollectionIcon(dst *e.Image, row r.CollectionEntryView, x, y float64) {
	if !row.Discovered {
		fill(dst, x-17, y-17, 34, 34, invLine)
		g.ui.center(dst, x, y-13, "?", 20, white)
		return
	}
	if row.Item >= 0 && row.Item.Valid() {
		g.farmIcon(dst, row.Item, x, y)
		return
	}
	for _, a := range collectionNatureAssets {
		if a.fixture == row.FixtureID {
			if f, ok := g.townFrames[a.sprite]; ok && f.img != nil {
				im := f.img
				op := &e.DrawImageOptions{Filter: e.FilterNearest}
				scale := min(32./float64(im.Bounds().Dx()), 32./float64(im.Bounds().Dy()))
				op.GeoM.Scale(scale, scale)
				op.GeoM.Translate(x-float64(im.Bounds().Dx())*scale/2, y-float64(im.Bounds().Dy())*scale/2)
				dst.DrawImage(im, op)
			}
			return
		}
	}
}
func (g *riverGame) drawCollectionPanel(dst *e.Image) {
	scene := g.renderState()
	p := &g.journalUI
	if p.owner == nil || p.owner != scene {
		return
	}
	v := g.collectionProject()
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{14, 31, 24, 181})
	bevel(dst, 65, 44, 1150, 632, farmCream)
	fill(dst, 79, 56, 1122, 58, farmGreen)
	titleX := 94.
	if g.drawOriginalUIIcon(dst, "collection_journal", 94, 68, 2) {
		titleX += 42
	}
	u.fitLabel(dst, titleX, 68, 430-titleX, "SỔ BỘ SƯU TẬP", 31, farmCream)
	u.label(dst, 448, 76, fmt.Sprintf("Đã khám phá %d/%d mục", v.discovered, v.total), 23, white)
	u.fitLabel(dst, 793, 77, 247, fmt.Sprintf("%d xu", scene.Coins), 20, white)
	controls := g.collectionControls(v)
	if p.preview.action != "" {
		pCopy := *p
		pCopy.preview = riverCollectionPreview{} // background controls are not actionable
		controls = g.collectionBaseControlsForDraw(v, pCopy)
	}
	for _, c := range controls {
		g.drawCollectionControl(dst, c)
	}
	// List rows show only revealed names. A current ownership badge never grants discovery.
	for i, row := range v.rows {
		b := collectionEntryBox(i)
		x, y := float64(b.x), float64(b.y)
		ink := bark
		if row.ID == p.selected {
			ink = white
		}
		g.drawCollectionIcon(dst, row, x+26, y+30)
		label := "Chưa khám phá"
		desc := "Tìm bằng hoạt động trong game"
		if row.Discovered {
			label = row.Name
			desc = fmt.Sprintf("Đã ghi nhận ×%d", row.Quantity)
		} else if row.CurrentlyOwned {
			desc = "Đang sở hữu · chưa ghi nhận"
		}
		u.fitLabel(dst, x+54, y+6, float64(b.w-61), label, 22, ink)
		u.fitLabel(dst, x+54, y+33, float64(b.w-61), desc, 17, ink)
	}
	if len(v.rows) == 0 {
		u.center(dst, 416, 350, "Không có mục phù hợp bộ lọc.", 22, bark)
	}
	u.center(dst, 415, 523, fmt.Sprintf("Trang %d/%d  ·  %d/%d", v.page+1, v.pages, v.group.Discovered, v.group.Total), 21, bark)
	// One compact progress bar and static evidence labels work in reduced motion.
	fill(dst, 765, 177, 412, 444, invField)
	border(dst, 765, 177, 412, 444, 1, invLine)
	u.fitLabel(dst, 782, 188, 375, v.group.Name, 25, bark)
	u.label(dst, 783, 222, fmt.Sprintf("%d trên %d đã khám phá", v.group.Discovered, v.group.Total), 20, invInk)
	fill(dst, 783, 250, 371, 13, invLine)
	if v.group.Total > 0 {
		fill(dst, 783, 250, 371*float64(v.group.Discovered)/float64(v.group.Total), 13, invGreen)
	}
	if v.hasSelected {
		q := v.selected
		title := "Mục chưa khám phá"
		desc := "Chưa có lịch sử"
		if q.Discovered {
			title = q.Name
			desc = fmt.Sprintf("Ngày đầu %d · Tổng %d", q.FirstDay, q.Quantity)
		}
		u.fitLabel(dst, 782, 278, 375, title, 23, bark)
		u.fitLabel(dst, 782, 307, 375, desc, 19, invInk)
		u.fitLabel(dst, 782, 334, 375, q.Hint, 18, bark)
	}
	if v.group.ID == "nature" && len(v.obs) == 0 {
		u.fitLabel(dst, 782, 381, 375, "Đến gần hoa hoặc bướm để quan sát.", 20, bark)
		u.fitLabel(dst, 782, 410, 375, "Bướm: 07:00 đến trước 18:00.", 19, invInk)
	}
	if v.group.ID != "nature" {
		u.fitLabel(dst, 782, 380, 375, "Chỉ ghi nhận hoạt động đã hoàn thành.", 20, bark)
		u.fitLabel(dst, 782, 410, 375, "Bán hết đồ không xóa lịch sử.", 19, invInk)
	}
	if !g.collectionNatureReady {
		u.fitLabel(dst, 782, 577, 375, "Thiên nhiên chưa khả dụng: thiếu art hợp lệ.", 18, invInk)
	}
	for _, c := range controls {
		if strings.HasPrefix(c.id, "observe:") {
			g.drawCollectionControl(dst, c)
		}
	}
	for i, m := range v.group.Milestones {
		if i >= 3 {
			break
		}
		b := collectionMilestoneBox(i)
		status := fmt.Sprintf("Cần %d mục", m.Required)
		if m.Claimed {
			status = "Đã nhận"
		} else if m.Earned {
			status = "Chờ nhận và lưu"
		}
		textX, textWidth := float64(b.x+10), float64(b.w-20)
		if g.drawOriginalUIIcon(dst, "milestone_reward", float64(b.x+10), float64(b.y+12), 2) {
			textX += 38
			textWidth -= 38
		}
		u.fitLabel(dst, textX, float64(b.y+5), textWidth, fmt.Sprintf("%d%%  ·  %d xu", m.Percent, m.Coins), 21, bark)
		u.fitLabel(dst, textX, float64(b.y+30), textWidth, status, 18, invInk)
	}
	msg := p.message
	if msg == "" {
		msg = "Mũi tên/D-pad · Enter/A chọn · Esc/B về túi"
		if !g.collectionCanWrite() {
			msg = "Bản xem thử hoặc bản lưu đã đổi · Không nhận thưởng/quan sát"
		}
	}
	u.fitLabel(dst, 91, 638, 1090, msg, 20, bark)
	if p.preview.action != "" {
		fill(dst, 0, 0, 1280, 720, rgb{16, 31, 25, 171})
		bevel(dst, 340, 223, 600, 286, farmCream)
		u.center(dst, 640, 245, "XÁC NHẬN BỘ SƯU TẬP", 29, bark)
		u.fitLabel(dst, 373, 303, 534, p.preview.label, 25, bark)
		if strings.HasPrefix(p.preview.action, "claim:") {
			u.fitLabel(dst, 373, 352, 534, "Xu chỉ được cộng khi ghi lưu thành công.", 21, invInk)
		} else {
			u.fitLabel(dst, 373, 352, 534, "Ghi nhận một lượt, không lấy hoặc phá vật.", 21, invInk)
		}
		u.fitLabel(dst, 373, 385, 534, "Quay lại là lựa chọn mặc định.", 19, invInk)
		for _, c := range g.collectionControls(v) {
			g.drawCollectionControl(dst, c)
		}
	}
}

// Draw a paused backdrop without editing the live panel or granting a second hit target.
func (g *riverGame) collectionBaseControlsForDraw(v collectionProjection, p riverCollectionPanel) []riverCollectionControl {
	// The same action geometry without active preview, read-only.
	return g.collectionControlsFor(v, p)
}

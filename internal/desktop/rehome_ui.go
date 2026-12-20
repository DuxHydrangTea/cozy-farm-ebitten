package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type rehomeStamp struct {
	species, item int
	token         activities.RehomeToken
	status        activities.RehomeStatus
}
type rehomeView struct {
	species, cursor, first    int
	shown, press              rehomeStamp
	token                     activities.RehomeToken
	feedback                  activities.RehomeStatus
	neutral, painted, pressed bool
}

const (
	rehomeExit = iota + 1
	rehomeBack
	rehomePreview
	rehomeConfirm
	rehomePrevious
	rehomeNext
	rehomeIdle
	rehomeRow = 20
	rehomeMax = 5
)

func (g *Game) openRehome(species int) {
	if g.menu != care || species < farm.Chicken || species > farm.Bee {
		return
	}
	g.activityClear()
	g.enter(rehomePanel)
	g.rehome = rehomeView{species: species}
}
func (g *Game) rehomeClear() {
	v := &g.rehome
	if v.token.Armed() {
		v.feedback = activities.RehomeStale
	}
	v.token = activities.RehomeToken{}
	v.neutral = false
	v.painted = false
	v.pressed = false
	g.pressedButton = 0
}
func (g *Game) rehomeClose() {
	v := &g.rehome
	g.rehomeClear()
	g.enter(care)
	g.activities.species = v.species
	g.activities.row = v.species - 1
}
func (g *Game) rehomeReset() {
	g.rehomeClear()
	g.rehome.feedback = activities.RehomeInvalid
}
func (g *Game) rehomeRoster() []int {
	v := &g.rehome
	roster := activities.RehomeRoster(&g.state, v.species)
	if !activities.RehomeUnlocked(&g.state, v.species) {
		roster = nil
	}
	v.cursor = max(0, min(v.cursor, len(roster)-1))
	v.first = max(0, min(v.first, len(roster)-rehomeMax))
	if v.cursor < v.first {
		v.first = v.cursor
	}
	if v.cursor >= v.first+rehomeMax {
		v.first = v.cursor - rehomeMax + 1
	}
	return roster
}
func (g *Game) rehomeQuote(roster []int) (q rehomeStamp) {
	v := &g.rehome
	q.species = v.species
	q.item = -1
	if v.cursor >= 0 && v.cursor < len(roster) {
		q.item = roster[v.cursor]
		q.token, q.status = activities.RehomePreview(&g.state, v.species, q.item)
	}
	return
}
func (g *Game) rehomePaint() {
	v := &g.rehome
	v.shown = g.rehomeQuote(g.rehomeRoster())
	if v.token.Armed() && v.token != v.shown.token {
		s := activities.RehomeReview(&g.state, v.token)
		g.rehomeClear()
		if s != activities.RehomeEligible {
			v.feedback = s
		}
	}
	v.painted = v.neutral
}
func (g *Game) rehomeRect(id int) box {
	x, y := g.w/2-350, 80
	switch id {
	case rehomeExit:
		return box{x + 628, y + 19, 49, 32}
	case rehomePrevious:
		return box{x + 516, y + 19, 48, 32}
	case rehomeNext:
		return box{x + 569, y + 19, 48, 32}
	case rehomeIdle:
		return box{x + 366, y + 19, 138, 32}
	case rehomePreview:
		return box{x + 410, y + 352, 266, 42}
	case rehomeConfirm:
		return box{x + 24, y + 352, 352, 42}
	case rehomeBack:
		if g.rehome.token.Armed() {
			return box{x + 410, y + 352, 266, 42}
		}
		return box{x + 24, y + 352, 251, 42}
	}
	if id >= rehomeRow {
		return box{x + 24, y + 92 + (id-rehomeRow)*40, 652, 35}
	}
	return box{}
}
func (g *Game) rehomeHit(i input, roster []int) int {
	v := &g.rehome
	hits := []int{rehomeExit, rehomeBack}
	if activities.NextRehomeSpecies(&g.state, v.species, 1) != v.species {
		hits = append(hits, rehomePrevious, rehomeNext)
	}
	if jump := activities.NextIdle(&g.state, v.species, v.cursor, roster); jump >= 0 && jump != v.cursor {
		hits = append(hits, rehomeIdle)
	}
	if v.token.Armed() {
		hits = append(hits, rehomeConfirm)
	} else if len(roster) > 0 {
		hits = append(hits, rehomePreview)
	}
	for k := 0; k < min(rehomeMax, len(roster)-v.first); k++ {
		hits = append(hits, rehomeRow+k)
	}
	for _, id := range hits {
		if g.rehomeRect(id).contains(i.mx, i.my) {
			return id
		}
	}
	return 0
}
func (g *Game) rehomeInput(i input) error {
	v := &g.rehome
	if i.guide || i.save || i.load || i.z || i.lang {
		g.rehomeClear()
		return nil
	}
	if i.back || i.pause || i.openRehome || i.openCare {
		if v.token.Armed() {
			g.rehomeReset()
		} else {
			g.rehomeClose()
		}
		return nil
	}
	roster := g.rehomeRoster()
	hit := 0
	if i.click || i.release {
		mark := g.rehomeHit(i, roster)
		if i.click {
			v.pressed = v.painted
			v.press = v.shown
		}
		if !g.clickButton(i, mark) {
			return nil
		}
		if (mark == rehomeConfirm || mark == rehomePreview) && (!v.pressed || v.press != v.shown) {
			g.rehomeClear()
			return nil
		}
		hit = mark
	}
	if hit == rehomeExit {
		g.rehomeClose()
		return nil
	}
	if hit == rehomeBack {
		if v.token.Armed() {
			g.rehomeReset()
		} else {
			g.rehomeClose()
		}
		return nil
	}
	if i.bagLeft || i.bagRight || hit == rehomePrevious || hit == rehomeNext {
		dir := flag(i.bagRight || hit == rehomeNext) - flag(i.bagLeft || hit == rehomePrevious)
		next := activities.NextRehomeSpecies(&g.state, v.species, dir)
		if next != v.species {
			v.species, v.cursor, v.first = next, 0, 0
		}
		g.rehomeReset()
		return nil
	}
	if hit == rehomeIdle || i.bagHome || g.activePad && i.bagPagePrev {
		if next := activities.NextIdle(&g.state, v.species, v.cursor, roster); next >= 0 {
			v.cursor = next
		}
		g.rehomeReset()
		return nil
	}
	if i.up || i.down || i.roll != 0 || hit >= rehomeRow {
		if hit >= rehomeRow {
			v.cursor = v.first + hit - rehomeRow
		} else {
			v.cursor = max(0, min(v.cursor+flag(i.down)-flag(i.up)+i.roll, len(roster)-1))
		}
		g.rehomeReset()
		return nil
	}
	// Collection is never a shortcut or alternate confirmation in this overlay.
	if i.collect {
		g.rehomeClear()
		return nil
	}
	cmd := i.ok || i.interact || hit == rehomePreview || hit == rehomeConfirm
	if !cmd {
		if !i.confirm && !i.padHeld && !i.mouseHold {
			v.neutral = true
		}
		return nil
	}
	if !v.painted || !v.neutral {
		return nil
	}
	if v.shown != g.rehomeQuote(roster) {
		g.rehomeClear()
		return nil
	}
	if v.token.Armed() {
		if v.token != v.shown.token || hit == rehomePreview {
			g.rehomeClear()
			return nil
		}
		out := activities.RehomeConfirm(&g.state, &v.token)
		g.rehomeClear()
		v.feedback = out
		if out == activities.RehomeDone {
			g.rehomeRoster()
			g.note(g.rehomeReason(out))
		}
		return nil
	}
	if hit == rehomeConfirm {
		return nil
	}
	v.token = v.shown.token
	v.feedback = v.shown.status
	v.neutral = false
	v.painted = false
	v.pressed = false
	return nil
}
func (g *Game) rehomeReason(s activities.RehomeStatus) string {
	switch s {
	case activities.RehomeRemote:
		return g.tr("Stand at this enclosure first.", "Hãy đứng cạnh khu nuôi này.")
	case activities.RehomeReadyProduct:
		return g.tr("Product ready: collect it first.", "Có sản phẩm: hãy thu trước.")
	case activities.RehomePaidFeed:
		return g.tr("Fed: let the ration finish.", "Đã cho ăn: hãy chờ sản phẩm.")
	case activities.RehomePartialProduct:
		return g.tr("Unfinished product: let it finish.", "Sản phẩm dở: chờ hoàn tất.")
	case activities.RehomeEligible:
		return g.tr("Idle and unfed.", "Đang rảnh, chưa cho ăn.")
	case activities.RehomeStale:
		return g.tr("Preview expired. Please review again.", "Đã hủy xác nhận. Vui lòng xem lại.")
	case activities.RehomeDone:
		return g.tr("Rehomed. One farm space is now open.", "Đã tìm nhà mới. Trống thêm một chỗ.")
	default:
		return g.tr("No animal selected.", "Chưa chọn vật nuôi.")
	}
}
func (g *Game) rehomeDraw(s *ebiten.Image) {
	g.rehomePaint()
	v := &g.rehome
	roster := g.rehomeRoster()
	x, y := float64(g.w/2-350), 80.
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 40, 33, 145})
	fill(s, x+4, y+5, 700, 438, rgb{30, 42, 31, 150})
	fill(s, x, y, 700, 438, cream)
	border(s, x, y, 700, 438, 3, deep)
	fill(s, x+15, y+15, 4, 35, gold)
	name := g.penName(v.species)
	g.label(s, x+28, y+11, g.tr("FARM  /  ANIMAL CARE", "NÔNG TRẠI  /  CHĂM VẬT NUÔI"), 11, wood)
	g.fitLabel(s, x+28, y+28, 327, g.tr("Rehome  /  ", "Tìm nhà mới  /  ")+name, 20, deep)
	btn := func(h int, str string, on bool) {
		r := g.rehomeRect(h)
		bg, fg := trackDark, deep
		if on {
			bg, fg = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		g.fitLabel(s, float64(r.x+8), float64(r.y+(r.h-16)/2), float64(r.w-16), str, 14, fg)
	}
	btn(rehomeExit, "×", false)
	if activities.NextRehomeSpecies(&g.state, v.species, 1) != v.species {
		btn(rehomePrevious, "‹", false)
		btn(rehomeNext, "›", false)
	}
	if jump := activities.NextIdle(&g.state, v.species, v.cursor, roster); jump >= 0 && jump != v.cursor {
		name := g.tr("Idle / Home", "Rảnh / Home")
		if g.activePad {
			name = g.tr("Idle / LB", "Rảnh / LB")
		}
		btn(rehomeIdle, name, false)
	}
	count := fmt.Sprintf(g.tr("%d / %d housed", "Đang nuôi %d / %d"), len(roster), farm.BeastCapacity(g.state.Level))
	if !activities.RehomeUnlocked(&g.state, v.species) {
		count = g.tr("Enclosure is locked.", "Khu nuôi chưa mở.")
	}
	g.label(s, x+25, y+66, count, 15, wood)
	for j := 0; j < min(rehomeMax, len(roster)-v.first); j++ {
		row := v.first + j
		r := g.rehomeRect(rehomeRow + j)
		on := v.cursor == row
		bg, fg := trackDark, deep
		if on {
			bg, fg = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), bg)
		g.fitLabel(s, float64(r.x+10), float64(r.y+9), 182, fmt.Sprintf("%s %d", name, row+1), 15, fg)
		g.fitLabel(s, float64(r.x+204), float64(r.y+9), 430, g.rehomeReason(activities.RehomeDecision(&g.state, v.species, roster[row])), 14, fg)
	}
	message := g.rehomeReason(v.feedback)
	if v.token.Armed() {
		message = fmt.Sprintf(g.tr("Rehome %s %d permanently? This cannot be undone.", "Chuyển %s %d sang nhà mới? Không thể hoàn tác."), name, v.cursor+1)
	} else if v.feedback == activities.RehomeInvalid && len(roster) > 0 {
		message = g.tr("Choose a nearby animal that has not been fed.", "Chọn vật nuôi chưa được cho ăn ở khu cạnh bạn.")
	}
	g.fitLabel(s, x+25, y+310, 648, message, 15, deep)
	if v.token.Armed() {
		btn(rehomeConfirm, g.tr("Confirm rehome", "Xác nhận chuyển"), true)
		btn(rehomeBack, g.tr("Cancel review", "Hủy xác nhận"), false)
	} else {
		btn(rehomeBack, g.tr("Back to Animal Care", "Quay lại chăm vật nuôi"), false)
		if len(roster) > 0 {
			btn(rehomePreview, g.tr("Preview", "Xem trước"), v.shown.status == activities.RehomeEligible)
		}
	}
	copy := g.tr("Up/Down: animal    Left/Right: pen    Enter: review or confirm", "Lên/xuống: vật nuôi    Trái/phải: khu nuôi    Enter: xem hoặc xác nhận")
	if g.activePad {
		copy = g.tr("D-pad: animal / pen    A: review or confirm    B: back", "D-pad: vật nuôi / khu nuôi    A: xem hoặc xác nhận    B: quay lại")
	}
	g.fitLabel(s, x+25, y+411, 647, copy, 13, wood)
}

func (g *Game) setupRehomeSmoke() error {
	g.state.Level = 2
	g.state.Player = world.PenPos(farm.Chicken)
	g.state.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	g.state.Animals[2] = farm.Animal{Kind: farm.Chicken, Feed: 10, Progress: .25}
	g.state.Animals[3] = farm.Animal{Kind: farm.Chicken}
	if err := g.step(input{slot: -1, openCare: true}); err != nil {
		return err
	}
	if err := g.step(input{slot: -1, openRehome: true}); err != nil {
		return err
	}
	if g.menu != rehomePanel {
		return fmt.Errorf("synthetic Animal Care did not reach Rehome")
	}
	if err := g.step(input{slot: -1, bagHome: true}); err != nil {
		return err
	}
	if err := g.step(input{slot: -1}); err != nil {
		return err
	}
	g.rehomePaint()
	if err := g.step(input{slot: -1, ok: true}); err != nil {
		return err
	}
	if !g.rehome.token.Armed() || g.state.Animals[3].Kind != farm.Chicken {
		return fmt.Errorf("synthetic Rehome preview failed")
	}
	return nil
}

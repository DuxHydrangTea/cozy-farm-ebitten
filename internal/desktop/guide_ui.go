package desktop

import (
	"fmt"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/guide"
	"github.com/hajimehoshi/ebiten/v2"
)

type readerKind uint8

const (
	fieldReference readerKind = iota
	viReference
	controlsReference
)

type referenceView struct {
	layout                  guide.Layout
	layoutState             farm.State
	layoutContext           guide.Context
	layoutChapter           int
	layoutWidth, layoutSize float64

	mode                                          readerKind
	origin                                        panel
	nested, fresh, painted, large                 bool
	chapter, category, chunk, controlChunk, focus int
}

const (
	refWorld    = 95
	refClose    = 930
	refScale    = 931
	refPrevious = 932
	refMore     = 933
	refGuide    = 934
	refControls = 935
	refTab      = 940
	refBack     = 945
)

func (g *Game) referenceClear() { g.reader.painted = false; g.pressedButton = 0 }
func (g *Game) referenceOpen(kind readerKind, origin panel) {
	v := &g.reader
	v.mode, v.origin, v.fresh, v.nested, v.focus = kind, origin, true, false, 0
	g.enter(help)
	g.referenceClear()
}
func (g *Game) openPauseGuide() {
	mode := fieldReference
	if g.vi {
		mode = viReference
	}
	g.referenceOpen(mode, paused)
}
func (g *Game) referenceMode(kind readerKind, nested bool) {
	v := &g.reader
	v.mode, v.nested, v.fresh = kind, nested, true
	g.referenceClear()
}
func (g *Game) referenceLeave() {
	v := &g.reader
	if v.nested {
		g.referenceMode(fieldReference, false)
		return
	}
	origin := v.origin
	g.reader.nested = false
	g.enter(origin)
	g.referenceClear()
	g.requireNeutral = true
}
func (g *Game) referenceEntry(i input) bool {
	if g.menu != playing && g.menu != paused {
		return false
	}
	if i.readUI.vietnamese || i.readUI.controls || i.guide {
		if g.menu == paused && g.pauseUI.quit {
			return false
		}
		mode := fieldReference
		if i.readUI.vietnamese {
			mode = viReference
		} else if i.readUI.controls {
			mode = controlsReference
		} else if g.menu == paused && g.vi {
			mode = viReference
		}
		g.referenceOpen(mode, g.menu)
		return true
	}
	if g.menu != playing {
		return false
	}
	hit := 0
	if g.refWorldBox().contains(i.mx, i.my) {
		hit = refWorld
	}
	if i.click && hit != 0 || i.release && g.pressedButton == refWorld {
		if g.clickButton(i, hit) {
			g.referenceOpen(fieldReference, playing)
		}
		return true
	}
	return false
}
func (g *Game) refWorldBox() box { return box{g.w - 150, g.h - 104, 139, 26} }
func (g *Game) referenceHUD(s *ebiten.Image) {
	if g.menu != playing {
		return
	}
	b := g.refWorldBox()
	x, y := float64(b.x), float64(b.y)
	fill(s, x, y, float64(b.w), float64(b.h), trackDark)
	title := g.tr("F1: Field guide", "F1: Hướng dẫn")
	if g.activePad {
		title = g.tr("Guide / controls", "Hướng dẫn / phím")
	}
	g.fitLabel(s, x+7, y+3, float64(b.w-14), title, 13, deep)
}
func (g *Game) refFrame() box { w := min(g.w-34, 1000); return box{(g.w - w) / 2, 44, w, 512} }
func (g *Game) refTabs() int {
	switch g.reader.mode {
	case viReference:
		return int(guide.ChapterCount)
	case controlsReference:
		return int(guide.CategoryCount)
	}
	return 0
}
func (g *Game) refBox(id int) box {
	r := g.refFrame()
	switch id {
	case refClose:
		return box{r.x + r.w - 101, r.y + 15, 78, 34}
	case refScale:
		return box{r.x + r.w - 271, r.y + 15, 158, 34}
	case refPrevious:
		return box{r.x + r.w - 218, r.y + 416, 89, 29}
	case refMore:
		return box{r.x + r.w - 117, r.y + 416, 94, 29}
	case refGuide, refControls:
		w := (r.w - 64) / 2
		return box{r.x + 26 + (id-refGuide)*(w+12), r.y + 303, w, 49}
	case refBack:
		return box{r.x + 25, r.y + 416, 137, 29}
	}
	n := g.refTabs()
	if n > 0 && id >= refTab && id < refTab+n {
		w := (r.w - 52 - 7*(n-1)) / n
		return box{r.x + 26 + (id-refTab)*(w+7), r.y + 92, w, 40}
	}
	return box{}
}
func (g *Game) refContext() guide.Context {
	return guide.Context{Pad: g.activePad, Demo: g.opt.Demo, CanSave: g.opt.Save != nil, CanReload: g.opt.Load != nil, CanRecover: g.opt.RestoreBackup != nil, CanSaveOptions: g.opt.SavePrefs != nil && !g.opt.PrefsProtected}
}
func (g *Game) refFont() float64 {
	if g.reader.large {
		return 25
	}
	return 18
}
func (g *Game) refMeasure(txt string, sz float64) float64 {
	if g.font == nil {
		return float64(utf8.RuneCountInString(txt)) * sz * .57
	}
	return g.measure(txt, sz)
}
func (g *Game) refLines() guide.Layout {
	size := g.refFont()
	w := float64(g.refFrame().w - 73)
	if g.reader.large {
		w = min(w-58, 470)
	}
	ctx, v := g.refContext(), &g.reader
	if v.layoutWidth != w || v.layoutSize != size || v.layoutChapter != v.chapter || v.layoutState != g.state || v.layoutContext != ctx {
		v.layout = guide.Wrap(guide.Content(guide.Chapter(v.chapter), &g.state, ctx), w, func(t string) float64 { return g.refMeasure(t, size) })
		v.layoutWidth, v.layoutSize, v.layoutChapter, v.layoutState, v.layoutContext = w, size, v.chapter, g.state, ctx
	}
	return v.layout
}
func (g *Game) refChunk() (*int, int) {
	if g.reader.mode == viReference {
		return &g.reader.chunk, guide.Pages(len(g.refLines().Rows), guide.RowsPerPage)
	}
	if g.reader.mode == controlsReference {
		return &g.reader.controlChunk, guide.Pages(len(guide.Rows(guide.Category(g.reader.category))), 7)
	}
	return &g.reader.chunk, 1
}
func (g *Game) refChangeTab(step int) {
	n := g.refTabs()
	if n == 0 {
		return
	}
	v := &g.reader
	at := &v.chapter
	part := &v.chunk
	if v.mode == controlsReference {
		at = &v.category
		part = &v.controlChunk
	}
	if step >= refTab {
		step = (step - refTab) - *at
	}
	next := (*at + step%n + n) % n
	if next != *at {
		*at = next
		*part = 0
	}
	g.pressedButton = 0
}
func (g *Game) refHit(i input) int {
	v := &g.reader
	if !v.painted {
		return 0
	}
	inside := func(id int) bool { return g.refBox(id).contains(i.mx, i.my) }
	if inside(refClose) {
		return refClose
	}
	if v.mode == fieldReference {
		for _, id := range []int{refGuide, refControls} {
			if inside(id) {
				return id
			}
		}
		return 0
	}
	if v.mode == viReference && inside(refScale) {
		return refScale
	}
	if v.nested && inside(refBack) {
		return refBack
	}
	part, pages := g.refChunk()
	if *part > 0 && inside(refPrevious) {
		return refPrevious
	}
	if *part < pages-1 && inside(refMore) {
		return refMore
	}
	for j := 0; j < g.refTabs(); j++ {
		if inside(refTab + j) {
			return refTab + j
		}
	}
	return 0
}
func (g *Game) refAct(id int) {
	v := &g.reader
	switch id {
	case refClose, refBack:
		g.referenceLeave()
	case refGuide:
		g.referenceMode(viReference, true)
	case refControls:
		g.referenceMode(controlsReference, true)
	case refScale:
		if v.mode == viReference {
			v.large = !v.large
			v.chunk = 0
		}
	case refPrevious, refMore:
		part, n := g.refChunk()
		step := 1
		if id == refPrevious {
			step = -1
		}
		*part = max(0, min(n-1, *part+step))
	default:
		if id >= refTab && id < refTab+g.refTabs() {
			g.refChangeTab(id)
		}
	}
	g.pressedButton = 0
}
func (g *Game) referenceStep(i input) error {
	v := &g.reader
	k := i.readUI
	if v.fresh {
		if !i.confirm && !i.mouseHold && !i.padHeld && !i.ok && !i.click && !i.interact {
			v.fresh = false
		}
		return nil
	}
	if i.guide || i.back && !k.controls || i.pause || v.mode == viReference && k.vietnamese || v.mode == controlsReference && k.controls {
		g.referenceLeave()
		return nil
	}
	if k.vietnamese || k.controls {
		tgt := viReference
		if k.controls {
			tgt = controlsReference
		}
		g.referenceMode(tgt, true)
		return nil
	}
	if i.click || i.release {
		if i.ok {
			g.pressedButton = 0
			return nil
		}
		hit := g.refHit(i)
		if g.clickButton(i, hit) {
			g.refAct(hit)
		}
		return nil
	}
	if v.mode == fieldReference {
		switch {
		case i.bagLeft || i.up:
			v.focus = 0
			g.pressedButton = 0
		case i.bagRight || i.down:
			v.focus = 1
			g.pressedButton = 0
		case i.ok:
			g.refAct(refGuide + v.focus)
		}
		return nil
	}
	if v.mode == viReference && (k.tabNext || k.tabPrev || k.padNext) {
		g.refAct(refScale)
		return nil
	}
	if i.bagLeft || i.bagRight || v.mode == controlsReference && k.any() {
		step := 0
		if i.bagLeft || k.tabPrev || k.padPrev {
			step = -1
		} else if i.bagRight || k.tabNext || k.padNext {
			step = 1
		}
		if step != 0 {
			g.refChangeTab(step)
			return nil
		}
	}
	part, pages := g.refChunk()
	was := *part
	if i.bagHome {
		*part = 0
	} else if i.bagEnd {
		*part = pages - 1
	} else {
		// LB/RB also update the hotbar roll in native polling; ignore that synthetic
		// wheel here when it was really a controller edge.
		wheel := i.roll
		if k.padNext || k.padPrev {
			wheel = 0
		}
		d := guide.Delta(i.up || i.bagPagePrev && !k.padPrev, i.down || i.bagPageNext && !k.padNext, wheel, g.refFrame().contains(i.mx, i.my))
		*part = max(0, min(pages-1, *part+d))
	}
	if *part != was {
		g.pressedButton = 0
	}
	return nil
}
func (g *Game) referenceSmoke(scene string) bool {
	switch scene {
	case "guide-vi", "guide-large", "guide-market", "guide-save", "controls", "controls-town":
	default:
		return false
	}
	g.referenceOpen(viReference, playing)
	v := &g.reader
	v.fresh = false
	switch scene {
	case "guide-large":
		v.large = true
		g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
		g.state.Animals[0] = farm.Animal{Kind: farm.Chicken}
		g.state.Inv[farm.Wheat] = 2
	case "guide-market":
		v.chapter = int(guide.TownWorkshop)
	case "guide-save":
		v.chapter = int(guide.SaveProfile)
	case "controls", "controls-town":
		v.mode = controlsReference
		if scene == "controls-town" {
			v.category = int(guide.Town)
			g.activePad = true
		}
	}
	g.state.Day = 4
	if scene != "guide-large" {
		g.state.Inv[farm.Wheat] = 8
	}
	return true
}
func readerPageLabel(page, pages int, vi bool) string {
	if vi {
		return fmt.Sprintf("Trang %d/%d", page+1, pages)
	}
	return fmt.Sprintf("Page %d/%d", page+1, pages)
}

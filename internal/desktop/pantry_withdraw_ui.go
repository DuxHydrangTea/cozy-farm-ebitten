package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/pantry"
	"github.com/hajimehoshi/ebiten/v2"
)

type pantryWithdrawView struct {
	review                  pantry.WithdrawReview
	shown, pressed          pantry.WithdrawPlan
	pressReady, smokeReview bool
}

// Kept outside the recipe-button range; the same screen-wide pointer witness
// never lets a Pantry pickup reuse a Compost or recipe-row press.
const pantryWithdrawHit = 476

func pantryWithdrawBox(w int) box {
	p := artisanBox(w)
	return box{p.x + 23, p.y + 404, 294, 23}
}

func (g *Game) pantryWithdrawContext() pantry.WithdrawContext {
	return pantry.WithdrawContext{
		InPantry:        g.menu == artisanPanel && !g.artisan.compost && g.artisan.origin != merchant,
		ProfileRevision: g.state.RosterRevision,
	}
}

func (g *Game) pantryWithdrawQuote() pantry.WithdrawPlan {
	return pantry.QuoteWithdraw(&g.state, g.artisan.index, g.artisan.count, g.pantryWithdrawContext())
}
func (g *Game) pantryWithdrawClear() {
	v := &g.artisan.withdraw
	v.review.Clear()
	v.pressed = pantry.WithdrawPlan{}
	v.pressReady = false
	if g.pressedButton == pantryWithdrawHit {
		g.pressedButton = 0
	}
}
func (g *Game) pantryWithdrawPaint() {
	a := &g.artisan
	w := &a.withdraw
	w.shown = g.pantryWithdrawQuote()
	if g.opt.Smoke && w.smokeReview {
		w.smokeReview = false
		w.review.Begin(&g.state, a.index, a.count, g.pantryWithdrawContext())
		w.review.ObserveNeutral() // scripted evidence, no live transaction
	}
}
func (g *Game) pantryWithdrawNeutral(i input, browsing bool) {
	if !i.ok && !i.interact && !i.confirm && !i.padHeld && !i.click && !i.release && !i.mouseHold && !browsing {
		g.artisan.withdraw.review.ObserveNeutral()
	}
}
func (g *Game) pantryWithdrawPress(hit int) {
	a := &g.artisan
	w := &a.withdraw
	w.pressReady = hit == pantryWithdrawHit && a.painted
	w.pressed = w.shown
}
func (g *Game) pantryWithdrawRelease(hit int) {
	w := &g.artisan.withdraw
	ok := w.pressReady && hit == pantryWithdrawHit
	w.pressReady = false
	if ok {
		if w.pressed != w.shown {
			g.pantryWithdrawChanged()
			return
		}
		g.pantryWithdrawAct()
	}
}

func (g *Game) pantryWithdrawChanged() {
	g.pantryClear()
	g.artisan.result = g.tr("Stock changed. Review again.", "Kho đã đổi. Hãy xem lại.")
}

func (g *Game) pantryWithdrawAct() {
	a := &g.artisan
	w := &a.withdraw
	if a.compost || !a.painted || g.opt.Smoke {
		return
	}
	c := g.pantryWithdrawContext()
	if w.shown != g.pantryWithdrawQuote() {
		g.pantryWithdrawChanged()
		return
	}
	if w.review.Quote().Status != pantry.WithdrawReady {
		if w.review.Begin(&g.state, a.index, a.count, c) == pantry.WithdrawReviewed {
			a.result = ""
			a.painted = false // the exact line items must be displayed before a fresh confirmation
		}
		return
	}
	total := w.review.Quote().Total
	switch w.review.Confirm(&g.state, a.index, a.count, c) {
	case pantry.WithdrawStale:
		g.pantryWithdrawChanged()
	case pantry.WithdrawDone:
		g.pantryClear()
		a.result = fmt.Sprintf(g.tr("Moved %d to bag. Craft at workshop.", "Đã lấy %d vào túi. Chế biến ở xưởng."), total)
	}
}

func (g *Game) pantryWithdrawCaption() (label string, ready bool) {
	a := &g.artisan
	w := &a.withdraw
	p := w.shown
	if a.result != "" {
		return a.result, p.Status == pantry.WithdrawReady
	}
	switch p.Status {
	case pantry.WithdrawReady:
		if w.review.Quote() == p {
			return fmt.Sprintf(g.tr("Confirm %d from chest", "Xác nhận lấy %d từ rương"), p.Total), true
		}
		return fmt.Sprintf(g.tr("Review %d from chest", "Xem trước lấy %d từ rương"), p.Total), true
	case pantry.WithdrawShort:
		return g.tr("Chest is short. Nothing will move.", "Rương không đủ. Không chuyển món nào."), false
	case pantry.WithdrawBagFull:
		return g.tr("Not enough bag room.", "Túi không đủ chỗ."), false
	case pantry.WithdrawNothing:
		return g.tr("All ingredients already in bag.", "Túi đã có đủ nguyên liệu."), false
	case pantry.WithdrawLocked:
		return g.tr("Recipe is locked.", "Công thức chưa mở khóa."), false
	default:
		return g.tr("Stand by the farmhouse chest.", "Đứng cạnh rương nhà nông trại."), false
	}
}

// Show both actual balances on every ingredient row in the reviewed transfer.
// Including zero-deficit rows makes it explicit what will not be moved.
func (g *Game) pantryWithdrawLine(q pantry.Ingredient) (source, stock string, reviewing bool) {
	w := &g.artisan.withdraw
	p := w.review.Quote()
	if p.Status != pantry.WithdrawReady || p != w.shown || q.Item <= 0 || q.Item >= farm.NumItems {
		return
	}
	n := p.Amounts[q.Item]
	if n == 0 {
		source = g.tr("Already in bag · no pickup", "Đã đủ trong túi · không lấy")
	} else {
		source = fmt.Sprintf(g.tr("Take +%d from chest", "Lấy +%d từ rương"), n)
	}
	stock = fmt.Sprintf(g.tr("Bag %d→%d · chest %d→%d", "Túi %d→%d · rương %d→%d"), q.Bag, q.Bag+n, q.Chest, q.Chest-n)
	return source, stock, true
}

func (g *Game) pantryWithdrawDraw(dst *ebiten.Image) {
	b := pantryWithdrawBox(g.w)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	label, ready := g.pantryWithdrawCaption()
	bg, ink := track, deep
	if ready {
		bg, ink = deep, cream
	}
	fill(dst, x, y, w, h, bg)
	if ready {
		fill(dst, x+2, y+3, 3, h-6, gold)
	}
	g.fitLabel(dst, x+10, y+3, w-20, label, 14, ink)
}

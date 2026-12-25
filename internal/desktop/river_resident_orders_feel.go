package desktop

import (
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Transient presentation state for this modal only. Never persisted and never
// advanced by Draw or the farm clock. Input geometry stays fixed at every tick.
const (
	residentOpenTicks       = 8
	residentFocusTicks      = 9
	residentTapTicks        = 7
	residentDeliveryTicks   = 54
	residentCoinFlightTicks = 37
)

type residentOrderFeel struct {
	reduced                                   bool
	openLeft                                  int
	hover, focusID, focusLeft, tapID, tapLeft int
	lastSequence                              uint64
	deliveryOffer                             string
	deliveryCoins, deliveryAge                int
}

func newResidentOrderFeel() residentOrderFeel { return residentOrderFeel{openLeft: residentOpenTicks} }
func (f *residentOrderFeel) advance() {
	f.openLeft = max(0, f.openLeft-1)
	f.focusLeft = max(0, f.focusLeft-1)
	f.tapLeft = max(0, f.tapLeft-1)
	if f.deliveryOffer != "" {
		f.deliveryAge++
		if f.deliveryAge >= residentDeliveryTicks {
			f.deliveryOffer = ""
			f.deliveryCoins = 0
			f.deliveryAge = 0
		}
	}
}
func (f *residentOrderFeel) settle() {
	// Focus loss or capture of an intentionally static state ends motion;
	// the last sequence guard survives while this modal is open.
	f.openLeft, f.hover, f.focusID, f.focusLeft, f.tapID, f.tapLeft = 0, 0, 0, 0, 0, 0
	f.deliveryOffer, f.deliveryCoins, f.deliveryAge = "", 0, 0
}
func (f *residentOrderFeel) focus(id int) {
	f.focusID, f.focusLeft = id, residentFocusTicks
	if f.reduced {
		f.focusLeft = 0
	}
	f.hover = 0
}
func (f *residentOrderFeel) tap(id int) {
	if !f.reduced {
		f.tapID, f.tapLeft = id, residentTapTicks
	}
}
func (f *residentOrderFeel) deliver(offer string, event r.EconomyEvent) {
	// This method is called only after the real B0 commit succeeded. A stale,
	// cancelled or duplicated ticket cannot trigger success. The sequence guard
	// also protects a repeated presentation callback while the board remains open.
	if offer == "" || event.Sequence == 0 || event.Sequence <= f.lastSequence || event.Transaction.EventKind != r.EventOrderFulfilled || event.Transaction.SourceID != offer {
		return
	}
	f.lastSequence = event.Sequence
	if f.reduced {
		return
	}
	f.deliveryOffer = offer
	f.deliveryCoins = max(0, event.Transaction.CoinDelta)
	f.deliveryAge = 0
}
func (f residentOrderFeel) scrim() rgb {
	if f.reduced {
		return rgb{15, 32, 25, 178}
	}
	progress := float64(f.openLeft) / residentOpenTicks
	return rgb{15, 32, 25, uint8(math.Round(178 - 30*progress*progress*(3-2*progress)))}
}
func (f residentOrderFeel) pressedOffset(id, pressed int, enabled bool) int {
	if !enabled || f.reduced {
		return 0
	}
	if pressed == id && f.hover == id {
		return 2
	}
	if f.tapID == id && f.tapLeft >= residentTapTicks-3 {
		return 1
	}
	return 0
}
func (f residentOrderFeel) focusStroke(id int) float64 {
	if f.focusID == id && f.focusLeft >= residentFocusTicks-4 {
		return 4
	}
	return 3
}
func (f residentOrderFeel) checkScale(offer string) float64 {
	if offer == f.deliveryOffer && offer != "" && f.deliveryAge < 16 {
		return 1 + .22*math.Sin(math.Pi*float64(f.deliveryAge+1)/16)
	}
	return 1
}
func (f residentOrderFeel) walletPulse() bool {
	return f.deliveryOffer != "" && f.deliveryCoins > 0 && f.deliveryAge >= residentCoinFlightTicks && f.deliveryAge < residentDeliveryTicks
}
func residentMix(a, b rgb, t float64) rgb {
	blend := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return rgb{blend(a.R, b.R), blend(a.G, b.G), blend(a.B, b.B), blend(a.A, b.A)}
}

// A short path in deliberately reserved clear space: up the right gutter,
// across the gap below the header and into the wallet's right edge. No moving
// button or hit target, no particles over ingredient, reward or status text.
func residentCoinPoint(age, delay int) (x, y float64, ok bool) {
	t := age - delay
	if t < 0 || t >= residentCoinFlightTicks {
		return 0, 0, false
	}
	smooth := func(x float64) float64 { return x * x * (3 - 2*x) }
	switch {
	case t < 22:
		return 1119, 510 + (154-510)*smooth(float64(t)/22), true
	case t < 32:
		return 1119 + (1007-1119)*smooth(float64(t-22)/10), 154, true
	default:
		return 1007, 154 + (123-154)*smooth(float64(t-32)/5), true
	}
}
func (g *riverGame) drawResidentCheck(dst *e.Image, x, y float64, offer string) {
	z := g.residentOrders.feel.checkScale(offer)
	dot(dst, x, y, 10*z, farmGreen)
	stroke(dst, x-4*z, y, x-1*z, y+3*z, 2.5*z, cream)
	stroke(dst, x-1*z, y+3*z, x+5*z, y-4*z, 2.5*z, cream)
}
func (g *riverGame) drawResidentDeliveryFeel(dst *e.Image) {
	f := g.residentOrders.feel
	if f.deliveryOffer == "" || f.deliveryCoins <= 0 {
		return
	}
	// The wallet already shows the real balance; these are at most three visual
	// tokens, not a second payment, fake quantity or delayed balance animation.
	for _, delay := range []int{0, 4, 8} {
		if x, y, ok := residentCoinPoint(f.deliveryAge, delay); ok {
			dot(dst, x, y, 5, gold)
			dot(dst, x, y, 3.5, maize)
			fill(dst, x-2, y-2, 2, 2, farmCream)
		}
	}
	if f.walletPulse() {
		progress := float64(f.deliveryAge-residentCoinFlightTicks) / float64(residentDeliveryTicks-residentCoinFlightTicks)
		border(dst, 714, 102, 294, 35, 2, residentMix(farmAmber, farmGreen, progress))
	}
}
func (g *riverGame) drawResidentBoardButton(dst *e.Image, b farmButton) {
	p := &g.residentOrders
	x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
	bg, ink := invGreen, white
	if !b.enabled {
		bg, ink = farmLine, farmMuted
	} else if p.feel.hover == b.id {
		bg = residentMix(invGreen, farmAmber, .20)
	}
	if b.enabled && p.pressed == b.id && p.feel.hover == b.id {
		bg = residentMix(invGreen, farmGreen, .45)
	}
	shift := float64(p.feel.pressedOffset(b.id, p.pressed, b.enabled))
	if shift > 0 {
		fill(dst, x, y, w, h, farmGreen)
		fill(dst, x+shift, y+shift, w-2*shift, h-shift, bg)
	} else {
		fill(dst, x, y, w, h, bg)
	}
	if b.enabled && p.focus == b.id {
		border(dst, x, y, w, h, p.feel.focusStroke(b.id), farmAmber)
	}
	g.ui.center(dst, x+w/2, y+(h-20)/2+shift, b.label, 17, ink)
}

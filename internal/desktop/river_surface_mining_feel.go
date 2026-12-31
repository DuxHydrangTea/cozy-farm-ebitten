package desktop

import (
	"fmt"
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	miningImpactLife  = 20
	miningReceiptLife = 72
)

type riverMiningImpact struct {
	id                   string
	cell                 r.Cell
	item                 r.FarmItem
	hits, remaining, age int
}

type riverMiningReceipt struct {
	count, age int
}

// Presentation only. The StrikeSurface result/receipt is the sole producer;
// loading a node delta or moving to its tile cannot reconstruct feedback.
type riverMiningFeel struct {
	owner    *r.State
	impact   riverMiningImpact
	receipt  [2]riverMiningReceipt
	sequence uint64
}

var riverMiningReceiptItems = [...]r.FarmItem{r.StoneItem, r.OreItem}

// Modal navigation settles only the visuals; keep the event sequence watermark.
func (f *riverMiningFeel) settle() {
	f.impact = riverMiningImpact{}
	f.receipt = [2]riverMiningReceipt{}
}

func (g *riverGame) settleMiningModal() {
	if g.collectionModal() || g.saveExit.open || g.mapOpen || g.help || g.build || g.inv.open || g.cropPicker || g.farmPanel.open || g.residentOrders.open || g.fishingModal() || (g.s != nil && g.s.InTown()) {
		g.miningFeel.settle()
	}
}

// Save/exit and focus loss can consume a release edge. Every extant
// Clear gesture loses authorization to mine, independently of its aim.
// Keep the legacy charge intact: only release on a surface node is denied.
// A committed impact is never undone or repeated.
func (g *riverGame) interruptMiningInput() {
	g.miningFeel.settle()
	if g.tool == r.Clear && !g.build && (g.held > 0 || g.mouseWorld) {
		g.miningReleaseDenied = true
	}
	if a := g.swing; a != nil && a.mining.farm != nil && a.tick < poseTicks {
		g.swing = nil
	}
}

func (g *riverGame) settleMiningUpdate(focused bool) {
	if g.saveExit.open || !focused {
		g.interruptMiningInput()
	}
	g.settleMiningModal()
}
func (g *riverGame) miningMotion() bool {
	return g.ui == nil || !g.ui.reduced
}

func (f *riverMiningFeel) advance(s *r.State) {
	if f.owner != s || s.InTown() {
		*f = riverMiningFeel{}
		return
	}
	if f.impact.id != "" {
		f.impact.age++
		if f.impact.age == miningImpactLife {
			f.impact = riverMiningImpact{}
		}
	}
	for i := range f.receipt {
		q := &f.receipt[i]
		if q.count > 0 {
			q.age++
			if q.age == miningReceiptLife {
				*q = riverMiningReceipt{}
			}
		}
	}
}

func (f *riverMiningFeel) struck(s *r.State, n r.SurfaceResource) {
	if f.owner != s {
		*f = riverMiningFeel{owner: s}
	}
	f.impact = riverMiningImpact{id: n.ID, cell: n.Anchor, item: n.Item, hits: n.Hits, remaining: n.Remaining - 1}
}

func (f *riverMiningFeel) collected(s *r.State, n r.SurfaceResource, event r.EconomyEvent) {
	tx := event.Transaction
	if f.owner != s || event.Sequence == 0 || event.Sequence <= f.sequence ||
		tx.EventKind != r.EventItemObtained || tx.SourceID != n.ID || len(tx.Outputs) != 1 ||
		tx.Outputs[0].Item != n.Item || tx.Outputs[0].Quantity != n.Quantity || n.Quantity <= 0 {
		return
	}
	for i, item := range riverMiningReceiptItems {
		if item == n.Item {
			f.sequence = event.Sequence
			// Fixed slots preserve both materials on rapid collects; nearby
			// packets of the same material update the visible subtotal.
			f.receipt[i].count += tx.Outputs[0].Quantity
			f.receipt[i].age = 0
			return
		}
	}
}

func (g *riverGame) miningRecoil(n r.SurfaceResource) int {
	f := &g.miningFeel
	x := f.impact
	if !g.miningMotion() || f.owner != g.renderState() || x.id != n.ID || x.remaining != n.Remaining || x.age >= 7 {
		return 0
	}
	return [...]int{1, 1, 0, -1, -1, 0, 0}[x.age]
}

// Keep the receipt lane fixed below the waypoint card and F8 legend,
// above the toolbar. Coordinates are the authored 1280×720 logical screen.
func miningReceiptBounds(i int) box {
	return box{1050, 430 + 38*i, 155, 32}
}

func (g *riverGame) drawMiningFeel(dst *e.Image, cam riverCamera) {
	f := &g.miningFeel
	if f.owner != g.s || g.collectionModal() || g.build || g.help || g.mapOpen || g.inv.open || g.cropPicker || g.farmPanel.open || g.saveExit.open || g.fishingModal() {
		return
	}
	x := f.impact
	if x.id != "" {
		p := x.cell.Center()
		px, py := int(2*p.X)-cam.x, int(2*p.Y)-cam.y
		if x.remaining > 0 {
			// Notches communicate strokes without relying on color.
			w := x.hits*7 + 5
			fill(dst, float64(px-w/2), float64(py-25), float64(w), 10, bark)
			for i := range x.hits {
				h, ink := 3., farmMuted
				if i < x.remaining {
					h, ink = 6, maize
				}
				fill(dst, float64(px-w/2+4+i*7), float64(py-17)-h, 4, h, ink)
			}
		} else if im := g.art[surfaceResourceIcon(x.item)]; im != nil && g.miningMotion() {
			// One brief pickup arc, shorter than a swing; the HUD receipt
			// persists long enough to read without delaying the next action.
			t := float64(x.age) / float64(miningImpactLife-1)
			fromX, fromY := float64(px), float64(py)
			toX, toY := float64(cam.px-cam.x), float64(cam.py-cam.y-13)
			ease := t * t * (3 - 2*t)
			xx := fromX + (toX-fromX)*ease
			yy := fromY + (toY-fromY)*ease - 58*t*(1-t)
			blitRiver(dst, im, int(math.Round(xx))-8, int(math.Round(yy))-8, float32(min(1, 5*(1-t))))
		}
	}
	for i, q := range f.receipt {
		if q.count == 0 {
			continue
		}
		item := riverMiningReceiptItems[i]
		// Passive HUD: no clickable region, no layout shift when F8 or
		// the waypoint is toggled.
		b := miningReceiptBounds(i)
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bark)
		c := farmLine
		if q.age < 12 {
			c = maize
		}
		fill(dst, float64(b.x), float64(b.y), 3, float64(b.h), c)
		if im := g.art[surfaceResourceIcon(item)]; im != nil {
			blitRiver(dst, im, b.x+11, b.y+8, 1)
		}
		g.ui.fitLabel(dst, float64(b.x+34), float64(b.y+5), float64(b.w-42), fmt.Sprintf("+%d %s", q.count, item.Name()), 18, cream)
	}
}

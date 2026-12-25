package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const forgeReceiptLife = 54

type riverForgeReceipt struct {
	sequence uint64
	age      int
	paid     r.ToolUpgradePrice
	spark    bool
}

func (p *riverForgePanel) showReceipt(offer r.ToolUpgradeOffer, event r.EconomyEvent) {
	tx := event.Transaction
	if event.Sequence == 0 || tx.EventKind != r.EventUpgrade || tx.SourceID != "tool:"+string(offer.Tool)+"/tier:1" ||
		-tx.CoinDelta != offer.Price.Coins || -tx.WoodDelta != offer.Price.Wood ||
		len(tx.Inputs) != 1 || tx.Inputs[0].Item != r.OreItem || tx.Inputs[0].Quantity != offer.Price.Ore {
		return
	}
	for i, t := range forgeTools {
		if t.id == offer.Tool && event.Sequence > p.receipts[i].sequence {
			p.receipts[i] = riverForgeReceipt{sequence: event.Sequence, paid: offer.Price, spark: true}
			return
		}
	}
}

// A save-exit overlay can interrupt this panel. Settle feedback rather
// than suspending it and replaying it after the overlay is dismissed.
func (g *riverGame) settleForgeOverlay() {
	if g.saveExit.open {
		g.forge.settleReceipts()
	}
}

func (p *riverForgePanel) settleSparks() {
	for i := range p.receipts {
		p.receipts[i].spark = false
	}
}

func (p *riverForgePanel) settleReceipts() {
	p.settleSparks()
	for i := range p.receipts {
		if p.receipts[i].sequence != 0 {
			p.receipts[i].age = forgeReceiptLife
		}
	}
}
func (g *riverGame) forgePressDip(active bool, id int) float64 {
	if active && g.forge.pressed == id && (g.ui == nil || !g.ui.reduced) {
		return 2
	}
	return 0
}

func (p *riverForgePanel) advanceReceipts() {
	for i := range p.receipts {
		q := &p.receipts[i]
		if q.visible() {
			q.age++
		}
	}
}

func (q riverForgeReceipt) visible() bool {
	return q.sequence != 0 && q.age < forgeReceiptLife
}

func forgeReceiptBadge(card box) box { return box{card.x + card.w - 67, card.y + 12, 55, 27} }

var forgeReceiptLine = box{326, 448, 625, 19}
var forgeStatusLine = box{326, 423, 626, 23}

func (g *riverGame) drawForgeReceiptMarker(dst *e.Image, i int, x, y, w, h float64) {
	q := g.forge.receipts[i]
	if !q.visible() {
		return
	}
	// The card never moves. A short inset highlight and a readable,
	// stationary marker leave the next tool available simultaneously.
	if q.age < 18 && (g.ui == nil || !g.ui.reduced) {
		border(dst, x+4, y+4, w-8, h-8, 2, maize)
	}
	b := forgeReceiptBadge(forgeBoxes[forgeAxe+i])
	fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), farmGreen)
	g.ui.center(dst, float64(b.x)+float64(b.w)/2, float64(b.y+3), "+1 cấp", 14, cream)
	// Reserved lower-right corner below the static receipt badge.
	if q.spark && g.forgeHere() && g.forge.ticket == nil && !g.saveExit.open && !g.affinityModal() {
		g.drawOriginalFX(dst, "forge_sparks", q.age, int(x+w)-32, int(y+h)-11, 2)
	}
}

func (q riverForgeReceipt) label() string {
	return fmt.Sprintf("Đã trả %d xu · %d gỗ · %d quặng", q.paid.Coins, q.paid.Wood, q.paid.Ore)
}

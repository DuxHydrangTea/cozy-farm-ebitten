package desktop

import (
	"fmt"

	originalfx "cozyfarm.local/golang/internal/desktop/art/original_fx"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// These clocks and images are renderer-only. Never persisted, and never
// drive game time, processing queues, input, or transaction acceptance.
type riverOriginalFX struct {
	owner          *r.State
	discoveryLife  int
	discoveryScope string
	steamAge       int
}
type originalFXSnapshot struct {
	owner   *r.State
	count   int
	cursor  uint64
	focused bool
}

func (g *riverGame) originalFXReduced() bool { return g.ui != nil && g.ui.reduced }
func originalFXFrame(name string, age int, reduced bool) (int, bool) {
	fx, err := originalfx.Load(name)
	if err != nil || age < 0 {
		return 0, false
	}
	spec := fx.Spec()
	if !spec.Loop && age >= spec.DurationTicks {
		return 0, false
	}
	if reduced {
		return -1, true
	}
	return (age / spec.TicksPerFrame) % spec.Frames, true
}

// Cache one image per used key/frame. No Draw changes any animation clock.
func (g *riverGame) drawOriginalFX(dst *e.Image, name string, age, x, y, scale int) bool {
	index, ok := originalFXFrame(name, age, g.originalFXReduced())
	if !ok || dst == nil || scale <= 0 {
		return false
	}
	fx, err := originalfx.Load(name)
	if err != nil {
		return false
	}
	if g.art == nil {
		g.art = map[string]*e.Image{}
	}
	key := fmt.Sprintf("originalfx:%s:%d", name, index)
	img := g.art[key]
	if img == nil {
		if index < 0 {
			img = e.NewImageFromImage(fx.Reduced())
		} else {
			f, err := fx.Frame(index)
			if err != nil {
				return false
			}
			img = e.NewImageFromImage(f)
		}
		g.art[key] = img
	}
	spec := fx.Spec()
	op := e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(float64(scale), float64(scale))
	op.GeoM.Translate(float64(x-scale*spec.Anchor.X), float64(y-scale*spec.Anchor.Y))
	dst.DrawImage(img, &op)
	return true
}

// Snapshot only across a synchronous authoritative Update. Merely loading or
// reopening an overlay never produces a delta; failed writes roll back first.
func (g *riverGame) originalFXSnapshot(focused bool) originalFXSnapshot {
	q := originalFXSnapshot{owner: g.s, focused: focused}
	if g.s != nil && g.s.Collection != nil {
		q.count = len(g.s.Collection.Discoveries)
		q.cursor = g.s.Collection.Cursor
	}
	return q
}
func (g *riverGame) originalFXScope() string {
	switch {
	case g.s == nil || g.saveExit.open || g.affinityModal() || g.gardenModal() || g.help || g.mapOpen || g.build || g.cropPicker || g.cropReview != nil:
		return ""
	case g.collectionModal():
		if g.journalUI.preview.action != "" {
			return ""
		}
		return "collection"
	case g.kitchenPanel.owner == g.s:
		if g.kitchenPanel.ticket != nil || g.kitchenPanel.picker != 0 {
			return ""
		}
		return "kitchen"
	case g.farmPanel.open:
		p := &g.farmPanel
		if p.timedStart != nil || p.timedCollect != nil || p.send.open || p.stall.open || p.confirm {
			return ""
		}
		return fmt.Sprintf("farm-panel:%d:%d", p.mode, p.object)
	case g.fishingModal():
		return "fishing"
	case g.forge.owner != nil || g.residentOrders.open || g.marketPanel.mode != 0 || g.townTrade.open || g.townUI.bag || g.inv.open:
		return ""
	case g.s.InInterior():
		return ""
	case g.s.InTown():
		return "town"
	default:
		return "farm"
	}
}
func (g *riverGame) originalSteamActive() bool {
	scene := g.renderState()
	p := &g.kitchenPanel
	if scene == nil || p.owner != scene || !scene.InTown() || !scene.AtKitchen() || p.ticket != nil || p.picker != 0 || g.saveExit.open || g.affinityModal() || g.gardenModal() || g.collectionModal() || g.marketPanel.mode != 0 || g.residentOrders.open || g.forge.owner != nil || g.fishingModal() || g.mapOpen || g.help {
		return false
	}
	for _, j := range scene.KitchenJobs() {
		if j.Phase(scene.Minutes) == r.ProcessingWorking {
			return true
		}
	}
	return false
}
func (g *riverGame) discardOriginalHoe() {
	live := g.effects[:0]
	for _, fx := range g.effects {
		if fx.tool != r.Hoe {
			live = append(live, fx)
		}
	}
	g.effects = live
}
func (g *riverGame) beginOriginalFX(focused bool) originalFXSnapshot {
	f := &g.originalFX
	if f.owner != g.s {
		g.discardOriginalHoe()
		*f = riverOriginalFX{owner: g.s}
	}
	scope := g.originalFXScope()
	if !focused || scope != "farm" {
		g.discardOriginalHoe()
	}
	if !focused || g.saveExit.open || scope != f.discoveryScope {
		f.discoveryLife = 0
	}
	if f.discoveryLife > 0 {
		f.discoveryLife--
	}
	if !focused || g.affinityModal() || g.gardenModal() {
		g.forge.settleSparks()
	}
	if focused && g.originalSteamActive() && !g.originalFXReduced() {
		f.steamAge = (f.steamAge + 1) % 45
	} else {
		f.steamAge = 0
	}
	return g.originalFXSnapshot(focused)
}
func (g *riverGame) endOriginalFX(before originalFXSnapshot, focused bool) {
	f := &g.originalFX
	after := g.originalFXSnapshot(focused)
	scope := g.originalFXScope()
	if !focused || scope != "farm" {
		g.discardOriginalHoe()
	}
	if !focused || g.affinityModal() || g.gardenModal() {
		g.forge.settleSparks()
	}
	if before.owner == nil || before.owner != after.owner || f.owner != after.owner {
		g.discardOriginalHoe()
		*f = riverOriginalFX{owner: after.owner}
		return
	}
	if !focused || scope == "" || scope != f.discoveryScope {
		f.discoveryLife = 0
	}
	// Cursor AND unique entry count must increase on the same owner.
	// Claims/duplicate catches change count or cursor differently; previews,
	// cancel, opening overlays and save-load do not meet both criteria.
	if focused && before.focused && scope != "" && after.cursor > before.cursor && after.count > before.count {
		f.discoveryLife = 30
		f.discoveryScope = scope
	}
	if !g.originalSteamActive() {
		f.steamAge = 0
	}
}
func (g *riverGame) drawOriginalSteamFX(dst *e.Image) {
	if g.originalSteamActive() {
		// Empty header rail between title and calendar, no control/label.
		g.drawOriginalFX(dst, "cooking_steam", g.originalFX.steamAge, 596, 133, 2)
	}
}
func (g *riverGame) drawOriginalDiscoveryFX(dst *e.Image) {
	f := &g.originalFX
	if f.owner != g.s || f.discoveryLife <= 0 || f.discoveryScope != g.originalFXScope() {
		return
	}
	// Gap between save toast and right status panel, above modal content.
	g.drawOriginalFX(dst, "discovery_twinkle", 30-f.discoveryLife, 930, 28, 2)
}

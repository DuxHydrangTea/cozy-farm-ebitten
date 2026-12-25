package desktop

import (
	"fmt"
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Presentation only: no timers, tickets or effects are persisted. The clock
// snapshot distinguishes an observed live finish from jobs already ready on load.
type timedReadyKey struct {
	station string
	job     uint64
}

const timedReadyTicks = 36
const timedFlightTicks = 30
const timedLoadTicks = 20

type timedWorkshopFeel struct {
	owner        *r.State
	minute       int
	lastSequence uint64
	ready        map[timedReadyKey]int
}

type timedWorkshopActionFX struct {
	owner                        *r.State
	sequence                     uint64
	station                      string
	job                          uint64
	item                         r.FarmItem
	quantity, row, age, duration int
	collect                      bool
}

func timedJobProgress(j r.ProcessingJob, now int) float64 {
	if j.ReadyMinute <= j.StartMinute || now <= j.StartMinute {
		return 0
	}
	if now >= j.ReadyMinute {
		return 1
	}
	return float64(now-j.StartMinute) / float64(j.ReadyMinute-j.StartMinute)
}

func timedStationKey(s *r.State, i int) string {
	if s == nil || i < 0 || i >= len(s.Objects) || s.Objects[i].Processing == nil {
		return ""
	}
	return s.Objects[i].Processing.StationID
}

func (g *riverGame) timedMotionReduced() bool { return g.ui != nil && g.ui.reduced }

func (g *riverGame) timedPanelVisible() bool {
	p := &g.farmPanel
	return p.open && p.mode == farmWorkshop && p.timedOpen && !g.saveExit.open && !p.send.open && !p.stall.open
}

func (p *riverFarmPanel) clearTimedEffects() {
	p.timedEffects = [4]timedWorkshopActionFX{}
	p.timedEffectCount = 0
}

func (g *riverGame) bindTimedWorkshopFeel() bool {
	f, p, s := &g.timedFeel, &g.farmPanel, g.s
	if s != nil && f.owner == s && s.Minutes >= f.minute {
		return true
	}
	*f = timedWorkshopFeel{owner: s}
	if s != nil {
		f.minute = s.Minutes
		if s.Economy != nil {
			f.lastSequence = s.Economy.TransactionSeq
		}
	}
	p.clearTimedEffects()
	return false
}

func (g *riverGame) advanceTimedWorkshopFeel() {
	if !g.bindTimedWorkshopFeel() {
		return
	}
	f, p, s := &g.timedFeel, &g.farmPanel, g.s
	if s.Minutes != f.minute {
		// Only inspect queues when game time actually advances. Pending pulses
		// survive a closed panel, but disappear with their job/station.
		var next map[timedReadyKey]int
		for _, o := range s.Objects {
			q := o.Processing
			if q == nil {
				continue
			}
			for _, j := range q.Jobs {
				key := timedReadyKey{q.StationID, j.ID}
				if j.Phase(s.Minutes) != r.ProcessingReady {
					continue
				}
				n := f.ready[key]
				if j.ReadyMinute > f.minute {
					n = timedReadyTicks
				}
				if n > 0 && !g.timedMotionReduced() {
					if next == nil {
						next = make(map[timedReadyKey]int)
					}
					next[key] = n
				}
			}
		}
		f.ready, f.minute = next, s.Minutes
	}
	// Reduced motion uses only the static Ready state. Consume queued motion
	// here even if the game clock has not changed, so re-enabling animation
	// cannot replay an earlier finish.
	if g.timedMotionReduced() {
		f.ready = nil
		p.clearTimedEffects()
		return
	}
	station := ""
	if g.timedPanelVisible() {
		station = timedStationKey(s, p.object)
	}
	for key, n := range f.ready {
		if key.station != station {
			// Exactly timedReadyTicks means the live finish has not yet been
			// presented. Keep that notification for its first station view.
			// Once its countdown starts, hiding the panel or switching stations
			// consumes the remaining animation rather than freezing/replaying it.
			if n < timedReadyTicks {
				delete(f.ready, key)
			}
			continue
		}
		if n <= 1 {
			delete(f.ready, key)
		} else {
			f.ready[key] = n - 1
		}
	}
	if station == "" {
		p.clearTimedEffects()
		return
	}
	var next [4]timedWorkshopActionFX
	n := 0
	for _, fx := range p.timedEffects[:p.timedEffectCount] {
		fx.age++
		if fx.owner == s && fx.station == station && fx.age < fx.duration {
			next[n] = fx
			n++
		}
	}
	p.timedEffects, p.timedEffectCount = next, n
}

// The only producer of action FX is a successful committed transaction, not
// confirmation, preview, a persisted queue snapshot, or an inferred bag delta.
func (g *riverGame) timedCommitFeel(ev r.EconomyEvent, j r.ProcessingJob, row int, collect bool) {
	p := &g.farmPanel
	station := timedStationKey(g.s, p.object)
	if !g.timedPanelVisible() || station == "" || ev.Sequence == 0 || g.timedFeel.owner != g.s || g.s.Economy == nil || ev.Sequence != g.s.Economy.TransactionSeq || ev.Sequence <= g.timedFeel.lastSequence {
		return
	}
	// A receipt must match the exact station/job and expected event type.
	kind, suffix := r.EventEscrow, "start"
	if collect {
		kind, suffix = r.EventItemProcessed, "collect"
	}
	if ev.Transaction.EventKind != kind || ev.Transaction.SourceID != fmt.Sprintf("process:%s:%d:%s", station, j.ID, suffix) {
		return
	}
	if len(j.Outputs) != 1 {
		return
	}
	product := j.Outputs[0]
	if collect {
		if len(ev.Transaction.Outputs) != 1 || ev.Transaction.Outputs[0] != product {
			return
		}
		delete(g.timedFeel.ready, timedReadyKey{station, j.ID})
	}
	g.timedFeel.lastSequence = ev.Sequence
	if g.timedMotionReduced() {
		return
	}
	duration := timedLoadTicks
	if collect {
		duration = timedFlightTicks
	}
	// Two queue positions can be collected rapidly. Keep the animations
	// independent, but cap their number even under repeated start/collect.
	if p.timedEffectCount == len(p.timedEffects) {
		copy(p.timedEffects[:], p.timedEffects[1:])
		p.timedEffectCount--
	}
	p.timedEffects[p.timedEffectCount] = timedWorkshopActionFX{
		owner: g.s, sequence: ev.Sequence, station: station, job: j.ID,
		item: product.Item, quantity: product.Quantity, row: row, duration: duration, collect: collect,
	}
	p.timedEffectCount++
}

// rgb uses premultiplied RGBA. Keep translucent strokes within alpha rather
// than overbrightening the panel when the pulse fades.
func timedFeelTint(c rgb, alpha uint8) rgb {
	return rgb{uint8(uint16(c.R) * uint16(alpha) / 255), uint8(uint16(c.G) * uint16(alpha) / 255), uint8(uint16(c.B) * uint16(alpha) / 255), alpha}
}

func (g *riverGame) drawTimedJobFeel(dst *e.Image, j r.ProcessingJob, y float64) {
	phase := j.Phase(g.s.Minutes)
	progress := timedJobProgress(j, g.s.Minutes)
	c := farmBlue
	if phase == r.ProcessingReady {
		c = farmGreen
	}
	fill(dst, 774, y+54, 213, 5, farmLine)
	if progress > 0 {
		fill(dst, 774, y+54, math.Max(1, math.Floor(213*progress)), 5, c)
	}
	if phase == r.ProcessingReady {
		border(dst, 763, y, 235, 64, 2, farmGreen)
		key := timedReadyKey{timedStationKey(g.s, g.farmPanel.object), j.ID}
		if n := g.timedFeel.ready[key]; g.timedFeel.owner == g.s && n > 0 && !g.timedMotionReduced() {
			alpha := uint8(60 + 150*math.Sin(math.Pi*float64(n)/timedReadyTicks))
			border(dst, 765, y+2, 231, 60, 2, timedFeelTint(farmAmber, alpha))
		}
	}
	for _, fx := range g.farmPanel.timedEffects[:g.farmPanel.timedEffectCount] {
		if !fx.collect && fx.job == j.ID && fx.owner == g.s {
			border(dst, 765, y+2, 231, 60, 2, timedFeelTint(farmBlue, uint8(220*(1-float64(fx.age)/float64(fx.duration)))))
		}
	}
}

func timedFlightPosition(row, age int) (float64, float64) {
	t := math.Max(0, math.Min(1, float64(age)/timedFlightTicks))
	eased := t * t * (3 - 2*t)
	return 782 + (650-782)*eased, 310 + 77*float64(row) + (119-310-77*float64(row))*eased - 45*math.Sin(math.Pi*t)
}

const timedFlightChipWidth = 65
const timedFlightChipGap = 8

type timedFlightChip struct {
	fx   timedWorkshopActionFX
	x, y float64
}

// The newest receipt leaves the actual queue row without displacement.
// Older simultaneous flights make room to its left in receipt order. Even
// two row-zero collections one tick apart never hide each other's quantity.
// Packing right-to-left also keeps the older chips beside the bag on arrival.
func layoutTimedFlightChips(chips []timedFlightChip) {
	for i := len(chips) - 1; i >= 0; i-- {
		c := &chips[i]
		c.x, c.y = timedFlightPosition(c.fx.row, c.fx.age)
		if i+1 < len(chips) {
			c.x = math.Min(c.x, chips[i+1].x-timedFlightChipWidth-timedFlightChipGap)
		}
	}
}

func (g *riverGame) timedWorkshopFlightChips() ([4]timedFlightChip, int) {
	var chips [4]timedFlightChip
	n := 0
	station := timedStationKey(g.s, g.farmPanel.object)
	if !g.timedPanelVisible() || g.timedMotionReduced() || station == "" {
		return chips, n
	}
	for _, fx := range g.farmPanel.timedEffects[:g.farmPanel.timedEffectCount] {
		if !fx.collect || fx.owner != g.s || fx.station != station {
			continue
		}
		chips[n] = timedFlightChip{fx: fx}
		n++
	}
	layoutTimedFlightChips(chips[:n])
	return chips, n
}

func (g *riverGame) drawTimedWorkshopFlights(dst *e.Image) {
	chips, n := g.timedWorkshopFlightChips()
	for _, chip := range chips[:n] {
		fx, x, y := chip.fx, chip.x, chip.y
		// Cream chip keeps the quantity legible even over the dark header.
		fill(dst, x-17, y-17, timedFlightChipWidth, 34, farmCream)
		border(dst, x-17, y-17, timedFlightChipWidth, 34, 1, farmLine)
		// If the licensed atlas is absent, use product text rather than
		// inventing a sprite or showing two indistinguishable numbers.
		sheet := g.art["hotbarFood"]
		needHeight := 144
		if fx.item == r.FruitJuiceItem {
			needHeight = 128
		}
		if sheet == nil || sheet.Bounds().Dx() < 128 || sheet.Bounds().Dy() < needHeight {
			name := "Mứt"
			if fx.item == r.FruitJuiceItem {
				name = "Ép"
			}
			g.ui.fitLabel(dst, x-14, y-10, 30, name, 15, farmGreen)
		} else {
			g.farmIcon(dst, fx.item, x, y)
		}
		if fx.age >= timedFlightTicks-8 {
			// Land beside the bag readout; a real gain, not a second receipt.
			border(dst, 321, 98, 380, 33, 2, farmAmber)
		}
		g.ui.fitLabel(dst, x+18, y-10, 28, fmt.Sprintf("+%d", fx.quantity), 16, farmGreen)
	}
}

package desktop

import (
	"cozyfarm.local/golang/internal/errands"
	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
)

type errandView struct {
	active    bool
	plan      errands.Plan
	note      errands.CounterNote
	noteStop  errands.Stop
	noteState farm.State
}

const (
	eExit = 501 + iota
	eSpeed
	eReturn
	eCompare
	eClear
	ePin
	eApply
	eList    = 530
	eOrder   = 540
	eDone    = 550
	eEarlier = 560
	eLater   = 570
)

func (g *Game) openErrands() {
	v := &g.navView
	v.errand.active = true
	v.chores = false
	v.wait = true
	if !v.errand.plan.Focus.Valid() {
		v.errand.plan.Focus = errands.Seeds
	}
	v.errand.plan.Pump(&g.state)
	g.navCancelPointer()
}
func (g *Game) closeErrands() {
	v := &g.navView
	v.errand.active = false
	v.chores = false
	v.wait = true
	g.navCancelPointer()
}
func (g *Game) errandBox(id int) box {
	r := g.navFrame()
	if id == eExit {
		return box{r.x + r.w - 159, r.y + 13, 136, 33}
	}
	if id == eApply {
		return box{r.x + r.w - 178, r.y + 365, 155, 32}
	}
	if id >= eSpeed && id <= ePin {
		w := (r.w - 64) / 5
		return box{r.x + 24 + (id-eSpeed)*(w+4), r.y + 63, w, 34}
	}
	w := (r.w - 58) / 2
	for _, base := range []int{eList, eOrder, eDone, eEarlier, eLater} {
		k := id - base
		if k < 0 || k >= 5 {
			continue
		}
		b := box{r.x + 24, r.y + 135 + 39*k, w, 36}
		if base == eList {
			return b
		}
		b.x += w + 10
		switch base {
		case eOrder:
			return b
		case eDone:
			return box{b.x + w - 127, b.y + 5, 62, 26}
		case eEarlier:
			return box{b.x + w - 60, b.y + 5, 24, 26}
		case eLater:
			return box{b.x + w - 31, b.y + 5, 24, 26}
		}
	}
	return box{}
}
func (g *Game) errandHit(i input) int {
	if !g.navView.painted {
		return 0
	}
	d := &g.navView.errand.plan
	contains := func(id int) bool { return g.errandBox(id).contains(i.mx, i.my) }
	for _, id := range []int{eExit, eSpeed, eReturn, eCompare, eClear, ePin, eApply} {
		if id == eApply && (!d.Shortest || !d.Compare(&g.state).CanApply) {
			continue
		}
		if contains(id) {
			return id
		}
	}
	for j := 0; j < 5; j++ {
		if contains(eList + j) {
			return eList + j
		}
		if j >= d.Count {
			continue
		}
		for _, base := range []int{eEarlier, eLater, eDone, eOrder} {
			if contains(base + j) {
				return base + j
			}
		}
	}
	return 0
}
func (g *Game) errandAction(id int) {
	d := &g.navView.errand.plan
	switch {
	case id == eExit:
		g.closeErrands()
	case id == eSpeed:
		d.Sprint = !d.Sprint
	case id == eReturn:
		d.Back = (d.Back + 1) % 3
	case id == eCompare:
		d.Shortest = !d.Shortest
	case id == eClear:
		d.ClearOrRestore()
	case id == ePin:
		if s := d.Next(); s.Valid() {
			g.navView.guide.SetPin(nav.Pin{Place: s.Place()})
			g.navView.focus = s.Place()
		}
	case id == eApply:
		d.ApplyBest(&g.state)
	case id >= eList && id < eList+5:
		d.Toggle(errands.Stop(id - eList + 1))
	default:
		for _, base := range []int{eOrder, eDone, eEarlier, eLater} {
			j := id - base
			if j < 0 || j >= d.Count {
				continue
			}
			s := d.Order[j]
			d.Focus = s
			switch base {
			case eDone:
				d.Mark(s)
			case eEarlier:
				d.Shift(s, -1)
			case eLater:
				d.Shift(s, 1)
			}
			break
		}
	}
	g.pressedButton = 0
}
func (g *Game) errandStep(i input) error {
	v := &g.navView
	d := &v.errand.plan
	k := i.errand
	if i.back || i.pause || k.open {
		g.closeErrands()
		return nil
	}
	defer d.Pump(&g.state)
	if i.click || i.release {
		hit := g.errandHit(i)
		if g.clickButton(i, hit) {
			g.errandAction(hit)
		}
		return nil
	}
	if k.any() || i.up || i.down || i.bagLeft || i.bagRight || i.ok {
		g.pressedButton = 0
	}
	switch {
	case k.pin:
		g.errandAction(ePin)
	case k.speed:
		g.errandAction(eSpeed)
	case k.back:
		g.errandAction(eReturn)
	case k.shortest:
		g.errandAction(eCompare)
	case k.clear:
		g.errandAction(eClear)
	case k.next:
		d.NextFocus()
	case k.apply:
		g.errandAction(eApply)
	case i.up || i.down:
		step := 1
		if i.up {
			step = -1
		}
		d.Focus = errands.Stop(max(1, min(5, int(d.Focus)+step)))
		g.pressedButton = 0
	case k.done:
		d.Mark(d.Focus)
	case i.bagLeft:
		d.Shift(d.Focus, -1)
	case i.bagRight:
		d.Shift(d.Focus, 1)
	case i.ok:
		d.Toggle(d.Focus)
	}
	return nil
}
func (g *Game) setupErrandsSmoke(scene string) bool {
	if scene != "errands" && scene != "errands-best" {
		return false
	}
	g.navReset()
	g.openNavigation(false)
	g.openErrands()
	d := &g.navView.errand.plan
	g.state.Day = 4
	g.state.Clock = farm.Dusk - 9
	g.state.Inv[farm.Wheat] = 2
	d.Back = errands.Bed
	d.Toggle(errands.Recipes)
	d.Toggle(errands.Seeds)
	d.Toggle(errands.Tools)
	d.Toggle(errands.Market)
	d.Mark(errands.Tools)
	d.Focus = errands.Seeds
	d.Shortest = scene == "errands-best"
	// Smoke is presented immediately, unlike normal updates. The normal solver is still bounded per pump.
	for i := 0; i < 38 && d.Pump(&g.state); i++ {
	}
	g.navView.wait = false
	return true
}

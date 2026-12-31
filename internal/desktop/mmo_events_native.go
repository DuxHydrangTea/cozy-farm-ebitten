//go:build !js

package desktop

import "time"

// Coalescing queue, one slot per HUD channel. Preserve the last accepted
// value of a tick even when poll installs multiple snapshots. No raw
// command acknowledgements or prediction results grant rewards.
type mmoPresentationEvents struct {
	xp     mmoXPChanged
	notice mmoNoticeChanged
}
type mmoXPChanged struct {
	preview *riverGame
	total   int64
}
type mmoNoticeChanged struct {
	pending, town bool
	text          string
}

func (q *mmoPresentationEvents) snapshot(p *riverGame) {
	q.xp = mmoXPChanged{p, p.s.TotalXP}
}

// Legacy command handlers share a receipt string. Publish only its final
// visible change; intermediate reset/restore must not rearm expired text.
func (g *mmoShell) flushPresentation(now time.Time) {
	q := &g.events
	town := g.town.mode == "town"
	if !town || g.notice != g.townHUDNotice.observed {
		q.notice = mmoNoticeChanged{true, town, g.notice}
	}
	if n := q.notice; n.pending {
		g.townHUDNotice.observe(now, n.town, n.text)
	} else {
		g.townHUDNotice.expire(now)
	}
	if p := g.preview; p != nil && p.s != nil {
		if q.xp.preview == p {
			p.xpHUD.observe(q.xp.total)
		} else {
			p.xpHUD.tickNotice()
		}
	}
	*q = mmoPresentationEvents{}
}

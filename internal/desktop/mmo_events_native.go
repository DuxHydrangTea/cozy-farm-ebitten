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
	pending bool
	id      mmoNoticeID
	kind    mmoNoticeKind
	text    string
}

func (q *mmoPresentationEvents) snapshot(p *riverGame) {
	q.xp = mmoXPChanged{p, p.s.TotalXP}
}

// Consume only the final value. A clear followed by the same receipt
// in one Update cannot restart an expired notice. A mode change may
// expose an existing message without publishing another event.
func (g *mmoShell) flushPresentation(now time.Time) {
	q := &g.events
	town := g.town.mode == "town"
	if !town {
		g.townHUDNotice = mmoTownHUDNotice{}
	} else if q.notice.pending {
		g.townHUDNotice.observe(now, true, q.notice.text)
	} else if g.notice != g.townHUDNotice.observed {
		g.townHUDNotice.observe(now, true, g.notice)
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

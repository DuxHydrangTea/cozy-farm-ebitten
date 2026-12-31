//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"time"
)

type mmoMarketScope struct {
	auth                  client.Auth
	conn                  *client.TownConnection
	stream, lease         uint64
	channel, actor, venue string
	mode                  r.MarketMode
	x, y                  float64
	facing                protocol.Direction
}
type mmoMarketReview struct {
	quote    mmoMarketQuote
	scope    mmoMarketScope
	state    *r.State
	revision int64
	readAt   time.Time
}
type mmoTownMarketUI struct {
	open, neutral                                      bool
	mode                                               r.MarketMode
	venue                                              string
	afterStopSeq                                       uint64
	readAt                                             time.Time
	read                                               *mmoMarketScope
	review                                             *mmoMarketReview
	slot, qty, percent, day, page, tab, focus, pressed int
	item                                               r.FarmItem
	message                                            string
}

func (p *mmoTownMarketUI) interrupt() {
	p.review = nil
	p.pressed = 0
	p.focus = tmClose
	p.neutral = true
}
func (g *mmoShell) marketScope() (mmoMarketScope, *r.State, bool) {
	s, ok := g.townCommandProjection()
	t := &g.town
	if !ok || s.NearTravel() || s.NearbyMarket() == 0 || !g.hasRevision || g.loaded.Farm.Revision != g.lastRevision || g.loaded.Farm.Revision < g.acknowledgedFloor[g.commandOwner()] {
		return mmoMarketScope{}, nil, false
	}
	lease, live := t.conn.FishingModeLease()
	if !live || lease.TownGeneration == 0 {
		return mmoMarketScope{}, nil, false
	}
	return mmoMarketScope{g.auth, t.conn, t.conn.Generation(), lease.TownGeneration, t.joined.ChannelID, t.joined.PublicActorID, s.NearbyVenue(), s.NearbyMarket(), t.frame.Self.X, t.frame.Self.Y, t.frame.Self.Facing}, s, true
}
func (g *mmoShell) marketLocked() bool {
	return g.gameplayPolicy(actionMarket) != inputAllowed
}
func (g *mmoShell) marketProjection() (mmoMarketScope, *r.State, bool) {
	q, s, ok := g.marketScope()
	p := &g.townMarket
	return q, s, ok && p.open && p.mode == q.mode && p.venue == q.venue
}
func (g *mmoShell) openMMOTownMarket() bool {
	if g.marketLocked() || g.townDirection() != protocol.DirectionStop {
		return false
	}
	if _, ok := g.api.(client.ModeCommandAPI); !ok {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	q, s, ok := g.marketScope()
	if !ok {
		return false
	}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	g.townMarket = mmoTownMarketUI{open: true, neutral: true, mode: q.mode, venue: q.venue, item: -1, qty: 1, percent: r.StallDefaultPercent, day: mmoMarketDefaultDay(s), focus: tmClose, afterStopSeq: g.town.frame.Snapshot.Sequence}
	g.beginMarketRead()
	return true
}
func (g *mmoShell) closeMMOTownMarket() {
	g.townMarket = mmoTownMarketUI{}
	g.town.pump.set(protocol.DirectionStop)
	g.town.requireNeutral = true
	g.inputFocusBlocked = true
}

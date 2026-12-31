//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/client"
	"slices"
	"time"
)

func (g *mmoShell) beginMarketRead() {
	p := &g.townMarket
	if !p.open || g.marketLocked() {
		return
	}
	q, _, ok := g.marketProjection()
	if !ok {
		g.closeMMOTownMarket()
		return
	}
	p.interrupt()
	p.readAt = time.Time{}
	p.read = &q
	p.message = "Đang đọc dữ liệu sở hữu từ server…"
	a, api := g.auth, g.api
	g.start(func(ctx context.Context) mmoResult {
		return mmoMarketRead{mmoSnapshotResult: loadMMO(ctx, api, a), marketRead: &q}
	})
}
func (g *mmoShell) finishMarketRead(out mmoMarketRead) {
	q := out.marketRead
	if q == nil || g.auth != q.auth {
		return
	}
	// Even a canceled modal cannot silently retain an access token which an
	// authorized full fetch rotated. Break the old room lease on rotation.
	if out.auth.Account != q.auth.Account || out.auth.FarmID != q.auth.FarmID || out.auth.AccessToken == "" {
		if out.auth.AccessToken == "" {
			g.resetSession()
		} else {
			g.recoverTownCommandView()
		}
		g.notifyText(noticeError, mmoNotice(client.ErrIdentity))
		return
	}
	if out.auth.AccessToken != q.auth.AccessToken {
		g.invalidateMMOModeAuth()
		g.auth = out.auth
		g.notify(msgTradeSession)
		return
	}
	p := &g.townMarket
	if p.read != q {
		return
	}
	p.read = nil
	current, _, ok := g.marketProjection()
	if !ok || current != *q || out.err != nil || out.state == nil || out.loaded.Profile.Account != q.auth.Account || out.loaded.Profile.FarmID != q.auth.FarmID || out.loaded.Farm.FarmID != q.auth.FarmID || !out.loaded.Farm.ModeCommandsBound || out.state.InTown() || out.state.InInterior() || out.loaded.Farm.Revision < max(g.lastRevision, g.acknowledgedFloor[g.commandOwner()], g.town.revisionFloor) || out.loaded.Farm.ServerTime.Before(g.loaded.Farm.ServerTime) || out.loaded.Farm.LastSimulatedAt.Before(g.loaded.Farm.LastSimulatedAt) {
		p.message = "Không xác nhận được quầy/phiên. Làm mới giá."
		p.readAt = time.Time{}
		if out.err != nil {
			p.message = mmoNotice(out.err)
		}
		if out.state != nil && !out.loaded.Farm.ModeCommandsBound {
			g.loaded.Farm.ModeCommandsBound = false
			g.recoverTownCommandView()
			g.notify(msgTradeUnavailable)
		}
		return
	}
	if !g.installMMOSnapshot(out.loaded, out.state) {
		g.recoverTownCommandView()
		return
	}
	p.readAt = time.Now()
	p.afterStopSeq = g.town.frame.Snapshot.Sequence
	p.message = ""
	if !slices.Contains(mmoMarketDays(out.state), p.day) {
		p.day = mmoMarketDefaultDay(out.state)
	}
}
func (g *mmoShell) marketFresh(now time.Time) bool {
	p, f := &g.townMarket, g.loaded.Farm
	if p.readAt.IsZero() || now.Before(p.readAt) || f.ServerTime.Before(f.LastSimulatedAt) {
		return false
	}
	age := now.Sub(p.readAt)
	return age < 15*time.Second && f.ServerTime.Sub(f.LastSimulatedAt)+age < time.Minute
}

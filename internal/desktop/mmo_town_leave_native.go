//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"time"
)

func (g *mmoShell) townCanReturn() bool {
	t := &g.town
	return t.mode == "town" && t.hasFrame && t.conn != nil && !t.panel.open && t.frame.Generation == t.conn.Generation() && freshTownFrame(time.Now(), t.frame) && t.frame.Self.Motion == protocol.MotionIdle && r.TownPortalReach(world.Vec{X: t.frame.Self.X, Y: t.frame.Self.Y})
}
func (g *mmoShell) beginTownLeave(retry bool) {
	a, ok := g.townAPI()
	if !ok || g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	t := &g.town
	if !retry && !g.townCanReturn() {
		return
	}
	if retry && t.mode != "recover_leave" {
		return
	}
	if t.conn == nil {
		g.recoverFarmMode()
		return
	}
	t.presentation = mmoTownPresentation{}
	t.mode = "leaving"
	t.pump.set(protocol.DirectionStop)
	conn := t.conn
	auth := g.auth
	api, enabled := g.api, g.farmPredictionEnabled
	g.start(func(ctx context.Context) mmoResult {
		op, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		_ = conn.SendDirection(op, protocol.DirectionStop)
		err := a.Leave(op, auth.AccessToken)
		if err != nil {
			return &mmoTownResult{kind: "leave", err: err}
		}
		_ = conn.Close()
		return g.loadFarmMode(op, api, auth, "leave", enabled)
	})
}
func (g *mmoShell) loadFarmMode(ctx context.Context, api client.API, auth client.Auth, kind string, enabled bool) *mmoTownResult {
	out := loadMMO(ctx, api, auth)
	res := &mmoTownResult{kind: kind, auth: out.auth, loaded: out.loaded, state: out.state, err: out.err}
	if out.err != nil {
		return res
	}
	movement, ok := api.(client.FarmMovementAPI)
	if !ok || out.state == nil || out.state.InTown() || out.state.InInterior() {
		res.err = client.ErrResponse
		return res
	}
	res.farm, res.err = dialMMOFarmMovement(ctx, movement, out.auth, enabled)
	return res
}
func (g *mmoShell) recoverFarmMode() {
	if g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	g.town.recoverFrom = g.town.mode
	g.town.mode = "recover_leave"
	g.town.pump.set(protocol.DirectionStop)
	api, auth, enabled := g.api, g.auth, g.farmPredictionEnabled
	g.start(func(ctx context.Context) mmoResult {
		return g.loadFarmMode(ctx, api, auth, "recover_farm", enabled)
	})
}

//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"time"
)

func newMMOTownDirectionPump(ctx context.Context, c *client.TownConnection) *mmoTownDirectionPump {
	p := &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-p.changed:
			}
			d, bindingEpoch, intentID := p.directionForWrite()
			op, stop := context.WithTimeout(ctx, 2*time.Second)
			err := c.SendDirectionWithIntent(op, d, bindingEpoch, intentID)
			stop()
			if err != nil {
				_ = c.Close()
				return
			}
		}
	}()
	return p
}
func (p *mmoTownDirectionPump) directionForWrite() (protocol.Direction, uint64, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.desired, p.bindingEpoch, p.intentID
}
func (p *mmoTownDirectionPump) set(d protocol.Direction) {
	p.setBound(d, 0, 0)
}

// The sole local direction writer captures the exact direction and binding
// together. A coalesced edge that was never selected by the pump cannot
// be bound to any actual transport sequence. All ordinary stops are unbound.
func (p *mmoTownDirectionPump) setBound(d protocol.Direction, epoch, intentID uint64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	changed := p.desired != d
	p.desired = d
	if epoch == 0 || intentID == 0 {
		epoch, intentID = 0, 0
	}
	p.bindingEpoch, p.intentID = epoch, intentID
	p.mu.Unlock()
	if changed {
		select {
		case p.changed <- struct{}{}:
		default:
		}
	}
}
func (g *mmoShell) townAPI() (client.TownAPI, bool) { a, ok := g.api.(client.TownAPI); return a, ok }
func (g *mmoPlayerController) townBlocksFarm() bool { return g.town.mode != "" }
func (g *mmoShell) closeTownStream() {
	g.townMarket = mmoTownMarketUI{}
	g.townShop = mmoTownShop{}
	t := &g.town
	t.pump.set(protocol.DirectionStop)
	if t.cancel != nil {
		t.cancel()
	}
	if t.conn != nil {
		_ = t.conn.Close()
	}
	t.conn = nil
	t.cancel = nil
	t.frames = nil
	t.terminal = nil
	t.pump = nil
	t.hasFrame = false
	t.stride = 0
	t.presentation = mmoTownPresentation{}
	t.prediction = mmoTownPrediction{}
	t.frame = client.TownFrame{}
	if t.panel != nil {
		t.panel.peers.Leave()
		t.panel.streamEpoch = 0
	}
}
func (g *mmoShell) resetMMOTown() {
	g.closeTownStream()
	if g.preview != nil {
		g.preview.mmoTown = nil
	}
	if g.cachedPreview != nil {
		g.cachedPreview.mmoTown = nil
	}
	g.town = mmoTownRuntime{}
}

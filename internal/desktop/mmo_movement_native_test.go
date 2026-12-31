//go:build !js

package desktop

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOMovementPresentationDoesNotOverwriteSnapshot(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	g.movement.enabled = true
	original := g.preview.s.Player
	p := client.FarmPose{Type: "farm_pose", Generation: 1, Revision: 1, X: original.X + 10, Y: original.Y, Facing: protocol.DirectionRight, Moving: true}
	g.acceptFarmPose(p)
	g.movement.at = time.Now().Add(-time.Second)
	g.withFarmPose(func() {
		if g.preview.s.Player != original || g.preview.renderState().Player.X != original.X+10 {
			t.Fatal("presentation pose missing")
		}
	})
	if g.preview.s.Player != original {
		t.Fatal("durable snapshot pose changed")
	}
}
func TestMMOMovementNoLeaseNoDirectTool(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	g.movement.enabled = true
	g.newFarmCommand(r.At(3, 4))
	if g.pending != nil || len(m.requests) != 0 || g.notice == "" {
		t.Fatal("movement unavailable fallback")
	}
}

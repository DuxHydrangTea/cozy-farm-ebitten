//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOToolPrecheckConservativeNegatives(t *testing.T) {
	s := r.New()
	c := r.At(50, 80)
	crop := r.CropWheat
	s.Fields[c.ID()] = r.Plot{Planted: true, Crop: crop, Growth: .99}
	s.Can = 1
	for _, tc := range []struct {
		name string
		kind protocol.CommandType
		feet world.Vec
		want bool
	}{
		{"field exactly 64", protocol.CommandHoe, c.Center().Add(world.Vec{X: 64}), false},
		{"field tolerance 72", protocol.CommandHoe, c.Center().Add(world.Vec{X: -72}), false},
		{"field beyond 72", protocol.CommandHoe, c.Center().Add(world.Vec{Y: 72.001}), true},
		{"surface exactly 32", protocol.CommandStrikeSurface, c.Center().Add(world.Vec{Y: 32}), false},
		{"surface tolerance 40", protocol.CommandStrikeSurface, c.Center().Add(world.Vec{X: 40}), false},
		{"surface beyond 40", protocol.CommandStrikeSurface, c.Center().Add(world.Vec{Y: -40.001}), true},
		{"unknown tool", "unknown", c.Center().Add(world.Vec{X: 100}), false},
		{"nonfinite", protocol.CommandHoe, world.Vec{X: math.NaN()}, false},
		{"unripe might mature", protocol.CommandHarvest, c.Center(), false},
		{"already planted", protocol.CommandSow, c.Center(), true},
		{"water full or pattern uncertain", protocol.CommandWater, c.Center(), false},
		{"clear tree or crop uncertain", protocol.CommandClear, c.Center(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := farmToolPrecheckNotice(s, tc.feet, tc.kind, c, crop); (got != "") != tc.want {
				t.Fatalf("notice %q, reject=%v", got, tc.want)
			}
		})
	}
	delete(s.Fields, c.ID())
	if farmToolPrecheckNotice(s, c.Center(), protocol.CommandHarvest, c, crop) == "" ||
		farmToolPrecheckNotice(s, c.Center(), protocol.CommandSow, c, crop) == "" {
		t.Fatal("empty harvest or untilled sow not rejected")
	}
	if farmToolPrecheckNotice(s, c.Center(), protocol.CommandWater, c, crop) != "" {
		t.Fatal("empty anchor may water a neighbor with charged pattern")
	}
	s.Can = 0
	if farmToolPrecheckNotice(s, c.Center(), protocol.CommandWater, c, crop) == "" {
		t.Fatal("empty can not rejected")
	}
}

type precheckCountedCadence struct {
	client.CadenceTransport
	arms atomic.Int32
}

func (m *precheckCountedCadence) SendCadence(ctx context.Context, t client.CadenceTicket) ([]byte, error) {
	if t.Operation == client.CadenceArm {
		m.arms.Add(1)
	}
	return m.CadenceTransport.SendCadence(ctx, t)
}

func precheckWaitStopped(t *testing.T, g *mmoShell) {
	t.Helper()
	feelMovementUntil(t, "fresh strict stop for click filter", func() bool {
		g.pollFarmMovementPose()
		p, ok := g.plainFarmView()
		raw := g.movement.predictionConsumed
		return ok && p.lease == raw.Lease && raw.Pose == g.movement.pose &&
			raw.Self.Gate == protocol.MovementReady && !raw.Received.IsZero() &&
			time.Since(raw.Received) < 150*time.Millisecond && p.position.X == raw.Pose.X && p.position.Y == raw.Pose.Y
	})
}

func TestMMOToolPrecheckRealSocketNoArmsAndUnknownFallsThrough(t *testing.T) {
	api, _ := feelMovementLoopback(t)
	g := feelMovementBootstrap(t, api, "qa_precheck", false)
	awaitNativeBoundPending(t, g)
	if g.movement.actions == nil {
		t.Fatal("no cadence transport")
	}
	count := &precheckCountedCadence{CadenceTransport: g.movement.actions}
	g.movement.actions = count
	precheckWaitStopped(t, g)
	s := g.preview.s
	before, _ := json.Marshal(s)
	far := r.At(0, 0)
	g.commands.kind = protocol.CommandHoe
	for i := 0; i < 300; i++ {
		// Refresh authoritative receipt if needed; no fake sequence/pose.
		precheckWaitStopped(t, g)
		g.newFarmCommand(far)
		if g.notice != "Ô này quá xa. Hãy đến gần hơn." || g.pending != nil || g.cadencePending() ||
			g.commands.busy || g.commands.retry != nil || count.arms.Load() != 0 || g.cadenceTracker() != nil {
			t.Fatalf("rejected click %d entered existing transport or lock: %q", i, g.notice)
		}
	}
	if after, _ := json.Marshal(s); !bytes.Equal(before, after) || s != g.preview.s {
		t.Fatal("precheck mutated loaded snapshot")
	}
	// Movement after the rejected clicks is admitted by the real server.
	p := g.movement.pose
	pos := world.Vec{X: p.X, Y: p.Y}
	var direction protocol.Direction
	for _, d := range []struct {
		dir protocol.Direction
		v   world.Vec
	}{{protocol.DirectionRight, world.Vec{X: 20}}, {protocol.DirectionLeft, world.Vec{X: -20}}, {protocol.DirectionUp, world.Vec{Y: -20}}, {protocol.DirectionDown, world.Vec{Y: 20}}} {
		if s.FarmSweepClear(pos, pos.Add(d.v)) {
			direction = d.dir
			break
		}
	}
	if direction == "" {
		t.Fatal("fixture lacks movement corridor")
	}
	feelMovementUntil(t, "movement after invalid clicks", func() bool {
		feelMovementFrame(g, direction)
		return world.Dist2(pos, world.Vec{X: g.movement.pose.X, Y: g.movement.pose.Y}) >= 4
	})
	feelMovementUntil(t, "stop after movement", func() bool {
		feelMovementFrame(g, protocol.DirectionStop)
		_, _, ok := g.movement.socket.StoppedWitness()
		return ok
	})
	precheckWaitStopped(t, g)
	// An aged consumed receipt (with otherwise live socket and same revision)
	// must not locally discard a potentially valid intent. It reaches the
	// original ARM path; the real server decides the far tool is invalid.
	g.movement.predictionConsumed.Received = time.Now().Add(-time.Second)
	g.newFarmCommand(far)
	if g.pending == nil || !g.cadencePending() {
		t.Fatal("unknown proof did not fall through to old path")
	}
	awaitNativeBoundPending(t, g)
	if count.arms.Load() != 1 {
		t.Fatalf("expected 1 ARM with stale proof, got %d", count.arms.Load())
	}
	t.Log("300 invalid clicks / 0 ARM; real movement followed; stale proof / 1 ARM")
}

func TestMMOToolPrecheckValidClickStillSendsARM(t *testing.T) {
	api, _ := feelMovementLoopback(t)
	g := feelMovementBootstrap(t, api, "qa_precheck_valid", false)
	awaitNativeBoundPending(t, g)
	count := &precheckCountedCadence{CadenceTransport: g.movement.actions}
	g.movement.actions = count
	precheckWaitStopped(t, g)
	g.commands.kind = protocol.CommandSow
	g.commands.crop, g.commands.cropChosen = r.CropWheat, true
	target := r.At(59, 94) // authored tilled starter plot, one tile from the starter
	if got := g.farmToolPrecheck(g.commands.kind, target); got != "" {
		t.Fatalf("valid sow was filtered: %q", got)
	}
	// Prove the server's domain accepts this genuine starter target. The
	// loopback's movement-only memory repository intentionally rejects
	// cadence transactions (no simulated success or authoritative write).
	intent, err := client.NewToolIntent(g.loaded.Farm.Revision, g.commands.kind, target.Row, target.Col, uint8(g.commands.crop))
	if err != nil {
		t.Fatal(err)
	}
	tool, err := domain.PrepareToolIntent(protocol.ToolActionRequest(intent))
	if err != nil {
		t.Fatal(err)
	}
	p := g.movement.pose
	if _, err := domain.LockTool(g.preview.s, world.Vec{X: p.X, Y: p.Y}, tool); err != nil {
		t.Fatalf("fixture is not actually sowable: %v", err)
	}
	before, _ := json.Marshal(g.preview.s)
	g.newFarmCommand(target)
	if g.pending == nil {
		t.Fatal("valid sow never armed")
	}
	awaitNativeBoundPending(t, g)
	if count.arms.Load() != 1 || g.cadenceTracker() == nil || !g.cadencePending() {
		t.Fatalf("valid sow lost request or unresolved state: %q", g.notice)
	}
	if after, _ := json.Marshal(g.preview.s); !bytes.Equal(before, after) {
		t.Fatal("ARM altered snapshot")
	}
}

func TestMMOToolPrecheckNoAlloc(t *testing.T) {
	s := r.New()
	target := r.At(0, 0)
	if alloc := testing.AllocsPerRun(100, func() {
		_ = farmToolPrecheckNotice(s, s.Player, protocol.CommandHoe, target, r.CropWheat)
	}); alloc != 0 {
		t.Fatalf("precheck allocated %.2f times/click", alloc)
	}
}

//go:build !js

package desktop

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func visualTownSegment(t *testing.T) (world.Vec, world.Vec) {
	t.Helper()
	cols, rows := r.TownDimensions()
	for row := 2; row < rows-2; row++ {
		for col := 2; col < cols-2; col++ {
			a := r.At(row, col).Center()
			b := a.Add(world.Vec{X: 10.5})
			if r.TownSweepClear(a, b) {
				return a, b
			}
		}
	}
	t.Fatal("no clear town movement segment")
	return world.Vec{}, world.Vec{}
}

func visualTownFrame(p world.Vec, seq, tick uint64, when time.Time) client.TownFrame {
	return client.TownFrame{
		Generation: 7, Received: when,
		Snapshot: protocol.TownSnapshot{ChannelID: "town-001", Sequence: seq, ServerTick: tick},
		Self:     protocol.TownPeer{PublicActorID: "self", X: p.X, Y: p.Y, Facing: protocol.DirectionRight, Motion: protocol.MotionWalk},
	}
}

func TestMMOTownVisualInterpolatesAcceptedOnly(t *testing.T) {
	a, b := visualTownSegment(t)
	now := time.Unix(100, 0)
	f0 := visualTownFrame(a, 11, 100, now)
	f1 := visualTownFrame(b, 12, 102, now.Add(100*time.Millisecond))
	v := nextMMOTownPresentation(mmoTownPresentation{}, f0, f1, 60)
	if !v.matches(f1) {
		t.Fatal("valid segment rejected")
	}
	last := a.X
	pixels := map[int]bool{}
	for i := 0; i <= 6; i++ {
		p, stride := v.sample(f1, f1.Received.Add(time.Duration(i)*time.Second/60), 7.5)
		if p.X < last || p.X > b.X || p.Y != a.Y || math.IsNaN(stride) || stride < 0 || stride >= 63 {
			t.Fatalf("invalid visual interpolation %d %+v", i, p)
		}
		last = p.X
		pixels[int(math.Round(2*p.X))] = true
	}
	if len(pixels) < 4 || last != b.X {
		t.Fatalf("visual stepping remains: %v last %f", pixels, last)
	}
	if p, stride := v.sample(f1, f1.Received.Add(-time.Millisecond), 7.5); p != a || stride != 60 {
		t.Fatal("sample before start should clamp to prior accepted pose")
	}
	if p, stride := v.sample(f1, f1.Received.Add(time.Second), 7.5); p != b || stride != 7.5 {
		t.Fatal("extrapolated beyond current pose")
	}
	if f1.Self.X != b.X || f1.Self.Y != b.Y {
		t.Fatal("authoritative frame modified")
	}
}

func TestMMOTownVisualSnapOnDiscontinuities(t *testing.T) {
	a, b := visualTownSegment(t)
	now := time.Unix(100, 0)
	f0 := visualTownFrame(a, 11, 100, now)
	base := visualTownFrame(b, 12, 102, now.Add(100*time.Millisecond))
	for name, mutate := range map[string]func(*client.TownFrame){
		"idle":         func(f *client.TownFrame) { f.Self.Motion = protocol.MotionIdle },
		"generation":   func(f *client.TownFrame) { f.Generation++ },
		"actor":        func(f *client.TownFrame) { f.Self.PublicActorID = "other" },
		"channel":      func(f *client.TownFrame) { f.Snapshot.ChannelID = "town-002" },
		"sequence":     func(f *client.TownFrame) { f.Snapshot.Sequence = f0.Snapshot.Sequence },
		"tick":         func(f *client.TownFrame) { f.Snapshot.ServerTick = f0.Snapshot.ServerTick },
		"missed_ticks": func(f *client.TownFrame) { f.Snapshot.ServerTick += 4 },
		"late":         func(f *client.TownFrame) { f.Received = now.Add(151 * time.Millisecond) },
		"clock_back":   func(f *client.TownFrame) { f.Received = now.Add(-time.Millisecond) },
		"teleport":     func(f *client.TownFrame) { f.Self.X += 100 },
		"nonfinite":    func(f *client.TownFrame) { f.Self.X = math.NaN() },
		"blocked":      func(f *client.TownFrame) { f.Self.X = -1 },
		"stationary":   func(f *client.TownFrame) { f.Self.X = a.X },
	} {
		t.Run(name, func(t *testing.T) {
			f := base
			mutate(&f)
			if v := nextMMOTownPresentation(mmoTownPresentation{}, f0, f, 62); v.duration != 0 {
				t.Fatal("discontinuity smoothed")
			}
		})
	}
	v := nextMMOTownPresentation(mmoTownPresentation{}, f0, base, 0)
	early := visualTownFrame(a, 13, 104, base.Received.Add(20*time.Millisecond))
	if nextMMOTownPresentation(v, base, early, 10.5).duration != 0 {
		t.Fatal("incomplete prior segment rewound")
	}
	identity := base
	identity.Generation++
	if p, _ := v.sample(identity, base.Received, 10.5); p != b {
		t.Fatal("old generation visual")
	}
}

func TestMMOTownVisualRejectsCornerBetweenClearEndpoints(t *testing.T) {
	cols, rows := r.TownDimensions()
	now := time.Unix(100, 0)
	for y := 8; y < rows*r.Tile-8; y += 4 {
		for x := 8; x < cols*r.Tile-8; x += 4 {
			a := world.Vec{X: float64(x), Y: float64(y)}
			if !r.TownSweepClear(a, a) {
				continue
			}
			for _, d := range []world.Vec{{X: 8, Y: 8}, {X: -8, Y: 8}, {X: 8, Y: -8}, {X: -8, Y: -8}} {
				b := a.Add(d)
				if !r.TownSweepClear(b, b) || r.TownSweepClear(a, b) {
					continue
				}
				f0 := visualTownFrame(a, 11, 100, now)
				f1 := visualTownFrame(b, 12, 103, now.Add(100*time.Millisecond))
				if v := nextMMOTownPresentation(mmoTownPresentation{}, f0, f1, 0); v.duration != 0 {
					t.Fatal("visual segment crosses blocked corner")
				}
				return
			}
		}
	}
	t.Fatal("no authored blocked corner with individually clear endpoints")
}

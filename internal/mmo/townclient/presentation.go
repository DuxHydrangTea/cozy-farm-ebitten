// Package townclient holds the presentation-only state of a shared town.
// It has no authority over the farm, player position, inventory or transport.
package townclient

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	Capacity           = 50
	Tick               = 50 * time.Millisecond
	InterpolationDelay = 150 * time.Millisecond
	maxFrames          = 8
	maxIDBytes         = 128
	maxNameBytes       = 128
)

var ErrSnapshot = errors.New("invalid town snapshot")

// Peer and Frame are presentation domain inputs, not wire DTOs. An adapter
// converts the protocol package's TownSnapshot into these detached values.
type Peer struct {
	ID, Name                   string
	X, Y                       float64
	Facing, Motion, Appearance string
}
type Frame struct {
	Channel              string
	Sequence, ServerTick uint64
	Peers                []Peer
}
type Pose struct {
	Peer
	AnimationSeconds float64
}
type sample struct {
	tick  uint64
	peers map[string]Peer
}

// Buffer is owned by the desktop update/render thread. Network callbacks must
// pass an immutable Frame to that thread; no server/player state is mutated.
type Buffer struct {
	channel, self            string
	width, height            float64
	frames                   []sample
	sequence, origin, latest uint64
	received                 time.Time
	cursor                   float64
}

func validText(s string, maxBytes int) bool {
	return s != "" && len(s) <= maxBytes && utf8.ValidString(s) && strings.TrimSpace(s) == s &&
		strings.IndexFunc(s, func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029'
		}) < 0
}

func NewBuffer(width, height float64) *Buffer {
	return &Buffer{width: width, height: height}
}

// Join clears old frames even if the same channel is rejoined. All messages
// from the old WebSocket generation must be discarded by the caller.
func (b *Buffer) Join(channel, self string) error {
	if !validText(channel, maxIDBytes) || !validText(self, maxIDBytes) {
		return ErrSnapshot
	}
	b.Leave()
	b.channel, b.self = channel, self
	return nil
}
func (b *Buffer) Leave() {
	b.channel, b.self = "", ""
	b.frames = nil
	b.sequence, b.origin, b.latest = 0, 0, 0
	b.received = time.Time{}
	b.cursor = 0
}
func (b *Buffer) Channel() string { return b.channel }
func (b *Buffer) validPeer(p Peer) bool {
	if !validText(p.ID, maxIDBytes) || !validText(p.Name, maxNameBytes) ||
		math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) ||
		!(p.X >= 0 && p.Y >= 0 && p.X < b.width && p.Y < b.height) ||
		p.Appearance != "default" || p.Motion != "idle" && p.Motion != "walk" {
		return false
	}
	switch p.Facing {
	case "up", "down", "left", "right", "up_left", "up_right", "down_left", "down_right":
		return true
	}
	return false
}

// Apply accepts an authoritative, full snapshot. Reject malformed snapshots
// atomically; old/out-of-order snapshots are simply not accepted. Self is
// removed and membership is determined by the latest accepted full frame.
func (b *Buffer) Apply(f Frame, received time.Time) (bool, error) {
	if b.channel == "" || f.Channel != b.channel {
		return false, nil
	}
	if received.IsZero() || len(f.Peers) > Capacity {
		return false, ErrSnapshot
	}
	if len(b.frames) > 0 {
		if f.Sequence <= b.sequence || f.ServerTick < b.latest {
			return false, nil
		}
		if received.Before(b.received) || f.ServerTick-b.origin > 1<<52 {
			return false, ErrSnapshot
		}
	}
	next := sample{tick: f.ServerTick, peers: make(map[string]Peer, len(f.Peers))}
	seen := make(map[string]bool, len(f.Peers))
	for _, p := range f.Peers {
		if !b.validPeer(p) || seen[p.ID] {
			return false, ErrSnapshot
		}
		seen[p.ID] = true
		if p.ID != b.self {
			next.peers[p.ID] = p
		}
	}
	if len(next.peers) >= Capacity {
		return false, ErrSnapshot
	}
	// The real room publishes join/leave/reconnect at the current tick,
	// using a newer sequence. Replace the last sample instead of creating
	// a zero-duration interval or waiting for the periodic 10 Hz snapshot.
	if len(b.frames) > 0 && f.ServerTick == b.latest {
		last := b.frames[len(b.frames)-1]
		// Preserve evidence of a leave/rejoin within a single tick. Any
		// newly absent or newly present ID starts fresh; it must not lerp
		// through a prior incarnation that was just removed.
		for id := range last.peers {
			if _, ok := next.peers[id]; !ok {
				for i := 0; i < len(b.frames)-1; i++ {
					delete(b.frames[i].peers, id)
				}
			}
		}
		for id := range next.peers {
			if _, ok := last.peers[id]; !ok {
				for i := 0; i < len(b.frames)-1; i++ {
					delete(b.frames[i].peers, id)
				}
			}
		}
		b.frames[len(b.frames)-1] = next
		b.sequence = f.Sequence
		// Keep the original receipt anchor for this tick; membership
		// updates cannot rewind or artificially retard interpolation.
		return true, nil
	}
	if len(b.frames) == 0 {
		b.origin = f.ServerTick
		b.cursor = 0
	}
	b.sequence, b.latest, b.received = f.Sequence, f.ServerTick, received
	b.frames = append(b.frames, next)
	if len(b.frames) > maxFrames {
		b.frames = append(b.frames[:0], b.frames[len(b.frames)-maxFrames:]...)
	}
	return true, nil
}

// Poses returns a detached, stable-ID ordered render snapshot. A bounded
// interpolation cursor never regresses even upon bursty receipt. No
// extrapolation or invented movement after packet loss. A discontinuity
// (e.g. portal) snaps rather than walking through the map.
func (b *Buffer) Poses(now time.Time) []Pose {
	if len(b.frames) == 0 {
		return nil
	}
	last := b.frames[len(b.frames)-1]
	elapsed := max(time.Duration(0), now.Sub(b.received))
	latest := float64(b.latest - b.origin)
	target := max(0, min(latest, latest+float64(elapsed)/float64(Tick)-float64(InterpolationDelay)/float64(Tick)))
	b.cursor = max(b.cursor, target)
	ids := make([]string, 0, len(last.peers))
	for id := range last.peers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Pose, 0, len(ids))
	for _, id := range ids {
		p := last.peers[id]
		// Find the uninterrupted membership run ending at the newest frame.
		// An actor leaving/reappearing with the same ID must not lerp across it.
		first := len(b.frames) - 1
		for first > 0 {
			if _, ok := b.frames[first-1].peers[id]; !ok {
				break
			}
			first--
		}
		a := b.frames[first]
		pa := a.peers[id]
		if b.cursor <= float64(a.tick-b.origin) {
			p.X, p.Y, p.Facing, p.Motion = pa.X, pa.Y, pa.Facing, pa.Motion
		} else {
			for i := first + 1; i < len(b.frames); i++ {
				z := b.frames[i]
				pz := z.peers[id]
				az, zz := float64(a.tick-b.origin), float64(z.tick-b.origin)
				if b.cursor <= zz {
					f := max(0, min(1, (b.cursor-az)/(zz-az)))
					if zz-az > 6 || math.Hypot(pz.X-pa.X, pz.Y-pa.Y) > max(64, 8*(zz-az)) {
						p.X, p.Y, p.Facing, p.Motion = pz.X, pz.Y, pz.Facing, pz.Motion
					} else {
						p.X, p.Y = pa.X+(pz.X-pa.X)*f, pa.Y+(pz.Y-pa.Y)*f
						p.Facing, p.Motion = pa.Facing, pa.Motion
						if f >= 1 {
							p.Facing, p.Motion = pz.Facing, pz.Motion
						}
					}
					break
				}
				a, pa = z, pz
			}
		}
		out = append(out, Pose{Peer: p, AnimationSeconds: math.Mod(b.cursor*Tick.Seconds(), 600)})
	}
	return out
}

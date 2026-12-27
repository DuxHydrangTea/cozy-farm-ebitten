package townclient

import (
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

var epoch = time.Date(2026, 12, 27, 17, 0, 0, 0, time.UTC)

func peer(id string, x, y float64) Peer {
	return Peer{ID: id, Name: "Người " + id, X: x, Y: y, Facing: "right", Motion: "walk", Appearance: "default"}
}
func frame(ch string, seq, tick uint64, p ...Peer) Frame {
	return Frame{Channel: ch, Sequence: seq, ServerTick: tick, Peers: p}
}
func accept(t *testing.T, b *Buffer, f Frame, d time.Duration) {
	t.Helper()
	if ok, e := b.Apply(f, epoch.Add(d)); !ok || e != nil {
		t.Fatalf("apply %v %v", ok, e)
	}
}
func newBuffer(t *testing.T) *Buffer {
	t.Helper()
	b := NewBuffer(2048, 640)
	if e := b.Join("p01", "self"); e != nil {
		t.Fatal(e)
	}
	return b
}
func TestInterpolateNoExtrapolation(t *testing.T) {
	b := newBuffer(t)
	accept(t, b, frame("p01", 1, 100, peer("self", 100, 200), peer("b", 100, 200)), 0)
	accept(t, b, frame("p01", 2, 102, peer("self", 100, 200), peer("b", 110, 200)), 100*time.Millisecond)
	accept(t, b, frame("p01", 3, 104, peer("self", 100, 200), peer("b", 120, 200)), 200*time.Millisecond)
	for i, v := range []struct {
		d time.Duration
		x float64
	}{{200 * time.Millisecond, 105}, {250 * time.Millisecond, 110}, {300 * time.Millisecond, 115}, {350 * time.Millisecond, 120}, {5 * time.Second, 120}} {
		out := b.Poses(epoch.Add(v.d))
		if len(out) != 1 || out[0].X != v.x || out[0].ID != "b" {
			t.Fatalf("%d: %#v", i, out)
		}
	}
	// no clock rollback; no walking beyond received server tick
	if x := b.Poses(epoch)[0].X; x != 120 {
		t.Fatal(x)
	}
}
func TestStaleInvalidCrossRoomAtomic(t *testing.T) {
	b := newBuffer(t)
	p := peer("peer", 100, 100)
	accept(t, b, frame("p01", 2, 100, p), 0)
	for _, x := range []Frame{frame("other", 5, 104, p), frame("p01", 1, 102, p), frame("p01", 3, 99, p)} {
		if ok, e := b.Apply(x, epoch); ok || e != nil {
			t.Fatal(ok, e)
		}
	}
	for _, bad := range []Peer{
		peer("", 10, 10), peer("p", math.NaN(), 10), peer("p", math.Inf(1), 10), peer("p", 2048, 10), peer("p", 10, -1),
		{ID: "p", Name: "bad\nname", X: 10, Y: 10, Facing: "up", Motion: "walk", Appearance: "default"},
		{ID: "p", Name: "bad\u202ename", X: 10, Y: 10, Facing: "up", Motion: "walk", Appearance: "default"},
		{ID: "p", Name: "ok", X: 10, Y: 10, Facing: "stop", Motion: "walk", Appearance: "default"},
		{ID: "p", Name: "ok", X: 10, Y: 10, Facing: "up", Motion: "attack", Appearance: "default"},
		{ID: "p", Name: "ok", X: 10, Y: 10, Facing: "up", Motion: "walk", Appearance: "arbitrary/asset"},
	} {
		if ok, e := b.Apply(frame("p01", 3, 102, bad), epoch); ok || e != ErrSnapshot {
			t.Fatal(bad, ok, e)
		}
	}
	if ok, e := b.Apply(frame("p01", 3, 102, p, p), epoch); ok || e != ErrSnapshot {
		t.Fatal(ok, e)
	}
	if got := b.Poses(epoch); len(got) != 1 || got[0].Peer != p {
		t.Fatal(got)
	}
	accept(t, b, frame("p01", 3, 102, p), 100*time.Millisecond)
}
func TestMembershipTeleportAndRoomReset(t *testing.T) {
	b := newBuffer(t)
	accept(t, b, frame("p01", 1, 100, peer("a", 10, 10), peer("b", 50, 10)), 0)
	accept(t, b, frame("p01", 2, 102, peer("a", 500, 500)), 100*time.Millisecond)
	accept(t, b, frame("p01", 3, 104, peer("a", 505, 500), peer("b", 200, 200)), 200*time.Millisecond)
	got := b.Poses(epoch.Add(200 * time.Millisecond))
	if len(got) != 2 || got[0].X != 500 || got[1].X != 200 {
		t.Fatal(got)
	}
	if e := b.Join("p02", "self"); e != nil {
		t.Fatal(e)
	}
	if p := b.Poses(epoch); len(p) != 0 {
		t.Fatal(p)
	}
	if ok, e := b.Apply(frame("p01", 4, 106, peer("a", 1, 1)), epoch); ok || e != nil {
		t.Fatal(ok, e)
	}
	accept(t, b, frame("p02", 1, 0, peer("c", 4, 5)), 0)
	if p := b.Poses(epoch); len(p) != 1 || p[0].ID != "c" {
		t.Fatal(p)
	}
	b.Leave()
	if len(b.Poses(epoch)) > 0 || b.Channel() != "" {
		t.Fatal("old channel")
	}
}
func TestCapacityOwnershipAndImmutability(t *testing.T) {
	b := newBuffer(t)
	peers := []Peer{peer("self", 10, 10)}
	for i := 49; i > 0; i-- {
		peers = append(peers, peer(fmt.Sprintf("p%02d", i), float64(i), 2))
	}
	accept(t, b, frame("p01", 1, 100, peers...), 0)
	peers[1].X = 900
	out := b.Poses(epoch)
	if len(out) != 49 || out[0].ID != "p01" || out[48].X != 49 {
		t.Fatal(out)
	}
	out[0].X = 666
	if b.Poses(epoch)[0].X != 1 {
		t.Fatal("caller mutated buffer")
	}
	if ok, e := b.Apply(frame("p01", 2, 102, append(peers, peer("extra", 1, 1))...), epoch); ok || e != ErrSnapshot {
		t.Fatal(ok, e)
	}
	if ok, e := b.Apply(frame("p01", 2, 102, append(peers[1:], peer("extra", 1, 1))...), epoch); ok || e != ErrSnapshot {
		t.Fatal(ok, e)
	}
	for i := 2; i < 100; i++ {
		accept(t, b, frame("p01", uint64(i), uint64(100+i*2), peer("p", float64(i), 2)), time.Duration(i)*time.Second)
	}
	if len(b.frames) != maxFrames {
		t.Fatal(len(b.frames))
	}
}
func TestJitterNeverMovesCursorBackwards(t *testing.T) {
	b := newBuffer(t)
	accept(t, b, frame("p01", 1, 100, peer("a", 0, 1)), 0)
	accept(t, b, frame("p01", 2, 102, peer("a", 10, 1)), 100*time.Millisecond)
	accept(t, b, frame("p01", 3, 104, peer("a", 20, 1)), 200*time.Millisecond)
	prev := b.Poses(epoch.Add(349 * time.Millisecond))[0].X
	accept(t, b, frame("p01", 4, 106, peer("a", 30, 1)), 350*time.Millisecond)
	got := b.Poses(epoch.Add(350 * time.Millisecond))[0].X
	if got < prev {
		t.Fatal(prev, got)
	}
}
func TestSelectorRetryFullStaleAndDisconnect(t *testing.T) {
	var s Selector
	ch := []Channel{{"p03", 0, 50}, {"p01", 50, 50}, {"p02", 3, 50}}
	if e := s.SetChannels(ch); e != nil {
		t.Fatal(e)
	}
	ch[0].Online = 50
	if !reflect.DeepEqual(s.Channels(), []Channel{{"p01", 50, 50}, {"p02", 3, 50}, {"p03", 0, 50}}) {
		t.Fatal(s.Channels())
	}
	if _, e := s.BeginJoin("p01"); e != ErrChannelUnavailable {
		t.Fatal(e)
	}
	id, e := s.BeginJoin("p02")
	if e != nil || s.Pending() != "p02" {
		t.Fatal(id, e)
	}
	if _, e = s.BeginJoin("p03"); e != ErrChannelUnavailable {
		t.Fatal(e)
	}
	if s.CompleteJoin(id+1, "p02", "") || s.CompleteJoin(id, "p03", "") {
		t.Fatal("stale")
	}
	if !s.CompleteJoin(id, "p02", "CHANNEL_FULL") || s.Current() != "" || s.Message() != "CHANNEL_FULL" {
		t.Fatal(s)
	}
	id, e = s.BeginJoin("p03")
	if e != nil || !s.CompleteJoin(id, "p03", "") || s.Current() != "p03" {
		t.Fatal(s, e)
	}
	id, e = s.BeginJoin("p02")
	if e != nil {
		t.Fatal(e)
	}
	s.Disconnect()
	if s.CompleteJoin(id, "p02", "") || s.Current() != "" || s.Pending() != "" || s.Message() != "DISCONNECTED" {
		t.Fatal(s)
	}
	if e = s.SetChannels([]Channel{{"garbage", 51, 50}}); e != ErrChannels || len(s.Channels()) != 3 {
		t.Fatal(e, s.Channels())
	}
}

func TestGapSnapsAndHolds(t *testing.T) {
	b := newBuffer(t)
	accept(t, b, frame("p01", 0, 100, peer("a", 10, 10)), 0)
	if b.Poses(epoch.Add(time.Second))[0].X != 10 {
		t.Fatal("invented motion")
	}
	accept(t, b, frame("p01", 2, 120, peer("a", 100, 100)), time.Second)
	got := b.Poses(epoch.Add(time.Second))
	if got[0].X != 100 || got[0].Y != 100 {
		t.Fatal("lerped across unobserved gap", got)
	}
}
func BenchmarkFullRoomPoses(b *testing.B) {
	m := NewBuffer(2048, 640)
	if err := m.Join("p01", "self"); err != nil {
		b.Fatal(err)
	}
	p := []Peer{peer("self", 5, 5)}
	for i := 1; i < 50; i++ {
		p = append(p, peer(fmt.Sprintf("p%02d", i), float64(i*10), 100))
	}
	for i := uint64(1); i <= 8; i++ {
		if ok, e := m.Apply(frame("p01", i, 100+2*i, p...), epoch.Add(time.Duration(i)*100*time.Millisecond)); !ok || e != nil {
			b.Fatal(ok, e)
		}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if len(m.Poses(epoch.Add(900*time.Millisecond))) != 49 {
			b.Fatal("lost peers")
		}
	}
}

func TestSameTickMembershipSequenceReplacesSample(t *testing.T) {
	b := newBuffer(t)
	accept(t, b, frame("p01", 1, 100, peer("a", 10, 10), peer("b", 40, 40)), 0)
	accept(t, b, frame("p01", 2, 102, peer("a", 20, 10), peer("b", 45, 40)), 100*time.Millisecond)
	// Server can publish an immediate disconnect without advancing tick.
	accept(t, b, frame("p01", 3, 102, peer("b", 45, 40)), 101*time.Millisecond)
	if len(b.frames) != 2 || len(b.Poses(epoch.Add(101*time.Millisecond))) != 1 {
		t.Fatal("same tick removal not reflected")
	}
	accept(t, b, frame("p01", 4, 102, peer("a", 400, 400), peer("b", 45, 40)), 102*time.Millisecond)
	out := b.Poses(epoch.Add(102 * time.Millisecond))
	if len(out) != 2 || out[0].ID != "a" || out[0].X != 400 || out[0].Y != 400 {
		t.Fatal("same tick reincarnation interpolated", out)
	}
	if len(b.frames) != 2 || b.received != epoch.Add(100*time.Millisecond) {
		t.Fatal("duplicate sample or anchor reset")
	}
	if ok, e := b.Apply(frame("p01", 3, 102, peer("b", 45, 40)), epoch.Add(104*time.Millisecond)); ok || e != nil {
		t.Fatal("old seq accepted", ok, e)
	}
	accept(t, b, frame("p01", 5, 104, peer("a", 410, 400), peer("b", 50, 40)), 200*time.Millisecond)
	if got := b.Poses(epoch.Add(200 * time.Millisecond)); len(got) != 2 || math.IsNaN(got[0].X) {
		t.Fatal(got)
	}
}

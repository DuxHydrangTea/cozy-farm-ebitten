package desktop

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/townclient"
)

func TestMMOTownLayerDepthAndCull(t *testing.T) {
	peers := []townclient.Pose{{Peer: townclient.Peer{ID: "b", X: 40, Y: 32}}, {Peer: townclient.Peer{ID: "a", X: 40, Y: 32}}, {Peer: townclient.Peer{ID: "out", X: 2000, Y: 32}}}
	in := []townLayer{{y: 20, npc: true}, {y: 32, yard: true}, {y: 32, player: true}, {y: 40, boundary: true}}
	out := mmoTownLayers(in, peers, 0, 0)
	if len(out) != 6 || !out[0].npc || !out[1].yard || !out[2].remote || out[2].index != 1 || !out[3].remote || out[3].index != 0 || !out[4].player || !out[5].boundary {
		t.Fatal(out)
	}
}
func TestMMOTownNameplatesDeterministicBounded(t *testing.T) {
	cam := riverCamera{px: 640, py: 350}
	measure := func(s string) float64 { return float64(len([]rune(s))) * 10 }
	peers := []townclient.Pose{{Peer: townclient.Peer{ID: "b", Name: "Tên B khu phố", X: 320, Y: 175}}, {Peer: townclient.Peer{ID: "a", Name: strings.Repeat("Nguyễn ", 20), X: 320, Y: 175}}, {Peer: townclient.Peer{ID: "cut", Name: "Đầu màn", X: 2, Y: 40}}, {Peer: townclient.Peer{ID: "other", Name: "Người chơi", X: 500, Y: 175}}}
	out := layoutMMONameplates(peers, cam, nil, measure)
	if len(out) != 2 || out[0].id != "a" || !strings.HasSuffix(out[0].name, "…") || out[0].b.w > 176 || out[1].id != "other" {
		t.Fatalf("%#v", out)
	}
	second := layoutMMONameplates(peers, cam, []box{out[0].b}, measure)
	if len(second) != 1 || second[0].id != "other" {
		t.Fatal(second)
	}
	for _, p := range out {
		if p.b.x < 12 || p.b.x+p.b.w > 1268 || p.b.y < 95 || p.b.y+p.b.h > 615 {
			t.Fatal(p)
		}
	}
}
func TestMMOTownGenerationAndRejoin(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	m := newRiverMMOTown(100, 100, func() time.Time { return now })
	if err := m.channels.SetResponse(protocol.ChannelsResponse{Channels: []protocol.Channel{{ID: "1", Capacity: 50}, {ID: "2", Capacity: 50}}}); err != nil {
		t.Fatal(err)
	}
	n, e := m.channels.BeginJoin("1")
	if e != nil || !m.joined(n, "1", "s", "") {
		t.Fatal(n, e)
	}
	f := protocol.TownSnapshot{Type: protocol.SnapshotMessageType, ChannelID: "1", Sequence: 1, ServerTick: 2, Peers: []protocol.TownPeer{{PublicActorID: "p", DisplayName: "Mai", X: 20, Y: 30, Facing: protocol.DirectionLeft, Motion: protocol.MotionWalk, AppearanceKey: protocol.DefaultAppearanceKey}}}
	if ok, e := m.acceptSnapshot(n, f, now); !ok || e != nil {
		t.Fatal(ok, e)
	}
	f.Peers[0].X = 99
	if got := m.peers.Poses(now); len(got) != 1 || got[0].X != 20 {
		t.Fatal(got)
	}
	m.leave()
	n2, e := m.channels.BeginJoin("1")
	if e != nil || !m.joined(n2, "1", "s", "") {
		t.Fatal(n2, e)
	}
	if ok, e := m.acceptSnapshot(n, f, now); ok || e != nil {
		t.Fatal(ok, e)
	}
	if len(m.peers.Poses(now)) != 0 {
		t.Fatal("stale WS generation joined")
	}
	if ok, e := m.acceptSnapshot(n2, f, now); !ok || e != nil {
		t.Fatal(ok, e)
	}
	n3, e := m.channels.BeginJoin("2")
	if e != nil || !m.joined(n3, "2", "", "CHANNEL_FULL") || m.channels.Current() != "1" || m.streamEpoch != n2 {
		t.Fatal(n3, e)
	}
}
func TestMMOTownMockQAAndNoSaveMutation(t *testing.T) {
	for _, scene := range []string{"mmo-town-players", "mmo-town-dense", "mmo-town-channels", "mmo-town-full", "mmo-town-disconnected", "mmo-town-reduced", "mmo-town-loading", "mmo-town-pending", "mmo-town-night"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			g.ui = &Game{}
			matched, e := g.prepareMMOTownQA(scene)
			if !matched || e != nil {
				t.Fatal(matched, e)
			}
			if g.path != "" {
				t.Fatal("QA must not have a save path")
			}
			b, _ := json.Marshal(g.s)
			got := g.mmoTownPoses()
			count := 2
			if scene == "mmo-town-dense" {
				count = 49
			}
			if scene == "mmo-town-disconnected" || scene == "mmo-town-loading" {
				count = 0
			}
			if len(got) != count {
				t.Fatalf("got %d want %d", len(got), count)
			}
			if scene == "mmo-town-full" && g.mmoTown.channels.Message() != "CHANNEL_FULL" {
				t.Fatal("missing error")
			}
			if scene == "mmo-town-pending" && g.mmoTown.channels.Pending() != "03" {
				t.Fatal("missing pending")
			}
			if scene == "mmo-town-reduced" && !g.ui.reduced {
				t.Fatal("missing reduced")
			}
			p, _ := g.mmoTown.pageRows()
			if len(p) > 6 {
				t.Fatal(p)
			}
			_ = g.mmoTownPoses()
			after, _ := json.Marshal(g.s)
			if !reflect.DeepEqual(b, after) {
				t.Fatal("presentation changed save")
			}
			// No remote scene for the private farm after real travel back.
			g.mmoTown.leave()
			if len(g.mmoTownPoses()) != 0 {
				t.Fatal("remote leak")
			}
		})
	}
}
func TestMMOTownNameplateNativeFontFit(t *testing.T) {
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	u := Game{font: face, riverMetrics: &riverTextMetrics{}}
	for i, name := range []string{"Mây · Công viên", "Nguyễn Văn An", strings.Repeat("Người chơi Việt Nam ", 5), "Du\u0303ng", "Liui-hạt-tiêu"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			m := func(s string) float64 { return u.measure(s, 17) }
			trim := mmoTrimName(name, 158, m)
			if m(trim) > 158 {
				t.Fatal(trim, m(trim))
			}
			t.Logf("%q -> %q %.1f/158 logical px (17px, no font shrink)", name, trim, m(trim))
		})
	}
}

func TestMMOTownPanelFontFit(t *testing.T) {
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	u := Game{font: face, riverMetrics: &riverTextMetrics{}}
	for _, v := range []struct {
		text        string
		width, size float64
	}{
		{"Đóng · Esc", 116, 18}, {"Đang vào…", 136, 18}, {"Đang ở đây", 136, 18}, {"Vào kênh", 136, 18}, {"Đã đầy", 136, 18},
		{"‹ Trước", 118, 18}, {"Tiếp ›", 118, 18}, {"Làm mới · 43/43", 288, 18},
		{"Kênh phố chung", 545, 30}, {"50 / 50", 90, 20}, {"Kênh 001 · 50/50", 190, 21}, {"Đang tải danh sách kênh…", 672, 22},
	} {
		if w := u.measure(v.text, v.size); w > v.width-12 {
			t.Fatal(v.text, w, v.width)
		}
	}
}
func TestMMOChannelRefreshErrorAndRetry(t *testing.T) {
	m := newRiverMMOTown(100, 100, nil)
	n := 0
	m.refresh = func() { n++ }
	m.refreshChannels()
	m.refreshChannels()
	if n != 1 || !m.loading {
		t.Fatal(n, m.loading)
	}
	m.channelsError("TIMEOUT")
	if m.loading || m.channels.Message() != "LIST_UNAVAILABLE" {
		t.Fatal(m.loading, m.channels.Message())
	}
	m.refreshChannels()
	if n != 2 || !m.loading {
		t.Fatal(n, m.loading)
	}
	if err := m.channelsResponse(protocol.ChannelsResponse{Channels: []protocol.Channel{{ID: "1", Capacity: 50}}}); err != nil {
		t.Fatal(err)
	}
	if m.loading || m.channels.Message() != "" {
		t.Fatal(m.loading, m.channels.Message())
	}
}

func TestMMOChannelHUDGapAndHitReservation(t *testing.T) {
	b := mmoChannelHUD
	// Every top HUD card, fishing rail and footer control. Check the full
	// rendered/interactive extent, not only the center point.
	avoid := []box{{28, 21, 260, 62}, {985, 21, 267, 55},
		residentTownButton, fishControlInkBounds(fishTownRodHUD),
		fishControlInkBounds(fishTownModeHUD), fishControlInkBounds(riverMotionTownOpen),
		fishStatusHUD, fishReelHUD, {373, 639, 588, 66}}
	footer := townWorldButtons()
	avoid = append(avoid, footer[:]...)
	for _, other := range avoid {
		if mmoOverlap(b, other) {
			t.Fatalf("channel %v overlaps HUD %v", b, other)
		}
	}
	if b.x-288 < 24 || residentTownButton.x-(b.x+b.w) < 24 || b.y+b.h > 95 {
		t.Fatalf("channel no longer fits top strip: %v", b)
	}
	g := farmCheckGame()
	if g.mmoChannelHUDHit(b.x, b.y) || g.townFishingHUDHit(b.x, b.y) {
		t.Fatal("offline mode added an invisible hitbox")
	}
	g.mmoTown = newRiverMMOTown(100, 100, nil)
	for _, pt := range [][2]int{{b.x, b.y}, {b.x + b.w - 1, b.y + b.h - 1}, {b.x + b.w/2, b.y + b.h/2}} {
		if !g.mmoChannelHUDHit(pt[0], pt[1]) || !g.townFishingHUDHit(pt[0], pt[1]) {
			t.Fatal("draw/input/reservation mismatch", pt)
		}
	}
	for _, pt := range [][2]int{{b.x - 1, b.y}, {b.x + b.w, b.y}, {b.x, b.y - 1}, {b.x, b.y + b.h}, {residentTownButton.x + 1, residentTownButton.y + 1}} {
		if g.mmoChannelHUDHit(pt[0], pt[1]) {
			t.Fatal("channel steals another control", pt)
		}
	}
	// Both supported physical viewport widths preserve the separation.
	for _, width := range []int{960, 1280} {
		if (residentTownButton.x-(b.x+b.w))*width/1280 < 18 {
			t.Fatal("viewport gap too small", width)
		}
	}
}

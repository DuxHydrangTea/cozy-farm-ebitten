package desktop

import (
	"fmt"
	"time"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// Explicit opt-in --river-debug only. Never a real multiplayer claim. Mock
// peers have authoritative-shaped DTOs at two server ticks, valid walkable
// positions in the real town, and no write path (the debug game has no save).
func (g *riverGame) prepareMMOTownQA(scene string) (bool, error) {
	switch scene {
	case "mmo-town-players", "mmo-town-dense", "mmo-town-channels", "mmo-town-full", "mmo-town-disconnected", "mmo-town-reduced", "mmo-town-loading", "mmo-town-pending", "mmo-town-night":
	default:
		return false, nil
	}
	if err := g.prepareTownQA("town-square"); err != nil {
		return true, err
	}
	ts := &c.Active().Town
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	m := newRiverMMOTown(float64(ts.Cols*r.Tile), float64(ts.Rows*r.Tile), func() time.Time { return now.Add(200 * time.Millisecond) })
	g.mmoTown = m
	list := protocol.ChannelsResponse{Channels: []protocol.Channel{
		{ID: "01", Online: 3, Capacity: 50}, {ID: "02", Online: 50, Capacity: 50}, {ID: "03", Online: 47, Capacity: 50}, {ID: "04", Online: 12, Capacity: 50}, {ID: "05", Online: 0, Capacity: 50}, {ID: "06", Online: 38, Capacity: 50}, {ID: "07", Online: 50, Capacity: 50},
	}}
	if scene == "mmo-town-loading" {
		m.open = true
		m.loading = true
		return true, nil
	}
	// Dense mock: 49 others before local admission; advertised occupancy
	// refreshes to 50 after the mock join.
	if scene == "mmo-town-dense" {
		list.Channels[0].Online = 49
	}
	if err := m.channelsResponse(list); err != nil {
		return true, err
	}
	n, err := m.channels.BeginJoin("01")
	if err != nil {
		return true, err
	}
	if !m.joined(n, "01", "self", "") {
		return true, fmt.Errorf("mock join failed")
	}
	if scene == "mmo-town-dense" {
		list.Channels[0].Online = 50
		if err = m.channelsResponse(list); err != nil {
			return true, err
		}
	}
	count := 2
	if scene == "mmo-town-dense" {
		count = 49
	}
	center := r.Locate(g.s.Player)
	seen := map[r.Cell]bool{center: true}
	peers := []protocol.TownPeer{{PublicActorID: "self", DisplayName: "Người thử", X: g.s.Player.X, Y: g.s.Player.Y, Facing: protocol.DirectionDown, Motion: protocol.MotionIdle, AppearanceKey: protocol.DefaultAppearanceKey}}
	for radius := 2; radius < 25 && len(peers) <= count; radius++ {
		for dy := -radius; dy <= radius && len(peers) <= count; dy++ {
			for dx := -radius; dx <= radius && len(peers) <= count; dx++ {
				if dx != radius && dx != -radius && dy != radius && dy != -radius {
					continue
				}
				cell := center.Add(dy, dx)
				if seen[cell] || cell.Col < 0 || cell.Row < 0 || cell.Col >= ts.Cols || cell.Row >= ts.Rows || !g.s.Fits(cell.Center()) {
					continue
				}
				seen[cell] = true
				// Spaced samples for the two-player scene, dense fixture otherwise.
				if count == 2 && (dy < 0 || dx == 0 || dy == 0 && dx < 0) {
					continue
				}
				p := cell.Center()
				name := fmt.Sprintf("Nông dân %02d", len(peers))
				if len(peers) == 1 {
					name = "Mây · Công viên"
				}
				if len(peers) == 2 {
					name = "Hồng · Cung điện"
				}
				f := []protocol.Direction{protocol.DirectionDown, protocol.DirectionRight, protocol.DirectionUp, protocol.DirectionLeft}[len(peers)%4]
				peers = append(peers, protocol.TownPeer{PublicActorID: fmt.Sprintf("qa-peer-%02d", len(peers)), DisplayName: name, X: p.X, Y: p.Y, Facing: f, Motion: protocol.MotionIdle, AppearanceKey: protocol.DefaultAppearanceKey})
			}
		}
	}
	if len(peers) != count+1 {
		return true, fmt.Errorf("could not locate %d mock town peers", count)
	}
	for i := 1; i < len(peers); i++ {
		if i%2 == 1 {
			v := r.At(int(peers[i].Y)/r.Tile, int(peers[i].X)/r.Tile).Center()
			v.X += 4
			if g.s.Fits(v) {
				peers[i].Motion = protocol.MotionWalk
				peers[i].Facing = protocol.DirectionRight
			}
		}
	}
	base := protocol.TownSnapshot{Type: protocol.SnapshotMessageType, ChannelID: "01", Sequence: 1, ServerTick: 100, Peers: peers}
	if ok, err := m.acceptSnapshot(n, base, now); !ok || err != nil {
		return true, fmt.Errorf("mock snapshot: %v", err)
	}
	next := base
	next.Sequence++
	next.ServerTick += 2
	next.Peers = append([]protocol.TownPeer(nil), peers...)
	for i := 1; i < len(next.Peers); i++ {
		// One short horizontal movement when the neighboring pixels fit.
		p := &next.Peers[i]
		v := r.At(int(p.Y)/r.Tile, int(p.X)/r.Tile).Center()
		v.X += 4
		if i%2 == 1 && g.s.Fits(v) {
			p.X += 4
			p.Facing = protocol.DirectionRight
			p.Motion = protocol.MotionWalk
		}
	}
	if ok, err := m.acceptSnapshot(n, next, now.Add(100*time.Millisecond)); !ok || err != nil {
		return true, fmt.Errorf("mock snapshot: %v", err)
	}
	switch scene {
	case "mmo-town-channels":
		m.open = true
	case "mmo-town-pending":
		m.open = true
		if _, err = m.channels.BeginJoin("03"); err != nil {
			return true, err
		}
	case "mmo-town-full":
		m.open = true
		n, err = m.channels.BeginJoin("03")
		if err != nil {
			return true, err
		}
		m.joined(n, "03", "", "CHANNEL_FULL")
		list.Channels[2].Online = 50
		if err = m.channelsResponse(list); err != nil {
			return true, err
		}
	case "mmo-town-disconnected":
		m.leave()
		m.open = true
	case "mmo-town-reduced":
		g.ui.reduced = true
	case "mmo-town-night":
		g.s.Minutes = g.s.Minutes/r.Day*r.Day + 20*60
	}
	m.refresh = func() { _ = m.channelsResponse(list) }
	m.join = func(epoch uint64, id string) { m.joined(epoch, id, "self", "") }
	return true, nil
}

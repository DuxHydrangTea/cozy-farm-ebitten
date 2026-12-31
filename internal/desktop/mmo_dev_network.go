//go:build cozydev && !js

package desktop

import (
	"math"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

func (g *mmoShell) devNetwork(m *d.Meter, p d.PlayerInfo) d.NetworkInfo {
	v := m.Snapshot()
	v.Pending = g.pending != nil
	v.Command = g.commands.busy
	switch p.Scene {
	case "farm":
		v.Link = g.movement.socket != nil
		v.Predicted = g.movement.prediction.rendered
		if p.PoseValid {
			a := g.movement.pose
			v.Ack = a.AckSeq
			v.ServerTick = a.ServerTick
			v.VisualGap = math.Hypot(p.X-g.movement.lastVisual.X, p.Y-g.movement.lastVisual.Y)
		}
	case "town":
		v.Link = g.town.conn != nil
		v.Predicted = g.town.lastPredicted
		if g.town.hasFrame {
			v.ServerTick = g.town.frame.Snapshot.ServerTick
		}
		if p.PoseValid && g.town.hasLastVisual {
			v.VisualGap = math.Hypot(p.X-g.town.lastVisual.X, p.Y-g.town.lastVisual.Y)
		}
	case "indoor":
		v.Link = g.indoor.socket != nil
		if v.Link {
			if a, ok := g.indoor.socket.LatestPose(); ok {
				v.Ack = a.AckSeq
				v.ServerTick = a.ServerTick
			}
		}
	}
	return v
}

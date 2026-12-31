//go:build cozydev && !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

func devAction(a playerAction) string {
	switch a {
	case playerIdle:
		return "idle"
	case playerMoving:
		return "move"
	case playerUsingTool:
		return "tool"
	case playerFishing:
		return "fishing"
	default:
		return "locked"
	}
}

func devDirection(v protocol.Direction) string {
	if v.IsValid() {
		return string(v)
	}
	return "unknown"
}

func (g *mmoShell) devPlayer() d.PlayerInfo {
	p := &g.player
	v := d.PlayerInfo{Scene: "login", Action: devAction(p.Current.action), Previous: devAction(p.Previous.action), Entered: p.EnteredTick, Direction: devDirection(p.output()), Focused: g.controls.focused, NeutralRequired: g.inputFocusBlocked}
	if g.auth.AccessToken == "" {
		return v
	}
	switch g.location() {
	case locationFarm:
		v.Scene = "farm"
		v.NeutralRequired = v.NeutralRequired || g.farmNeutral
		if g.movement.hasPose {
			a := g.movement.pose
			v.X, v.Y, v.Facing, v.PoseValid = a.X, a.Y, devDirection(a.Facing), true
		}
	case locationTown:
		v.Scene = "town"
		v.NeutralRequired = v.NeutralRequired || g.town.requireNeutral
		if g.town.hasFrame {
			a := g.town.frame.Self
			v.X, v.Y, v.Facing, v.PoseValid = a.X, a.Y, devDirection(a.Facing), true
		}
	case locationIndoor:
		v.Scene = "indoor"
		v.NeutralRequired = v.NeutralRequired || g.indoor.neutral
		if g.indoor.socket != nil {
			if a, ok := g.indoor.socket.LatestPose(); ok {
				v.X, v.Y, v.Facing, v.PoseValid = a.X, a.Y, devDirection(a.Facing), true
			}
		}
	default:
		v.Scene = "transition"
	}
	return v
}

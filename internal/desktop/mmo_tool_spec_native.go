//go:build !js

package desktop

import (
	"time"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Presentation only. Server cooldowns and retry windows are independent.
const mmoSwingDuration = 400 * time.Millisecond

type mmoToolVisualSpec struct {
	kind   protocol.CommandType
	action actors.Action
	impact time.Duration
}

func toolVisualSpec(kind protocol.CommandType) mmoToolVisualSpec {
	specs := [...]mmoToolVisualSpec{
		{protocol.CommandHoe, actors.Till, time.Second / 15},
		// Preserve the existing pattern fallback pose.
		{protocol.CommandWaterPattern, actors.Till, time.Second / 15},
		{protocol.CommandSow, actors.Sow, 4 * time.Second / 15},
		{protocol.CommandWater, actors.Water, 2 * time.Second / 15},
		{protocol.CommandHarvest, actors.Harvest, 2 * time.Second / 15},
		{protocol.CommandClear, actors.Chop, time.Second / 15},
		{protocol.CommandStrikeSurface, actors.Mine, time.Second / 15},
	}
	for _, spec := range specs {
		if spec.kind == kind {
			return spec
		}
	}
	return specs[0] // historical fallback
}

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
	kind         protocol.CommandType
	action       actors.Action
	impact       time.Duration
	singleTarget bool
}

func toolSpecs() [7]mmoToolVisualSpec {
	return [7]mmoToolVisualSpec{
		{protocol.CommandHoe, actors.Till, time.Second / 15, true},
		// Preserve the existing pattern fallback pose.
		{protocol.CommandWaterPattern, actors.Till, time.Second / 15, false},
		{protocol.CommandSow, actors.Sow, 4 * time.Second / 15, true},
		{protocol.CommandWater, actors.Water, 2 * time.Second / 15, true},
		{protocol.CommandHarvest, actors.Harvest, 2 * time.Second / 15, true},
		{protocol.CommandClear, actors.Chop, time.Second / 15, true},
		{protocol.CommandStrikeSurface, actors.Mine, time.Second / 15, true},
	}
}

func lookupToolSpec(kind protocol.CommandType) (mmoToolVisualSpec, bool) {
	specs := toolSpecs()
	for _, spec := range specs {
		if kind == spec.kind {
			return spec, true
		}
	}
	return specs[0], false // historical animation fallback only
}

func toolVisualSpec(kind protocol.CommandType) mmoToolVisualSpec {
	spec, _ := lookupToolSpec(kind)
	return spec
}
func isMMOTool(kind protocol.CommandType) bool {
	_, ok := lookupToolSpec(kind)
	return ok
}

// Local interaction previews. The server still validates all distances.
const (
	mmoBuildRange = 64
	mmoWellRange  = 25
)

type mmoWalkSpec struct {
	maxDelta, epsilon, speed, maxStep, cycle float64
	hold, turn                               time.Duration
}

func walkSpec() mmoWalkSpec {
	return mmoWalkSpec{maxDelta: 0.05, epsilon: 0.01, speed: 105, maxStep: 6, cycle: 63, hold: 85 * time.Millisecond, turn: 140 * time.Millisecond}
}

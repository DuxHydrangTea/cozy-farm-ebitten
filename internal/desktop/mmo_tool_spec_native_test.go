//go:build !js

package desktop

import (
	"testing"
	"time"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestMMOToolSpec(t *testing.T) {
	for _, c := range []struct {
		kind   protocol.CommandType
		action actors.Action
		ns     time.Duration
	}{
		{"water_pattern", actors.Till, 66666666}, {"hoe", actors.Till, 66666666}, {"sow", actors.Sow, 266666666}, {"water", actors.Water, 133333333},
		{"harvest", actors.Harvest, 133333333}, {"clear", actors.Chop, 66666666}, {"strike_surface", actors.Mine, 66666666},
	} {
		spec := toolVisualSpec(c.kind)
		if spec.kind != c.kind || spec.action != c.action || spec.impact != c.ns {
			t.Fatalf("%s: %+v", c.kind, spec)
		}
	}
	v := mmoCadenceVisual{id: "a", start: time.Unix(10, 0)}
	if _, ok := v.pose(v.start.Add(400*time.Millisecond - 1)); !ok {
		t.Fatal("short swing")
	}
	if _, ok := v.pose(v.start.Add(400 * time.Millisecond)); ok {
		t.Fatal("long swing")
	}
}

func TestMMOToolRegistry(t *testing.T) {
	seen := map[protocol.CommandType]bool{}
	for _, v := range toolSpecs() {
		if seen[v.kind] || !isMMOTool(v.kind) || v.kind == "" || v.impact <= 0 || v.impact >= mmoSwingDuration || v.singleTarget == (v.kind == protocol.CommandWaterPattern) {
			t.Fatal(v)
		}
		seen[v.kind] = true
	}
	if isMMOTool("unknown") || toolVisualSpec("unknown").kind != protocol.CommandHoe {
		t.Fatal("fallback granted a command")
	}
}

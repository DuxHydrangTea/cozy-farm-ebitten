package river

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

func testNode(id string, anchor Cell) ResourceNodeSpec {
	return ResourceNodeSpec{ID: id, Anchor: anchor, MaterialKey: "ore.test", Hits: 3, Yield: 2, RespawnDays: 2}
}

func mustResourceNodes(t *testing.T, specs []ResourceNodeSpec, saved []ResourceNodeState) *ResourceNodes {
	t.Helper()
	n, err := NewResourceNodes(specs, saved)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func reloadResourceNodes(t *testing.T, n *ResourceNodes, specs []ResourceNodeSpec) *ResourceNodes {
	t.Helper()
	data, err := json.Marshal(n.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var saved []ResourceNodeState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	loaded := mustResourceNodes(t, specs, saved)
	if !reflect.DeepEqual(n.Snapshot(), loaded.Snapshot()) {
		t.Fatalf("round trip changed state: %s -> %+v", data, loaded.Snapshot())
	}
	return loaded
}

func TestResourceNodeHitAndRewardAtomicAcrossReload(t *testing.T) {
	d := testNode("ore.alpha", At(10, 10))
	specs := []ResourceNodeSpec{d}
	nodes := mustResourceNodes(t, specs, nil)
	bag, capacity, attempts := 3, 4, 0
	grant := func(reward ResourceNodeReward) bool {
		attempts++
		if reward != (ResourceNodeReward{MaterialKey: d.MaterialKey, Quantity: d.Yield}) {
			t.Errorf("wrong material/quantity: %+v", reward)
		}
		if reward.Quantity > capacity-bag {
			return false
		}
		bag += reward.Quantity
		return true
	}
	for _, tc := range []struct {
		id   string
		tool Tool
		day  int
	}{
		{"ore.missing", Clear, 0},
		{d.ID, Hoe, 0},
		{d.ID, Pour, 0},
		{d.ID, Clear, -1},
		{d.ID, Clear, math.MaxInt},
	} {
		if got := nodes.Strike(tc.id, tc.tool, tc.day, grant); got != ResourceHitInvalid {
			t.Fatalf("invalid strike accepted: %+v: %v", tc, got)
		}
	}
	if attempts != 0 || len(nodes.Snapshot()) != 0 {
		t.Fatal("invalid strikes mutated the deposit or called inventory")
	}
	if got := nodes.Strike(d.ID, Clear, 0, grant); got != ResourceHitDamaged {
		t.Fatalf("first hit = %v", got)
	}
	nodes = reloadResourceNodes(t, nodes, specs)
	if got := nodes.Strike(d.ID, Clear, 0, grant); got != ResourceHitDamaged || attempts != 0 {
		t.Fatalf("second hit = %v, grants = %d", got, attempts)
	}
	before := nodes.Snapshot()
	if got := nodes.Strike(d.ID, Clear, 0, nil); got != ResourceHitRewardBlocked {
		t.Fatalf("missing grant adapter = %v", got)
	}
	if got := nodes.Strike(d.ID, Clear, 0, grant); got != ResourceHitRewardBlocked {
		t.Fatalf("full bag = %v", got)
	}
	if bag != 3 || attempts != 1 || !reflect.DeepEqual(before, nodes.Snapshot()) {
		t.Fatalf("denied final hit changed bag/node: %d / %+v", bag, nodes.Snapshot())
	}
	nodes = reloadResourceNodes(t, nodes, specs)
	capacity = 5
	if got := nodes.Strike(d.ID, Clear, 0, grant); got != ResourceHitDepleted {
		t.Fatalf("last hit = %v", got)
	}
	_, depleted, _ := nodes.Node(d.ID)
	if bag != 5 || attempts != 2 || depleted.Remaining != 0 || depleted.RespawnDay != 2 {
		t.Fatalf("reward or due day incorrect: %d, %+v", bag, depleted)
	}
	nodes = reloadResourceNodes(t, nodes, specs)
	if got := nodes.Strike(d.ID, Clear, 99, grant); got != ResourceHitInvalid || bag != 5 || attempts != 2 {
		t.Fatalf("duplicate strike paid after reload: hit=%v bag=%d attempts=%d", got, bag, attempts)
	}
}

func TestResourceRespawnIsDeterministicAndSkipsOccupiedAnchors(t *testing.T) {
	a, b := testNode("ore.a", At(10, 10)), testNode("ore.b", At(10, 11))
	a.Hits, b.Hits = 1, 1
	specs := []ResourceNodeSpec{b, a}
	nodes := mustResourceNodes(t, specs, nil)
	for _, d := range specs {
		if nodes.Strike(d.ID, Clear, 5, func(ResourceNodeReward) bool { return true }) != ResourceHitDepleted {
			t.Fatalf("one-hit node %s was not depleted", d.ID)
		}
	}
	if s := nodes.Snapshot(); s[0].ID != a.ID || s[1].ID != b.ID {
		t.Fatalf("snapshot not stable: %+v", s)
	}
	nodes = reloadResourceNodes(t, nodes, specs)
	if got := nodes.Respawn(6, func(Cell) bool {
		t.Fatal("occupancy checked before the due day")
		return false
	}); len(got) != 0 {
		t.Fatalf("early respawn: %v", got)
	}
	if got := nodes.Respawn(7, nil); len(got) != 0 {
		t.Fatalf("missing occupancy adapter respawned %v", got)
	}
	for _, occupiedBy := range []string{"player", "crop", "placed object"} {
		t.Run(occupiedBy, func(t *testing.T) {
			if got := nodes.Respawn(7, func(Cell) bool { return true }); len(got) != 0 {
				t.Fatalf("occupied anchor respawned %v", got)
			}
		})
	}
	var checked []Cell
	got := nodes.Respawn(7, func(p Cell) bool {
		checked = append(checked, p)
		return p == b.Anchor
	})
	if !slices.Equal(got, []string{a.ID}) || !slices.Equal(checked, []Cell{a.Anchor, b.Anchor}) {
		t.Fatalf("respawn order/result: %v, %v", checked, got)
	}
	if s := nodes.Snapshot(); len(s) != 1 || s[0].ID != b.ID || s[0].RespawnDay != 7 {
		t.Fatalf("occupied node lost or due day shifted: %+v", s)
	}
	nodes = reloadResourceNodes(t, nodes, specs)
	got = nodes.Respawn(15, func(Cell) bool { return false })
	if !slices.Equal(got, []string{b.ID}) || len(nodes.Snapshot()) != 0 {
		t.Fatalf("missed dawn should restore only the remaining node: %v", got)
	}
	if got := nodes.Respawn(15, func(Cell) bool { return false }); len(got) != 0 {
		t.Fatalf("repeat clock tick respawned %v", got)
	}
	for _, d := range specs {
		_, current, _ := nodes.Node(d.ID)
		if current.Remaining != d.Hits || current.RespawnDay != 0 {
			t.Fatalf("restored node not pristine: %+v", current)
		}
	}
}

func TestResourceNodeRejectsInvalidConfigAndDelta(t *testing.T) {
	d := testNode("ore.a", At(10, 10))
	second := testNode("ore.b", At(10, 11))
	for _, tc := range []struct {
		name string
		edit func(*ResourceNodeSpec)
	}{
		{"empty ID", func(d *ResourceNodeSpec) { d.ID = "" }},
		{"invalid ID", func(d *ResourceNodeSpec) { d.ID = "ore A" }},
		{"unsafe material key", func(d *ResourceNodeSpec) { d.MaterialKey = "../ore" }},
		{"out-of-bounds anchor", func(d *ResourceNodeSpec) { d.Anchor = At(-1, 0) }},
		{"lake anchor", func(d *ResourceNodeSpec) { d.Anchor = At(95, 163) }},
		{"invalid hits", func(d *ResourceNodeSpec) { d.Hits = 0 }},
		{"invalid yield", func(d *ResourceNodeSpec) { d.Yield = maxResourceNodeYield + 1 }},
		{"invalid cooldown", func(d *ResourceNodeSpec) { d.RespawnDays = -1 }},
		{"duplicate ID", func(d *ResourceNodeSpec) { d.ID = second.ID }},
		{"duplicate anchor", func(d *ResourceNodeSpec) { d.Anchor = second.Anchor }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cp := d
			tc.edit(&cp)
			if _, err := NewResourceNodes([]ResourceNodeSpec{cp, second}, nil); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
	for _, tc := range []struct {
		name  string
		saved []ResourceNodeState
	}{
		{"unknown ID", []ResourceNodeState{{ID: "ore.removed", Remaining: 1}}},
		{"negative hits", []ResourceNodeState{{ID: d.ID, Remaining: -1}}},
		{"redundant pristine", []ResourceNodeState{{ID: d.ID, Remaining: d.Hits}}},
		{"missing due day", []ResourceNodeState{{ID: d.ID}}},
		{"partial with due day", []ResourceNodeState{{ID: d.ID, Remaining: 1, RespawnDay: 3}}},
		{"duplicate state", []ResourceNodeState{{ID: d.ID, Remaining: 1}, {ID: d.ID, Remaining: 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewResourceNodes([]ResourceNodeSpec{d, second}, tc.saved); err == nil {
				t.Fatal("accepted invalid saved delta")
			}
		})
	}
}

func TestResourceNodeOwnsStateAndBlocksReentrantMutation(t *testing.T) {
	d := testNode("ore.a", At(10, 10))
	specs := []ResourceNodeSpec{d}
	saved := []ResourceNodeState{{ID: d.ID, Remaining: 1}}
	nodes := mustResourceNodes(t, specs, saved)
	specs[0].Hits, saved[0].Remaining = 10, 10
	nodes.Snapshot()[0].Remaining = 20
	grantCalls := 0
	if got := nodes.Strike(d.ID, Clear, 1, func(ResourceNodeReward) bool {
		grantCalls++
		if got := nodes.Strike(d.ID, Clear, 1, func(ResourceNodeReward) bool {
			t.Fatal("nested reward")
			return true
		}); got != ResourceHitInvalid {
			t.Errorf("nested strike = %v", got)
		}
		return true
	}); got != ResourceHitDepleted || grantCalls != 1 {
		t.Fatalf("owned state changed: %v, grants %d", got, grantCalls)
	}
}

func TestResourceNodesDoNotChangeTierZeroLegacyRock(t *testing.T) {
	c := At(10, 10)
	s := &State{Wood: 7, Player: c.Add(0, 1).Center(), Objects: []Object{{Kind: Rock, Foot: c}}}
	s.mark(0)
	if got := s.Use(Clear, c, At(0, -1), 0); got != 1 || s.Wood != 9 || s.Index(c) >= 0 {
		t.Fatalf("legacy rock should grant exactly two materials and disappear: got=%d wood=%d", got, s.Wood)
	}
	if got := s.Use(Clear, c, At(0, -1), 0); got != 0 || s.Wood != 9 {
		t.Fatalf("legacy rock should not pay twice: got=%d wood=%d", got, s.Wood)
	}
}

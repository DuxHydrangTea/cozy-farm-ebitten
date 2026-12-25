package river

import (
	"encoding/json"
	"image"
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

func TestResourceRespawnIsDeterministicAndSkipsOccupiedFootprints(t *testing.T) {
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
	if got := nodes.Respawn(6, func(image.Rectangle) bool {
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
			if got := nodes.Respawn(7, func(image.Rectangle) bool { return true }); len(got) != 0 {
				t.Fatalf("occupied footprint respawned %v", got)
			}
		})
	}
	var checked []image.Rectangle
	groundA, _ := nodes.Footprint(a.ID)
	groundB, _ := nodes.Footprint(b.ID)
	got := nodes.Respawn(7, func(ground image.Rectangle) bool {
		checked = append(checked, ground)
		return ground == groundB
	})
	if !slices.Equal(got, []string{a.ID}) || !slices.Equal(checked, []image.Rectangle{groundA, groundB}) {
		t.Fatalf("respawn order/result: %v, %v", checked, got)
	}
	if s := nodes.Snapshot(); len(s) != 1 || s[0].ID != b.ID || s[0].RespawnDay != 7 {
		t.Fatalf("occupied node lost or due day shifted: %+v", s)
	}
	nodes = reloadResourceNodes(t, nodes, specs)
	got = nodes.Respawn(15, func(image.Rectangle) bool { return false })
	if !slices.Equal(got, []string{b.ID}) || len(nodes.Snapshot()) != 0 {
		t.Fatalf("missed dawn should restore only the remaining node: %v", got)
	}
	if got := nodes.Respawn(15, func(image.Rectangle) bool { return false }); len(got) != 0 {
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

func TestResourceNodeGroundBoundsTouchEdgesButDoNotOverlap(t *testing.T) {
	a, b := testNode("ore.a", At(10, 10)), testNode("ore.b", At(10, 11))
	a.GroundFootprint = ResourceNodeFootprint{X: -4, Y: -3, Width: 15, Height: 6}
	b.GroundFootprint = ResourceNodeFootprint{X: -5, Y: -3, Width: 7, Height: 6}
	aBounds := image.Rect(164, 165, 179, 171)
	bBounds := image.Rect(179, 165, 186, 171)
	nodes := mustResourceNodes(t, []ResourceNodeSpec{a, b}, nil)
	for id, want := range map[string]image.Rectangle{a.ID: aBounds, b.ID: bBounds} {
		if got, ok := nodes.Footprint(id); !ok || got != want {
			t.Fatalf("%s ground bounds %v, %v, want %v", id, got, ok, want)
		}
	}
	if _, ok := nodes.Footprint("ore.unknown"); ok {
		t.Fatal("unknown node reported ground bounds")
	}
	b.GroundFootprint.X--
	for _, specs := range [][]ResourceNodeSpec{{a, b}, {b, a}} {
		if _, err := NewResourceNodes(specs, nil); err == nil {
			t.Fatal("accepted one-pixel overlap between different anchors")
		}
	}
}

func TestResourceNodeGroundBoundsValidateExtentBeforeArithmetic(t *testing.T) {
	const width, height = Cols * Tile, Rows * Tile
	d := testNode("ore.bounds", At(Rows-1, Cols-1))
	nodes := mustResourceNodes(t, []ResourceNodeSpec{d}, nil)
	if got, ok := nodes.Footprint(d.ID); !ok || got != image.Rect(width-Tile, height-Tile, width, height) {
		t.Fatalf("default footprint at exact world edge: %v, %v", got, ok)
	}
	for _, tc := range []struct {
		name   string
		anchor Cell
		ground ResourceNodeFootprint
	}{
		{"outside east", d.Anchor, ResourceNodeFootprint{X: 7, Width: 2, Height: 1}},
		{"outside south", d.Anchor, ResourceNodeFootprint{Y: 7, Width: 1, Height: 2}},
		{"outside west", At(0, 0), ResourceNodeFootprint{X: -9, Width: 2, Height: 1}},
		{"outside north", At(0, 0), ResourceNodeFootprint{Y: -9, Width: 1, Height: 2}},
		{"nonpositive extent", d.Anchor, ResourceNodeFootprint{Width: -1, Height: 2}},
		{"partial extent", d.Anchor, ResourceNodeFootprint{Height: 2}},
		{"extreme offsets", d.Anchor, ResourceNodeFootprint{X: math.MinInt, Y: math.MaxInt, Width: 1, Height: 1}},
		{"extreme extent", d.Anchor, ResourceNodeFootprint{Width: math.MaxInt, Height: math.MaxInt}},
		{"not on anchor", At(10, 10), ResourceNodeFootprint{X: 8, Width: 1, Height: 1}},
		{"touches road", At(54, 120), ResourceNodeFootprint{Y: 7, Width: 1, Height: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.Anchor, d.GroundFootprint = tc.anchor, tc.ground
			if Land(d.Anchor) != Grass {
				t.Fatalf("fixture anchor %v is not grass", d.Anchor)
			}
			if _, err := NewResourceNodes([]ResourceNodeSpec{d}, nil); err == nil {
				t.Fatal("accepted invalid footprint")
			}
		})
	}
}

func TestResourceNodeRespawnChecksOverhangOutsideAnchor(t *testing.T) {
	d := testNode("ore.overhang", At(10, 10))
	d.Hits = 1
	d.GroundFootprint = ResourceNodeFootprint{X: -4, Y: -3, Width: 16, Height: 6}
	nodes := mustResourceNodes(t, []ResourceNodeSpec{d}, nil)
	if nodes.Strike(d.ID, Clear, 0, func(ResourceNodeReward) bool { return true }) != ResourceHitDepleted {
		t.Fatal("expected depleted test node")
	}
	anchor := image.Rect(160, 160, 176, 176)
	blocker := image.Rect(176, 167, 177, 168)
	if anchor.Overlaps(blocker) {
		t.Fatal("blocker fixture must be outside anchor")
	}
	occupied := func(ground image.Rectangle) bool { return ground.Overlaps(blocker) }
	if got := nodes.Respawn(2, occupied); len(got) != 0 {
		t.Fatalf("respawn clipped edge collider beyond anchor: %v", got)
	}
	blocker = image.Rect(180, 167, 181, 168)
	if got := nodes.Respawn(2, occupied); !slices.Equal(got, []string{d.ID}) {
		t.Fatalf("edge-only contact should clear due node: %v", got)
	}
}

func TestResourceNodeReloadKeepsDueDayWhenCooldownChanges(t *testing.T) {
	d := testNode("ore.cooldown", At(10, 10))
	d.Hits, d.RespawnDays = 1, 1
	nodes := mustResourceNodes(t, []ResourceNodeSpec{d}, nil)
	grant := func(ResourceNodeReward) bool { return true }
	if nodes.Strike(d.ID, Clear, careDay(360), grant) != ResourceHitDepleted {
		t.Fatal("first care-day hit did not deplete node")
	}
	d.RespawnDays = 9
	nodes = reloadResourceNodes(t, nodes, []ResourceNodeSpec{d})
	clear := func(image.Rectangle) bool { return false }
	dawn := 360 + Day
	if got := nodes.Respawn(careDay(dawn-1), clear); len(got) != 0 {
		t.Fatalf("respawned before 06:00: %v", got)
	}
	if got := nodes.Respawn(careDay(dawn), clear); !slices.Equal(got, []string{d.ID}) {
		t.Fatalf("saved due day should survive longer cooldown: %v", got)
	}
	if nodes.Strike(d.ID, Clear, careDay(dawn), grant) != ResourceHitDepleted {
		t.Fatal("renewed node did not deplete")
	}
	if state := nodes.Snapshot(); len(state) != 1 || state[0].RespawnDay != 10 {
		t.Fatalf("new depletion did not use the new cooldown: %+v", state)
	}
	d.RespawnDays = 1
	nodes = reloadResourceNodes(t, nodes, []ResourceNodeSpec{d})
	if got := nodes.Respawn(9, clear); len(got) != 0 {
		t.Fatalf("shorter cooldown should not move saved due day earlier: %v", got)
	}
	if got := nodes.Respawn(10, clear); !slices.Equal(got, []string{d.ID}) {
		t.Fatalf("saved due day should survive shorter cooldown: %v", got)
	}
}

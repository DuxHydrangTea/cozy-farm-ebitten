//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func feelClockFixture(t *testing.T, s *r.State, at time.Time) {
	t.Helper()
	c, m, err := realtime.NewCursor(s.Minutes, at, realtime.Vietnam)
	if err != nil {
		t.Fatal(err)
	}
	s.Minutes, s.Realtime = m.NewMinute, &c
}

func TestFEEL01CosmeticClockAdvancePauseReanchorOwner(t *testing.T) {
	server := time.Date(2026, 12, 29, 5, 0, 48, 250000000, time.UTC)
	local := time.Unix(200, 0)
	g := farmCheckGame()
	feelClockFixture(t, g.s, server)
	before, _ := json.Marshal(g.s)
	step := func(owner, farm string, stamp time.Time, delta time.Duration, active bool) float64 {
		t.Helper()
		g.updateMMOCosmetic(owner, farm, stamp, local.Add(delta), int(delta/time.Millisecond), active, false)
		v, ok := g.mmoCosmeticSecond()
		if !ok {
			t.Fatal("missing cosmetic clock")
		}
		return v
	}
	if v := step("owner", "farm", server, 0, true); v != 48.25 {
		t.Fatal("server anchor", v)
	}
	firstTick := g.mmoCosmeticLoopTick(0)
	if v := step("owner", "farm", server, 15*time.Second, true); v != 63.25 {
		t.Fatal("must keep moving while idle GET preempted", v)
	}
	if g.mmoCosmeticLoopTick(0)-firstTick != 900 ||
		g.townCosmeticPoseTime() != r.RealtimeTownCosmeticPoseTime(63.25) ||
		g.townPoseTime() != r.LegacyTownPoseTime(g.frame%r.TownLifeTicksPerMinute) {
		t.Fatal("optional loops/yard didn't advance or interactive clock changed")
	}
	// Accepted response was delayed by one second: no backward motion.
	if v := step("owner", "farm", server.Add(14*time.Second), 15*time.Second, true); v != 63.25 {
		t.Fatal("delayed reanchor jumped", v)
	}
	if v := step("owner", "farm", server.Add(14*time.Second), 17*time.Second, true); v != 64.25 {
		t.Fatal("reanchor failed to resume", v)
	}
	if v := step("owner", "farm", time.Time{}, 25*time.Second, false); v != 64.25 {
		t.Fatal("hidden preview advanced", v)
	}
	if v := step("owner", "farm", server.Add(14*time.Second), 40*time.Second, true); v != 64.25 {
		t.Fatal("resume replayed hidden time", v)
	}
	if v := step("owner", "farm", server.Add(14*time.Second), 41*time.Second, true); v != 65.25 {
		t.Fatal("resume pace", v)
	}
	if v := step("owner", "new-farm", server, 42*time.Second, true); v != 48.25 {
		t.Fatal("prior farm clock leaked", v)
	}
	// Exact same State pointer is not sufficient; owner/farm identity is.
	g.updateMMOCosmetic("", "", time.Time{}, local.Add(43*time.Second), 43, false, false)
	if _, ok := g.mmoCosmeticSecond(); ok {
		t.Fatal("logout retained a cosmetic sample")
	}
	after, _ := json.Marshal(g.s)
	if !bytes.Equal(before, after) {
		t.Fatal("clock mutated save")
	}
}

func TestFEEL01CosmeticSnapshotRolloverAndExport(t *testing.T) {
	server := time.Date(2026, 12, 29, 5, 0, 59, 800000000, time.UTC)
	local := time.Unix(123, 0)
	s, i, _ := customRenderPenFixture(t, r.Barn)
	feelClockFixture(t, s, server)
	g := &riverGame{s: s}
	g.updateMMOCosmetic("owner", "farm", server, local, 1, true, true)
	g.updateMMOCosmetic("owner", "farm", server, local.Add(300*time.Millisecond), 2, true, true)
	first, visible := g.riverLivestockPose(i, 0)
	if !visible {
		t.Fatal("livestock hidden")
	}
	cp := *s
	cursor := *s.Realtime
	cursor.AppliedUnix++
	cp.Realtime = &cursor
	cp.Minutes++
	cp.Remaining--
	g.adoptRealtimeCandidate(&cp)
	if _, ok := g.mmoCosmeticSecond(); ok {
		t.Fatal("old sample applied to different snapshot before acceptance")
	}
	g.updateMMOCosmetic("owner", "farm", server.Add(300*time.Millisecond), local.Add(300*time.Millisecond), 3, true, true)
	q, visible := g.riverLivestockPose(i, 0)
	if !visible || q.Action != first.Action || q.Facing != first.Facing || world.Dist2(q.Position, first.Position) > 1e-12 || math.Abs(q.Elapsed-first.Elapsed) > 1e-6 {
		t.Fatal("same-owner minute rollover jumped", first, q)
	}
	g.treeRenderExport = true
	export, ok := g.riverLivestockPose(i, 0)
	want, visible := cp.LivestockPoseAtRealtime(i, 0, float64(cursor.AppliedUnix%60))
	if !ok || !visible || export != want {
		t.Fatal("export used moving local clock")
	}
	g.treeRenderExport = false
}

func TestFEEL01CosmeticBeeRefreshProjectionAndSceneIsolation(t *testing.T) {
	server := time.Date(2026, 12, 29, 5, 0, 0, 0, time.UTC)
	local := time.Unix(100, 0)
	g := farmCheckGame()
	s := g.s
	feelClockFixture(t, s, server)
	s.Hives = &r.HiveState{NextHiveID: 1}
	s.Objects = append(s.Objects, r.Object{Kind: r.Hive, Foot: r.At(70, 120), Hive: &r.HiveMeta{ID: 1, Level: 1}})
	s.Fields[r.At(71, 120).ID()] = r.Plot{Planted: true}
	before, _ := json.Marshal(s)
	for tick := 0; tick < 80; tick++ {
		g.updateMMOCosmetic("a", "f", server, local.Add(time.Duration(tick)*time.Second/60), tick, true, true)
	}
	b := &g.hiveBees
	if b.n != 3 || b.bees[0].age == 0 && b.bees[0].serial == 0 {
		t.Fatal("bees absent or not advancing", b.n, b.bees[0])
	}
	beforeRefresh := b.bees[0]
	cp := *s
	c := *s.Realtime
	c.AppliedUnix++
	cp.Realtime = &c
	g.adoptRealtimeCandidate(&cp)
	g.updateMMOCosmetic("a", "f", server.Add(time.Second), local.Add(80*time.Second/60), 80, true, true)
	if b.owner != &cp || b.n != 3 || b.bees[0].serial < beforeRefresh.serial || b.bees[0].seed != beforeRefresh.seed ||
		b.bees[0].age == 1 && b.bees[0].serial == 0 && beforeRefresh.age > 1 {
		t.Fatal("same owner refresh reset bee flight", beforeRefresh, b.bees[0])
	}
	// Real movement projection borrows a shallow State; only Player changes.
	projected := 0
	var movement mmoMovementUI
	movement.withPresentation(g, s.Player, func() {
		projected = len(hiveBeePoses(b, g.renderState(), false, false))
	})
	if projected != 3 {
		t.Fatal("bee draw lost due to render-owned State pointer", projected)
	}
	if len(hiveBeePoses(b, s, false, false)) != 0 {
		t.Fatal("old snapshot still renders current bees")
	}
	g.ui = &Game{reduced: true}
	g.updateMMOCosmetic("a", "f", server.Add(time.Second), local.Add(81*time.Second/60), 81, true, true)
	a := hiveBeePoses(b, &cp, true, false)
	g.updateMMOCosmetic("a", "f", server.Add(time.Second), local.Add(82*time.Second/60), 82, true, true)
	if !slices.Equal(a, hiveBeePoses(b, &cp, true, false)) {
		t.Fatal("reduced motion did not settle")
	}
	cp.Objects = slices.Clone(cp.Objects)
	cp.Objects = cp.Objects[:len(cp.Objects)-1]
	newState := cp
	g.adoptRealtimeCandidate(&newState)
	g.updateMMOCosmetic("a", "f", server.Add(2*time.Second), local.Add(83*time.Second/60), 83, true, true)
	if b.n != 0 {
		t.Fatal("removed hive retained local bees")
	}
	g.updateMMOCosmetic("a", "f", server.Add(2*time.Second), local.Add(84*time.Second/60), 84, true, false)
	if b.owner != nil || g.realtimeSession.mmoCosmetic.hiveOwner != nil {
		t.Fatal("town/interior retained farm bee cache")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("bee renderer mutated original world")
	}
}

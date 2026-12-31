//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func mmoHoverQA(t *testing.T) (*mmoShell, *cadenceDesktopMock) {
	g, m, _ := makeCadenceDesktopQA(t)
	g.loaded.Profile = client.Profile{Account: g.auth.Account, FarmID: g.auth.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
	return g, m
}

func TestMMOCropHoverReadOnlyAndBounded(t *testing.T) {
	g, _ := mmoHoverQA(t)
	q := r.At(59, 94)
	f := r.Plot{Planted: true, Crop: r.CropWheat, Growth: .5, Moist: 27}
	g.preview.s.Fields[q.ID()] = f
	cam := riverCamera{x: q.Col*32 - 560, y: q.Row*32 - 300, px: q.Col*32 + 5, py: (q.Row - 2) * 32}
	before, _ := json.Marshal(g.preview.s)
	cell, p, ok := g.mmoCropHoverPlot(cam, 576, 316)
	if !ok || cell != q || p != f {
		t.Fatal(cell, p, ok)
	}
	name, status, fraction := mmoCropHoverText(g.preview.s, p)
	if name != f.Crop.Name() || !strings.Contains(status, "~") || !strings.Contains(status, "ẩm") || fraction <= 0 || fraction >= 1 {
		t.Fatal(name, status, fraction)
	}
	p.Growth = .99999
	_, status, _ = mmoCropHoverText(g.preview.s, p)
	if strings.Contains(status, "Đã chín") {
		t.Fatal("premature maturity")
	}
	p.Growth = 1
	_, status, _ = mmoCropHoverText(g.preview.s, p)
	if !strings.Contains(status, "Đã chín") {
		t.Fatal(status)
	}
	if b := g.mmoCropHoverBounds(q, f, 260, cam); b.w == 0 || b.y < mmoFarmHUDHeight || b.y+b.h > 626 || cropOverlap(b, box{cam.px - cam.x - 18, cam.py - cam.y - 45, 36, 48}) > 0 || cropOverlap(b, g.preview.cropInkBox(q, f, cam.x, cam.y)) > 0 {
		t.Fatal(b)
	}
	for _, c := range [][2]int{{576, 85}, {576, 626}, {-1, 300}, {1280, 300}, {600, 316}, {820, 580}} {
		if _, _, ok := g.mmoCropHoverPlot(cam, c[0], c[1]); ok {
			t.Fatal("wrong target", c)
		}
	}
	// Negative camera origin must floor, not truncate to tile zero.
	if _, _, ok := g.mmoCropHoverPlot(riverCamera{x: -10, y: -100}, 5, 90); ok {
		t.Fatal("negative world located")
	}
	for _, block := range []*bool{&g.inputFocusBlocked, &g.recovery.active, &g.helpUI.open, &g.systemMenu.open, &g.systemMenu.neutral, &g.shipping.open, &g.journal.ui.open, &g.building.open, &g.productive.open, &g.fishing.open} {
		*block = true
		if _, _, ok := g.mmoCropHoverPlot(cam, 576, 316); ok {
			t.Fatal("leaked hover under modal")
		}
		*block = false
	}
	g.loaded.Profile.FarmID = "other"
	if _, _, ok := g.mmoCropHoverPlot(cam, 576, 316); ok {
		t.Fatal("foreign owner")
	}
	g.loaded.Profile.FarmID = g.auth.FarmID
	g.observedFloor = map[mmoCommandOwner]int64{g.commandOwner(): 2}
	if _, _, ok := g.mmoCropHoverPlot(cam, 576, 316); ok {
		t.Fatal("older snapshot")
	}
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(before, after) {
		t.Fatal("hover mutated snapshot")
	}
}

func mmoArmWaterQA(t *testing.T, g *mmoShell, m *cadenceDesktopMock, anchor r.Cell) {
	t.Helper()
	g.commands.kind = protocol.CommandWater
	pos := anchor.Add(1, 0).Center()
	g.movement.hasPose = true
	g.movement.pose = client.FarmPose{Revision: g.loaded.Farm.Revision, Generation: m.lease.Generation, X: pos.X, Y: pos.Y}
	g.newFarmCommand(anchor)
	if g.pending == nil {
		t.Fatal("no arm", g.notice)
	}
	pollCommandQA(t, g)
	if g.cadenceTracker().Phase() != client.CadenceArmed || g.cadence.feel.water.id == "" {
		t.Fatal("no arm preview", g.notice)
	}
}

func TestMMOWaterPreviewExactACKDomainTargets(t *testing.T) {
	g, m := mmoHoverQA(t)
	anchor := r.At(59, 94)
	g.preview.s.Level = 4
	g.preview.s.Can = 1
	delete(g.preview.s.Fields, anchor.ID())
	for _, q := range []r.Cell{anchor.Add(0, 1), anchor.Add(0, -1), anchor.Add(-1, 0)} {
		g.preview.s.Fields[q.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Moist: 12}
	}
	before, _ := json.Marshal(g.preview.s)
	mmoArmWaterQA(t, g, m, anchor)
	v := &g.cadence.feel.water
	w := g.cadence.feel.pending
	projected := *g.preview.s
	projected.Player = w.actor
	for i, n := range []int{1, 3, 9, 15, 25} {
		level, got, ok := g.mmoWaterPreview(v.start.Add(time.Duration(i)*400*time.Millisecond), true)
		if !ok || level != i || len(got) != n || !reflect.DeepEqual(got, projected.Targets(r.Pour, anchor, w.dir, i)) {
			t.Fatal(i, level, got, ok)
		}
	}
	// Empty anchor preview is not falsely blocked; water stock and nearest
	// ready cell allocation are the same as domain logic.
	_, cells, _ := g.mmoWaterPreview(v.start.Add(400*time.Millisecond), true)
	ready, dry := 0, 0
	for _, c := range cells {
		if c.Status == r.Ready {
			ready++
		}
		if c.Status == r.DryCan {
			dry++
		}
	}
	if ready != 1 || dry != 1 {
		t.Fatal(cells)
	}
	timing := v.start.Add(time.Second)
	if n := testing.AllocsPerRun(100, func() { g.mmoWaterPreview(timing, true) }); n != 0 {
		t.Fatal("allocated during hold", n)
	}
	for _, block := range []*bool{&g.inputFocusBlocked, &g.recovery.active, &g.helpUI.open, &g.systemMenu.open, &g.systemMenu.neutral, &g.shipping.open} {
		*block = true
		if _, _, ok := g.mmoWaterPreview(timing, true); ok {
			t.Fatal("preview under modal")
		}
		*block = false
	}
	if _, _, ok := g.mmoWaterPreview(timing, false); ok {
		t.Fatal("preview after physical release")
	}
	if _, _, ok := g.mmoWaterPreview(v.expires, true); ok {
		t.Fatal("preview after expiry")
	}
	g.preview.aim = anchor.Add(3, 3)
	g.movement.pose.X++
	if _, _, ok := g.mmoWaterPreview(timing, true); ok {
		t.Fatal("different raw pose")
	}
	g.movement.pose.X--
	m.lease.Generation++
	if _, _, ok := g.mmoWaterPreview(timing, true); ok {
		t.Fatal("old connection")
	}
	m.lease.Generation--
	g.sessionEpoch++
	if _, _, ok := g.mmoWaterPreview(timing, true); ok {
		t.Fatal("old session")
	}
	g.sessionEpoch--
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(before, after) || len(m.tickets) != 1 {
		t.Fatal("preview mutated state or issued request")
	}
	g.advanceCadence(true, false)
	if _, _, ok := g.mmoWaterPreview(timing, true); ok {
		t.Fatal("preview lingered through release")
	}
	pollCommandQA(t, g)
	if g.cadence.feel.water.id != "" {
		t.Fatal("retained released preview")
	}
}

func TestMMOWaterPreviewReleaseBeforeACKNeverStarts(t *testing.T) {
	g, m := mmoHoverQA(t)
	q := r.At(59, 94)
	g.commands.kind = protocol.CommandWater
	pos := q.Add(1, 0).Center()
	g.movement.hasPose = true
	g.movement.pose = client.FarmPose{Revision: 1, Generation: m.lease.Generation, X: pos.X, Y: pos.Y}
	g.newFarmCommand(q)
	g.advanceCadence(true, false)
	pollCommandQA(t, g)
	if g.cadence.feel.water.id != "" || g.cadenceTracker().Phase() != client.CadenceScheduled {
		t.Fatal("late ACK previewed old gesture")
	}
}

// Dense field count deliberately exceeds the normal viewport by orders of
// magnitude. Only a bounded region around candidate positions is inspected.
func BenchmarkMMOCropHoverDensePlacement(b *testing.B) {
	s := r.New()
	s.Fields = map[int]r.Plot{}
	for row := 0; row < 100; row++ {
		for col := 0; col < 100; col++ {
			s.Fields[r.At(row, col).ID()] = r.Plot{Planted: true, Crop: r.CropApple, Growth: .85, Moist: 20}
		}
	}
	g := &mmoShell{
		mmoWorldView: mmoWorldView{preview: &riverGame{s: s}},
	}
	q := r.At(50, 50)
	f := s.Fields[q.ID()]
	cam := riverCamera{x: q.Col*32 - 640, y: q.Row*32 - 360, px: q.Col*32 - 32, py: q.Row * 32}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.mmoCropHoverBounds(q, f, 335, cam)
	}
}

func TestMMOHoverCameraMatchesBorrowedCamera(t *testing.T) {
	g, _ := mmoHoverQA(t)
	p := g.preview
	original := p.s
	before, _ := json.Marshal(original)
	for _, pos := range []world.Vec{{X: 0, Y: 0}, {X: float64(r.Cols * r.Tile), Y: 0}, {X: 0, Y: float64(r.Rows * r.Tile)}, {X: float64(r.Cols * r.Tile), Y: float64(r.Rows * r.Tile)}, {X: 1053.75, Y: 822.25}} {
		g.movement.lastVisual = pos
		for _, ready := range []bool{false, true} {
			for _, same := range []bool{false, true} {
				p.follow = riverFollow{ready: ready, last: pos, center: pos.Add(world.Vec{X: 13.25, Y: -7.75})}
				if !same {
					p.follow.last.X++
				}
				for _, enabled := range []bool{false, true} {
					g.movement.enabled = enabled
					g.movement.hasPose = enabled
					want, got := g.mmoCamera(), g.mmoHoverCamera()
					if got != want {
						t.Fatalf("pos %+v ready %v same %v enabled %v got %+v want %+v", pos, ready, same, enabled, got, want)
					}
				}
			}
		}
	}
	after, _ := json.Marshal(p.s)
	if p.s != original || !bytes.Equal(before, after) {
		t.Fatal("camera changed state")
	}
	g.movement.presentation = nil
	if n := testing.AllocsPerRun(100, func() { g.mmoHoverCamera() }); n != 0 || g.movement.presentation != nil {
		t.Fatal("borrowed state or allocated", n)
	}
}

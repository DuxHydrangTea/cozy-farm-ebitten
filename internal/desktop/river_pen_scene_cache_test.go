package desktop

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestPenSceneSnapshotCache(t *testing.T) {
	s, i, gap := customRenderPenFixture(t, r.Barn)
	next, _, _ := customRenderPenFixture(t, r.Barn)
	g := &riverGame{s: s}
	statuses, plans, joins := g.penSceneGeometry()
	if statuses[i].Ref != (r.PenRef{}) || !g.penPathCache.sceneReady || len(plans) == 0 {
		t.Fatal("scene cache must hold visual values only")
	}
	ident := reflect.ValueOf(plans).UnsafePointer()
	// Same validated geometry, different economics/clock/animal inventory.
	next.Coins += 99
	next.Minutes += 5
	next.Objects[i].Herd[0].Goods++
	before, _ := json.Marshal(next)
	g.rebindPenSceneSnapshot(next, true)
	g.s = next
	gotStatus, gotPlans, gotJoins := g.penSceneGeometry()
	if reflect.ValueOf(gotPlans).UnsafePointer() != ident || g.penPathCache.owner != next || g.penPathCache.revision != next.PenVisualRevision() {
		t.Fatal("same layout didn't retain cache across owners")
	}
	oracle := &riverGame{s: next}
	wantStatus, wantPlans, wantJoins := oracle.penSceneGeometry()
	if !reflect.DeepEqual(gotStatus, wantStatus) || !reflect.DeepEqual(gotPlans, wantPlans) || !reflect.DeepEqual(gotJoins, wantJoins) || !reflect.DeepEqual(joins, gotJoins) {
		t.Fatal("reused scene differs from cold geometry")
	}
	after, _ := json.Marshal(next)
	if string(before) != string(after) {
		t.Fatal("render cache changed durable state")
	}
	// A different account cannot borrow the same visual cache.
	g.rebindPenSceneSnapshot(next, false)
	if g.penPathCache.plans != nil {
		t.Fatal("foreign/hidden snapshot retained cache")
	}
	g.penSceneGeometry()
	// New owner with geometry changed and an unrelated revision must not
	// inherit the old maps. A later Draw computes only from the new state.
	changedOwner, _, changedGap := customRenderPenFixture(t, r.Barn)
	if !changedOwner.Remove(changedOwner.Index(changedGap)) {
		t.Fatal("new snapshot fence removal")
	}
	changedOwner.PreparePenLayouts()
	g.rebindPenSceneSnapshot(changedOwner, true)
	if g.penPathCache.plans != nil {
		t.Fatal("stale geometry transferred")
	}
	g.penSceneGeometry()
	// Same pointer with an actual structural mutation also invalidates.
	if !next.Remove(next.Index(gap)) {
		t.Fatal("remove actual fence")
	}
	next.PreparePenLayouts()
	_, changed, _ := g.penSceneGeometry()
	if reflect.DeepEqual(changed, plans) {
		t.Fatal("fence removal didn't rebuild geometry")
	}
}

func TestPenSceneGeometryComparison(t *testing.T) {
	a, i, _ := customRenderPenFixture(t, r.Coop)
	clone := func() *r.State {
		b := *a
		b.Objects = slices.Clone(a.Objects)
		for k, o := range b.Objects {
			if o.Pen != nil {
				p := *o.Pen
				b.Objects[k].Pen = &p
			}
		}
		b.Fields = maps.Clone(a.Fields)
		b.ResourceNodeDeltas = slices.Clone(a.ResourceNodeDeltas)
		return &b
	}
	// Preserve active rock damage (same footprint), reject depletion.
	for n := range a.SurfaceResources {
		if n.Remaining > 1 && !slices.ContainsFunc(a.ResourceNodeDeltas, func(d r.ResourceNodeState) bool { return d.ID == n.ID }) {
			damaged := clone()
			damaged.ResourceNodeDeltas = append(damaged.ResourceNodeDeltas, r.ResourceNodeState{ID: n.ID, Remaining: n.Remaining - 1})
			if !samePenSceneGeometry(a, damaged) {
				t.Fatal("damage without geometry change rejected")
			}
			gone := clone()
			gone.ResourceNodeDeltas = append(gone.ResourceNodeDeltas, r.ResourceNodeState{ID: n.ID, Remaining: 0, RespawnDay: 1})
			if samePenSceneGeometry(a, gone) {
				t.Fatal("depleted surface geometry accepted")
			}
			break
		}
	}
	if !samePenSceneGeometry(a, clone()) {
		t.Fatal("exact clone rejected")
	}
	for _, tc := range []struct {
		name string
		edit func(*r.State)
	}{
		{"field occupancy", func(b *r.State) { b.Fields[r.At(60, 90).ID()] = r.Plot{Bare: true} }},
		{"object kind", func(b *r.State) { b.Objects[1].Kind = r.Lamp }},
		{"subtile offset", func(b *r.State) { b.Objects[1].SubCol++ }},
		{"tree type", func(b *r.State) { b.Objects[1].TypeID = "other" }},
		{"pen level", func(b *r.State) { b.Objects[i].Pen.Level-- }},
		{"pen ID", func(b *r.State) { b.Objects[i].Pen.ID++ }},
		{"object index", func(b *r.State) { b.Objects[0], b.Objects[1] = b.Objects[1], b.Objects[0] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := clone()
			tc.edit(b)
			if samePenSceneGeometry(a, b) {
				t.Fatal("geometry mismatch accepted")
			}
		})
	}
}

func TestRiverFarmTypedObjectStableOrder(t *testing.T) {
	crop := riverFarmCropLayer{cell: r.At(1, 2)}
	var got []int
	layers := []riverFarmDepthLayer{
		{foot: crop.foot(), object: 2, alpha: .45},
		{foot: 0, draw: func() { got = append(got, 8) }},
		{foot: crop.foot(), draw: func() { got = append(got, 9) }},
		{foot: crop.foot(), object: 1, alpha: 1},
	}
	drawRiverFarmDepthObjects([]riverFarmCropLayer{crop}, layers, func(c riverFarmCropLayer) { got = append(got, 7) }, func(i int, a float32) {
		if i == 1 && a != .45 || i == 0 && a != 1 {
			t.Fatal("alpha changed")
		}
		got = append(got, i)
	})
	if !slices.Equal(got, []int{8, 7, 1, 9, 0}) {
		t.Fatal(got)
	}
}

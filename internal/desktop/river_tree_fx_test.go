package desktop

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func treeFXTestSnapshot(o r.Object, id uint64, key string) riverTreeFXSnapshot {
	v := o.Anchor()
	return riverTreeFXSnapshotFor(o, id, key, o.LeafSprite(), int(v.X)-18, int(v.Y)-55, int(v.Y), 0, 50)
}

func treeFXTestPlantedPair() (riverTreeFXSnapshot, riverTreeFXSnapshot) {
	o := r.Object{Kind: r.Spruce, Foot: r.At(56, 88), TypeID: "tree.spruce", SubRow: 2, SubCol: 1}
	b := treeFXTestSnapshot(o, 71, "forestry.spruce.mature")
	o.ChopDamage++
	a := treeFXTestSnapshot(o, 71, b.art)
	return b, a
}

func treeFXTestParticles(hit riverTreeFXHit) []riverTreeFXParticle {
	var out []riverTreeFXParticle
	riverTreeFXParticles(hit, func(p riverTreeFXParticle) { out = append(out, p) })
	return out
}

func treeFXTestWorldBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRiverTreeFXRealNaturalAxeAndLegacyFinal(t *testing.T) {
	s := r.New()
	var at r.Cell
	found := false
	for _, o := range s.Objects {
		if o.TypeID == "tree.oak" && s.Fits(o.Door().Center()) {
			at = o.Foot
			found = true
			break
		}
	}
	if !found {
		t.Fatal("missing natural oak with a dry reachable approach")
	}
	s.Player = at.Add(1, 0).Center()
	dir := r.At(-1, 0)
	impact := func(f *riverTreeFX) *riverTreeFXSnapshot {
		t.Helper()
		before := treeFXTestSnapshot(s.Objects[s.Index(at)], 0, "oak")
		n := s.Use(r.Clear, at, dir, 0)
		var after *riverTreeFXSnapshot
		if i := s.Index(at); i >= 0 {
			a := treeFXTestSnapshot(s.Objects[i], 0, "oak")
			after = &a
		}
		if n != 1 || !f.impact(s, before, after, n, false, false) {
			t.Fatal("real axe impact not witnessed", n, before, after)
		}
		return after
	}
	var f riverTreeFX
	after := impact(&f)
	if after == nil || after.damage != 1 || len(s.WoodDrops) != 0 || f.n != 1 || f.tip(s, *after, false, false) != 2 {
		t.Fatal("first partial hit must recoil once without dropped wood")
	}
	p := treeFXTestParticles(f.hits[0])
	if len(p) != 1 || p[0].key != "leaf.oak" {
		t.Fatal("natural partial adds exactly one oak leaf, not spare chips", p)
	}
	// A full normal swing cooldown ages away the leaf before the next strike.
	for range 24 {
		f.advance(s)
	}
	after = impact(&f)
	if after == nil || after.damage != 2 || len(s.WoodDrops) != 0 || f.n != 1 {
		t.Fatal("second partial hit should not pay wood")
	}
	for range 24 {
		f.advance(s)
	}
	after = impact(&f)
	if after != nil || len(s.WoodDrops) != 2 || f.n != 0 {
		t.Fatal("natural final preserves one domain payout and original FX layer only")
	}
}

func TestRiverTreeFXValidatesStableTargetAndArmsOnlyConfirmedHit(t *testing.T) {
	s, other := r.New(), r.New()
	before, after := treeFXTestPlantedPair()
	var f riverTreeFX
	swapped := after
	swapped.ref.plantedID++
	moved := after
	moved.ref.foot = after.ref.foot.Add(0, 1)
	noDamage := after
	noDamage.damage = before.damage
	newStage := after
	newStage.art = "forestry.spruce.small"
	for _, a := range []*riverTreeFXSnapshot{&swapped, &moved, &noDamage} {
		if f.impact(s, before, a, 1, false, false) || f.n != 0 {
			t.Fatal("use of a different tree or unchanged damage created false feedback", a)
		}
	}
	if f.impact(s, before, nil, 0, false, false) || f.impact(nil, before, &after, 1, false, false) ||
		f.impact(s, riverTreeFXSnapshot{}, &after, 1, false, false) || f.n != 0 {
		t.Fatal("whiff or invalid snapshot created feedback")
	}
	prior := treeFXTestWorldBytes(t, s)
	if !f.impact(s, before, &after, 1, true, false) ||
		f.tip(s, after, false, false) != -2 ||
		f.tip(other, after, false, false) != 0 ||
		f.tip(s, newStage, false, false) != 0 {
		t.Fatal("bad ownership, direction or visual-stage binding")
	}
	if f.tip(s, after, true, false) != 0 || f.tip(s, after, false, true) != 0 {
		t.Fatal("recoil leaked into Reduced Motion or full-map export")
	}
	if f.hits[0].age != 0 || !bytes.Equal(prior, treeFXTestWorldBytes(t, s)) {
		t.Fatal("queries advanced clock or mutated saved world")
	}
	f.advance(other)
	if f.n != 0 || f.owner != nil {
		t.Fatal("changing worlds must discard an old impact")
	}
}

func TestRiverTreeFXAgesOnTicksAndSettlesWithoutReplay(t *testing.T) {
	s := r.New()
	before, after := treeFXTestPlantedPair()
	var f riverTreeFX
	if !f.impact(s, before, &after, 1, false, false) {
		t.Fatal("valid planted hit was dropped")
	}
	want := []int{2, 3, 2, 1, -1, -2, -2, -1, 1, 1, 0, 0, 0}
	for age, dx := range want {
		for range 3 {
			if got := f.tip(s, after, false, false); got != dx || f.hits[0].age != age {
				t.Fatalf("unstable same-tick projection at age %d: got %d wanted %d", age, got, dx)
			}
		}
		f.advance(s)
	}
	for i := len(want); i < riverTreeFXSurvivorTicks; i++ {
		f.advance(s)
	}
	if f.n != 0 || f.tip(s, after, false, false) != 0 {
		t.Fatal("expired impulse survived")
	}
	f.impact(s, before, &after, 1, false, false)
	if !f.impact(s, before, &after, 1, false, true) || f.n != 0 {
		t.Fatal("reduced impact should settle and accept without a pending transient")
	}
	if f.tip(s, after, false, false) != 0 {
		t.Fatal("switching back to normal could replay a reduced hit")
	}
}

func TestRiverTreeFXPlantedFinalFreezesStageAndRetainsParticleMix(t *testing.T) {
	s := r.New()
	o := r.Object{Kind: r.Birch, Foot: r.At(56, 90), TypeID: "tree.birch", SubRow: 1, SubCol: 2}
	before := riverTreeFXSnapshotFor(o, 72, "forestry.birch.small", "", 1435, 901, 909, 0, 7)
	var f riverTreeFX
	if !f.impact(s, before, nil, 1, false, false) || f.n != 1 || !f.hits[0].fallen {
		t.Fatal("last hit did not capture a frozen leaf and sprite plan")
	}
	o.Foot = o.Foot.Add(15, 15)
	before.art = "birch"
	hit := f.hits[0]
	want := 4
	p := treeFXTestParticles(hit)
	if len(p) != 8 || hit.before.art != "forestry.birch.small" || hit.before.x != 1435 ||
		hit.before.rootX != int(r.At(56, 90).Center().X)+8 || f.tip(s, hit.before, false, false) != 0 {
		t.Fatal("final hit did not preserve its old stage and anchor", hit)
	}
	for i, x := range p {
		key := "splinter"
		if i >= want {
			key = "leaf.birch"
			if x.y < float64(hit.before.y) {
				t.Fatal("a small-tree leaf launched above the actual crown", x)
			}
		}
		if x.key != key || x.alpha <= 0 {
			t.Fatalf("particle %d: expected %s, got %+v", i, key, x)
		}
	}
	if !reflect.DeepEqual(p, treeFXTestParticles(hit)) {
		t.Fatal("same tick particles were not deterministic")
	}
	for i := 0; i < riverTreeFXFallenTicks-1; i++ {
		f.advance(s)
	}
	if f.n != 1 {
		t.Fatal("terminal leaves retired early")
	}
	f.advance(s)
	if f.n != 0 {
		t.Fatal("terminal leaves leaked past their lifespan")
	}
}

func TestRiverTreeFXQueueExportAndDuplicateCaptureIsolation(t *testing.T) {
	s := r.New()
	b, a := treeFXTestPlantedPair()
	var f riverTreeFX
	oakOther := fieldEffect{tool: r.Clear, kind: r.Oak, cell: b.ref.foot.Add(0, 1)}
	owned := fieldEffect{tool: r.Clear, kind: r.Spruce, cell: b.ref.foot}
	soil := fieldEffect{tool: r.Hoe, kind: r.Count, cell: b.ref.foot}
	in := []fieldEffect{owned, oakOther, owned, soil}
	got := riverTreeFXDropCaptured(in, 1, b)
	if !reflect.DeepEqual(got, []fieldEffect{owned, oakOther, soil}) {
		t.Fatal("drop must affect only the appended planted hit", got)
	}
	b.ref.plantedID = 0
	if now := riverTreeFXDropCaptured(got, 0, b); !reflect.DeepEqual(now, got) {
		t.Fatal("natural hit's old fieldEffect must remain")
	}
	b, a = treeFXTestPlantedPair()
	f.impact(s, b, &a, 1, false, false)
	dst := e.NewImage(640, 360)
	defer dst.Deallocate()
	var layers []int
	add := func(depth int, _ func()) { layers = append(layers, depth) }
	ox, oy := b.rootX-320, b.rootY-180
	f.queue(s, dst, nil, ox, oy, true, false, add)
	f.queue(s, dst, nil, ox, oy, false, true, add)
	f.queue(r.New(), dst, nil, ox, oy, false, false, add)
	if len(layers) != 0 {
		t.Fatal("queued cosmetics during opaque export/reduced or in another farm", layers)
	}
	f.queue(s, dst, nil, ox, oy, false, false, add)
	if !reflect.DeepEqual(layers, []int{b.depth + r.Tile/2}) {
		t.Fatal("surviving-hit burst was not in the original world queue", layers)
	}
	if f.hits[0].age != 0 {
		t.Fatal("draw queue aged the impact")
	}
}

func TestRiverTreeFXRejectsDuplicateHitWithoutResettingAge(t *testing.T) {
	s := r.New()
	b, a := treeFXTestPlantedPair()
	var f riverTreeFX
	if !f.impact(s, b, &a, 1, false, false) {
		t.Fatal("missing first hit")
	}
	f.advance(s)
	if f.impact(s, b, &a, 1, false, false) || f.n != 1 || f.hits[0].age != 1 || f.tip(s, a, false, false) != 3 {
		t.Fatal("same impact restarted the shake or duplicated its burst")
	}
	deeper := a
	deeper.damage++
	if !f.impact(s, a, &deeper, 1, false, false) || f.n != 2 || f.tip(s, deeper, false, false) != 2 {
		t.Fatal("a new confirmed strike on the same tree was lost")
	}
	if !f.impact(s, deeper, nil, 1, false, false) || f.n != 3 ||
		f.impact(s, deeper, nil, 1, false, false) || f.n != 3 {
		t.Fatal("one final result needs exactly one burst")
	}
}

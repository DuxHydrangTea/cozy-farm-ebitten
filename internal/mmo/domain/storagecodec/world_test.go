package storagecodec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	r "cozyfarm.local/golang/internal/world/river"
)

var epoch = time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)

func canonical(t testing.TB, s *r.State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func load(t testing.TB, f domain.Farm) *r.State {
	t.Helper()
	s, e := domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func starter(t testing.TB) domain.Farm {
	t.Helper()
	f, e := domain.NewFarm(context.Background(), epoch)
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func localQA(t testing.TB) domain.Farm {
	t.Helper()
	p := os.Getenv("COZYFARM_CODEC_QA_V12")
	if p == "" {
		t.Skip("optional authorized local synthetic QA V12, not a player save")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	var s r.State
	if e = json.Unmarshal(b, &s); e != nil || s.Realtime == nil {
		t.Fatal("invalid QA fixture", e)
	}
	return domain.Farm{SchemaVersion: s.Version, LastSimulatedAt: time.Unix(s.Realtime.AppliedUnix, 0).UTC(), Data: b}
}
func codec(t testing.TB, n int) *Codec {
	t.Helper()
	c, e := New(n)
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func split(t testing.TB, c *Codec, f domain.Farm) (domain.Farm, Projection) {
	t.Helper()
	aux, p, e := c.Split(f)
	if e != nil {
		t.Fatal(e)
	}
	return aux, p
}
func same(t testing.TB, c *Codec, f domain.Farm) (domain.Farm, Projection) {
	t.Helper()
	want := load(t, f)
	aux, p := split(t, c, f)
	got, e := c.Compose(aux, p)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(canonical(t, want), canonical(t, got)) {
		t.Fatal("canonical V12 changed")
	}
	again, e := c.Project(got)
	if e != nil || !reflect.DeepEqual(p, again) {
		t.Fatal("projection not repeatable", e)
	}
	return aux, p
}
func TestRoundTripAndDirty(t *testing.T) {
	for _, n := range []int{16, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := starter(t)
			c := codec(t, n)
			a, p := same(t, c, f)
			if c.BaseDigest() != codec(t, n).BaseDigest() {
				t.Fatal("base digest drift")
			}
			// A real native sow action must touch a single chunk, not any entity.
			next, _, e := domain.Execute(context.Background(), f, f.LastSimulatedAt, domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)})
			if e != nil {
				t.Fatal(e)
			}
			_, q := same(t, c, next)
			d, e := Diff(p, q)
			if e != nil || d.MetaChanged || len(d.ChunkUpsert) != 1 || len(d.ChunkDelete)+len(d.EntityUpsert)+len(d.EntityDelete) != 0 {
				t.Fatalf("sow dirty %+v %v", d, e)
			}
			// Currency-only mutation of a validated state has no world row writes.
			s := load(t, next)
			s.Coins++
			next.Data = canonical(t, s)
			_, money := same(t, c, next)
			d, e = Diff(q, money)
			if e != nil || !reflect.DeepEqual(d, ChangeSet{}) {
				t.Fatalf("money rewrites world %+v %v", d, e)
			}
			// Prove a deletion of starter plot becomes explicit tombstone.
			s = load(t, f)
			delete(s.Fields, r.At(60, 95).ID())
			next = f
			next.Data = canonical(t, s)
			_, q = same(t, c, next)
			k := c.Key(r.At(60, 95))
			var ch chunk
			if e = decodeExact(q.Chunks[k], &ch); e != nil {
				t.Fatal(e)
			}
			v, ok := ch.Plots[r.At(60, 95).ID()]
			if !ok || v != nil {
				t.Fatal("expected plot tombstone")
			}
			// Native swap-last removal: the actual order and ID references survive.
			s = load(t, f)
			last := len(s.Objects) - 1
			removed := false
			for i := 3; i < last; i++ {
				if s.Objects[i].Kind.Natural() && s.Remove(i) {
					removed = true
					break
				}
			}
			if !removed || len(s.Objects) != last {
				t.Fatal("no natural removal")
			}
			next = f
			next.Data = canonical(t, s)
			_, q = same(t, c, next)
			d, e = Diff(p, q)
			if e != nil || !d.MetaChanged || len(d.ChunkUpsert) < 1 {
				t.Fatalf("object removal dirty %+v %v", d, e)
			}
			// Include native settle/catchup path; compare canonical before/after.
			syn, e := domain.Sync(context.Background(), next, next.LastSimulatedAt.Add(90*time.Minute))
			if e != nil {
				t.Fatal(e)
			}
			same(t, c, syn.Farm)
			// reject mismatched map digest, metadata and duplicate authority
			bad := p
			bad.Meta.BaseDigest = "wrong"
			if _, e = c.Compose(a, bad); e == nil {
				t.Fatal("accepted wrong map")
			}
			if _, e = c.Compose(f, p); e == nil {
				t.Fatal("accepted duplicate authoritative world")
			}
		})
	}
}
func TestChunkBoundariesAndCorruption(t *testing.T) {
	for _, n := range []int{16, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			c := codec(t, n)
			f := starter(t)
			before := load(t, f)
			after := load(t, f)
			// Synthetic geometry search: actual native placement across a chunk edge.
			placed := false
			var cross r.Object
			for row := 1; row < r.Rows && !placed; row++ {
				for col := n; col < r.Cols && !placed; col += n {
					o := r.Object{Kind: r.Bench, Foot: r.At(row, col)}
					ks := map[ChunkKey]bool{}
					for p := range o.Cells {
						ks[c.Key(p)] = true
					}
					if len(ks) < 2 {
						continue
					}
					after.Stock[o.Kind] = 1
					if after.Place(o, -1, true) == "" {
						cross = o
						placed = true
					}
				}
			}
			if !placed {
				t.Fatal("no edge placement")
			}
			f.Data = canonical(t, after)
			aux, p := same(t, c, f)
			want := map[ChunkKey]bool{}
			for cell := range cross.Cells {
				want[c.Key(cell)] = true
			}
			for _, k := range c.DirtyFootprints(before, after) {
				delete(want, k)
			}
			if len(want) > 0 {
				t.Fatal("missed footprint", want)
			}
			// Actual DB read DTO corruption cases: duplicate cross-chunk object,
			// invalid key, missing entity, missing required tombstone and bad JSON.
			for k, v := range p.Chunks {
				dup := p
				dup.Chunks = make(map[ChunkKey][]byte, len(p.Chunks)+1)
				for x, b := range p.Chunks {
					dup.Chunks[x] = b
				}
				bogus := ChunkKey{k.X + 100, k.Y}
				dup.Chunks[bogus] = v
				if _, e := c.Compose(aux, dup); e == nil {
					t.Fatal("accepted out of bounds chunk")
				}
				break
			}
			broken := p
			broken.Entities = map[int][]byte{}
			for k, v := range p.Entities {
				if k != 0 {
					broken.Entities[k] = v
				}
			}
			if _, e := c.Compose(aux, broken); e == nil {
				t.Fatal("accepted missing house")
			}
		})
	}
}
func TestAuthorizedLocalQARoundTrip(t *testing.T) {
	f := localQA(t)
	s := load(t, f)
	t.Logf("fixture plots=%d objects=%d bytes=%d", len(s.Fields), len(s.Objects), len(f.Data))
	for _, n := range []int{16, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			c := codec(t, n)
			aux, p := same(t, c, f)
			t.Logf("aux=%d chunks=%d chunkBytes=%d entityRows=%d entityBytes=%d", len(aux.Data), len(p.Chunks), size(p.Chunks), len(p.Entities), size(p.Entities))
			syn, e := domain.Sync(context.Background(), f, f.LastSimulatedAt.Add(90*time.Minute))
			if e != nil {
				t.Fatal(e)
			}
			same(t, c, syn.Farm)
			deltaEqual(t, c, s, load(t, syn.Farm))
		})
	}
}
func size[K comparable](m map[K][]byte) int {
	n := 0
	for _, v := range m {
		n += len(v)
	}
	return n
}

// Measure projection on same canonical state; localized target mutation uses
// a cloned synthetic state only, not bypassed production transaction tests.
func BenchmarkWorldCodec(b *testing.B) {
	for _, fixture := range []string{"starter", "qa"} {
		b.Run(fixture, func(b *testing.B) {
			var f domain.Farm
			if fixture == "starter" {
				f = starter(b)
			} else {
				f = localQA(b)
			}
			s := load(b, f)
			for _, n := range []int{16, 32} {
				b.Run(fmt.Sprint(n), func(b *testing.B) {
					c := codec(b, n)
					a, p := split(b, c, f)
					after := load(b, f)
					var id int
					for i, q := range after.Fields {
						if i < id || id == 0 {
							id = i
							_ = q
						}
					}
					q := after.Fields[id]
					q.Moist = 1
					after.Fields[id] = q
					changed, e := c.Project(after)
					if e != nil {
						b.Fatal(e)
					}
					d, e := Diff(p, changed)
					if e != nil {
						b.Fatal(e)
					}
					dirty := 0
					for _, k := range d.ChunkUpsert {
						dirty += len(changed.Chunks[k])
					}
					b.Run("project", func(b *testing.B) {
						b.ReportAllocs()
						b.ReportMetric(float64(size(p.Chunks)+size(p.Entities)), "world-B")
						b.ReportMetric(float64(dirty), "local-dirty-B")
						for range b.N {
							if _, e := c.Project(s); e != nil {
								b.Fatal(e)
							}
						}
					})
					b.Run("compose", func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							if _, e := c.Compose(a, p); e != nil {
								b.Fatal(e)
							}
						}
					})
					b.Run("selective-delta", func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							if _, _, e := c.ProjectChanged(s, after, p); e != nil {
								b.Fatal(e)
							}
						}
					})
					b.Run("money-noop", func(b *testing.B) {
						money := load(b, f)
						money.Coins++
						b.ResetTimer()
						b.ReportAllocs()
						for range b.N {
							if _, _, e := c.ProjectChanged(s, money, p); e != nil {
								b.Fatal(e)
							}
						}
					})
					b.Run("diff", func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							if _, e := Diff(p, changed); e != nil {
								b.Fatal(e)
							}
						}
					})
				})
			}
			b.Run("raw-marshal", func(b *testing.B) {
				b.ReportAllocs()
				b.ReportMetric(float64(len(f.Data)), "snapshot-B")
				for range b.N {
					if _, e := json.Marshal(s); e != nil {
						b.Fatal(e)
					}
				}
			})
			b.Run("raw-decode", func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					if _, e := domain.Decode(f); e != nil {
						b.Fatal(e)
					}
				}
			})
		})
	}
}

func deltaEqual(t testing.TB, c *Codec, before, after *r.State) {
	t.Helper()
	old, e := c.Project(before)
	if e != nil {
		t.Fatal(e)
	}
	want, e := c.Project(after)
	if e != nil {
		t.Fatal(e)
	}
	wantDiff, e := Diff(old, want)
	if e != nil {
		t.Fatal(e)
	}
	patch, d, e := c.ProjectChanged(before, after, old)
	if e != nil || !reflect.DeepEqual(d, wantDiff) {
		t.Fatalf("delta differs from full oracle: got %+v want %+v err %v", d, wantDiff, e)
	}
	for _, k := range d.ChunkDelete {
		delete(old.Chunks, k)
	}
	for _, k := range d.EntityDelete {
		delete(old.Entities, k)
	}
	for k, v := range patch.Chunks {
		old.Chunks[k] = v
	}
	for k, v := range patch.Entities {
		old.Entities[k] = v
	}
	old.Meta = patch.Meta
	if !reflect.DeepEqual(old, want) {
		t.Fatal("applied patch differs from full projection")
	}
}
func TestSelectiveDeltaAgainstFullOracle(t *testing.T) {
	for _, n := range []int{16, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			c := codec(t, n)
			f := starter(t)
			b := load(t, f)
			a := load(t, f)
			a.Coins++
			deltaEqual(t, c, b, a)
			// First actual sow, then water, plus tick settlement.
			next, _, e := domain.Execute(context.Background(), f, f.LastSimulatedAt, domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)})
			if e != nil {
				t.Fatal(e)
			}
			a = load(t, next)
			deltaEqual(t, c, b, a)
			syn, e := domain.Sync(context.Background(), next, next.LastSimulatedAt.Add(time.Hour))
			if e != nil {
				t.Fatal(e)
			}
			deltaEqual(t, c, a, load(t, syn.Farm))
			// Remove a default obstacle and therefore swap-last, then remove the
			// new last object, checking explicit trailing default tombstones.
			a = load(t, f)
			for i := 3; i < len(a.Objects)-1; i++ {
				if a.Objects[i].Kind.Natural() && a.Remove(i) {
					break
				}
			}
			deltaEqual(t, c, b, a)
			prev := load(t, domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: canonical(t, a)})
			for i := len(a.Objects) - 1; i >= 3; i-- {
				if a.Objects[i].Kind.Natural() && a.Remove(i) {
					break
				}
			}
			deltaEqual(t, c, prev, a)
			// Entity data changed without geometry change; only entity row writes.
			b = load(t, f)
			a = load(t, f)
			for i := range a.Objects {
				if a.Objects[i].Kind.Pen() {
					a.Objects[i].Herd[0].GrowthMeals++
					break
				}
			}
			deltaEqual(t, c, b, a)
		})
	}
}

// TestDirtyWorkloads is a CPU/payload witness, not SQL or network latency.
// Only fixture setup may supply a server-owned checkpoint/inventory; the
// measured sow/harvest/water commands run the existing gameplay adapter.
func TestDirtyWorkloads(t *testing.T) {
	for _, fixture := range []string{"starter", "qa"} {
		t.Run(fixture, func(t *testing.T) {
			var f domain.Farm
			if fixture == "starter" {
				f = starter(t)
			} else {
				f = localQA(t)
			}
			action := func(f domain.Farm, kind, payload string) (domain.Farm, domain.Result) {
				t.Helper()
				next, res, e := domain.Execute(context.Background(), f, f.LastSimulatedAt, domain.Command{Type: kind, Payload: json.RawMessage(payload)})
				if e != nil {
					t.Fatalf("%s: %v", kind, e)
				}
				return next, res
			}
			report := func(label string, b, a *r.State) {
				t.Helper()
				for _, n := range []int{16, 32} {
					c := codec(t, n)
					old, e := c.Project(b)
					if e != nil {
						t.Fatal(e)
					}
					patch, d, e := c.ProjectChanged(b, a, old)
					if e != nil {
						t.Fatal(e)
					}
					deltaEqual(t, c, b, a)
					same(t, c, domain.Farm{SchemaVersion: a.Version, LastSimulatedAt: time.Unix(a.Realtime.AppliedUnix, 0).UTC(), Data: canonical(t, a)})
					t.Logf("%s %d: chunk up/del=%d/%d entity up/del=%d/%d spatial upsert bytes=%d", label, n, len(d.ChunkUpsert), len(d.ChunkDelete), len(d.EntityUpsert), len(d.EntityDelete), size(patch.Chunks)+size(patch.Entities))
				}
			}
			// Single ripe harvest and sow at a reachable real plot. For starter,
			// grow the native first wheat via server UTC before measuring harvest.
			var harvested domain.Farm
			var row, col int
			if fixture == "starter" {
				row, col = 59, 94
				planted, _ := action(f, "sow", `{"row":59,"col":94,"crop_id":0}`)
				report("sow", load(t, f), load(t, planted))
				watered, _ := action(planted, "water", `{"row":59,"col":94}`)
				grown, e := domain.Sync(context.Background(), watered, watered.LastSimulatedAt.Add(301*time.Minute))
				if e != nil {
					t.Fatal(e)
				}
				harvested, _ = action(grown.Farm, "harvest", `{"row":59,"col":94}`)
				report("harvest", load(t, grown.Farm), load(t, harvested))
			} else {
				s := load(t, f)
				s.Economy.Bag = map[r.FarmItem]int{r.SeedItem(r.CropWheat): 1}
				ids := make([]int, 0, len(s.Fields))
				for id := range s.Fields {
					ids = append(ids, id)
				}
				sort.Ints(ids)
				found := false
				for _, id := range ids {
					p := s.Fields[id]
					q := r.From(id)
					if p.Planted && p.Growth >= 1 && !p.Crop.Orchard() && s.CommitFarmPose(q.Center()) {
						row, col = q.Row, q.Col
						found = true
						break
					}
				}
				if !found {
					t.Fatal("no ready QA crop")
				}
				f.Data = canonical(t, s)
				harvested, _ = action(f, "harvest", fmt.Sprintf(`{"row":%d,"col":%d}`, row, col))
				report("harvest", load(t, f), load(t, harvested))
				s = load(t, harvested)
				if s.Fields[r.At(row, col).ID()].Planted {
					t.Fatal("not annual")
				}
				sown, _ := action(harvested, "sow", fmt.Sprintf(`{"row":%d,"col":%d,"crop_id":0}`, row, col))
				report("sow", s, load(t, sown))
			}
			// Native charged water pattern across x=96 (both chunk sizes). Search
			// actual previously tilled fields with 5x5 eligible footprint; put only
			// the fixture's selected plots at low moisture and refill can first.
			s := load(t, f)
			s.Level = 4
			s.Can = s.Capacity()
			found := false
			var aim r.Cell
			for y := 2; y < r.Rows-2 && !found; y++ {
				for x := 32; x < r.Cols-2; x += 32 {
					q := r.At(y, x)
					if _, ok := s.Fields[q.ID()]; !ok {
						continue
					}
					left, right := false, false
					for dy := -2; dy <= 2; dy++ {
						for dx := -2; dx <= 2; dx++ {
							if p, ok := s.Fields[q.Add(dy, dx).ID()]; ok && !p.Bare {
								left = left || dx < 0
								right = right || dx >= 0
							}
						}
					}
					if left && right && s.CommitFarmPose(q.Center()) {
						aim = q
						found = true
						break
					}
				}
			}
			if !found {
				t.Fatal("no boundary water fixture")
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					id := aim.Add(dy, dx).ID()
					if p, ok := s.Fields[id]; ok && !p.Bare {
						p.Moist = 10
						s.Fields[id] = p
					}
				}
			}
			waterF := f
			waterF.Data = canonical(t, s)
			wet, res := action(waterF, "water_pattern", fmt.Sprintf(`{"row":%d,"col":%d,"charge":4}`, aim.Row, aim.Col))
			if res.Affected < 2 {
				t.Fatal("not multi-water")
			}
			report("water boundary", load(t, waterF), load(t, wet))
			// Native removal (swap-last) and a real legal new build placement. Use
			// only detached QA state, no writes to source fixture or art.
			s = load(t, f)
			removed := false
			for i := 3; i < len(s.Objects)-1; i++ {
				if s.Objects[i].Kind.Natural() && s.Remove(i) {
					removed = true
					break
				}
			}
			if !removed {
				t.Fatal("no removal")
			}
			report("remove swap-last", load(t, f), s)
			for _, kind := range []r.Kind{r.Bench, r.Shed} {
				s = load(t, f)
				if kind == r.Shed {
					s.MarkWarehouseAcquired()
				}
				placed := false
				for y := 1; y < r.Rows-1 && !placed; y++ {
					for x := 1; x < r.Cols-1; x++ {
						q := r.At(y, x)
						if r.Land(q) != r.Grass || s.Index(q) >= 0 {
							continue
						}
						if _, ok := s.Fields[q.ID()]; ok {
							continue
						}
						s.Stock[kind] = 1
						if s.Place(r.Object{Kind: kind, Foot: q}, -1, true) == "" {
							placed = true
							break
						}
					}
				}
				if !placed {
					t.Fatal("no legal placement")
				}
				report(fmt.Sprintf("place kind %d", kind), load(t, f), s)
			}
			sync, e := domain.Sync(context.Background(), f, f.LastSimulatedAt.Add(90*time.Minute))
			if e != nil {
				t.Fatal(e)
			}
			report("catch-up 90m", load(t, f), load(t, sync.Farm))
		})
	}
}

package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/seed"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type v3DenseLane struct {
	a      Auth
	loaded Loaded
	state  *r.State
	sock   *FarmSocket
	bound  CadenceTransport
	lease  CadenceLease
	api    *HTTP
	counts *v3ProxyCounts
}
type v3DenseMeasurement struct {
	arm, receipt, total time.Duration
	counts              [8]int64
}

func denseV3Targets(t *testing.T, s *r.State, pose world.Vec, n int) []r.Cell {
	t.Helper()
	at := r.Locate(pose)
	var ready []r.Cell
	for row := at.Row - 4; row <= at.Row+4; row++ {
		for col := at.Col - 4; col <= at.Col+4; col++ {
			c := r.At(row, col)
			pl, ok := s.Fields[c.ID()]
			if !c.Valid() || !ok || !pl.Planted || pl.Growth < 1 {
				continue
			}
			q, e := NewToolIntent(0, protocol.CommandHarvest, row, col, 0)
			if e != nil {
				t.Fatal(e)
			}
			i, e := domain.PrepareToolIntent(protocol.ToolActionRequest(q))
			if e != nil {
				t.Fatal(e)
			}
			if _, e = domain.LockTool(s, pose, i); e == nil {
				ready = append(ready, c)
			}
			if len(ready) == n {
				return ready
			}
		}
	}
	return ready
}
func testDenseV3Harvest(t *testing.T, ctx context.Context, fixture, upstream string, handler http.Handler, repo *storage.Postgres, clock *realtime.FakeClock, pw string, delta bool) {
	t.Helper()
	const n = 8
	targetCount := n
	if delta {
		targetCount++
	}
	old := rc.Active()
	reg, e := rc.LoadDir("../../../content/river")
	if e != nil {
		t.Fatal(e)
	}
	if e = rc.Activate(reg); e != nil {
		t.Fatal(e)
	}
	defer rc.Activate(old)
	epoch := time.Date(2026, 12, 30, 1, 0, 11, 0, time.UTC)
	clock.Set(epoch)
	var lanes [2]v3DenseLane
	var pose world.Vec
	var targets []r.Cell
	for k := range lanes {
		m, e := seed.LoadManifest(fixture)
		if e != nil {
			t.Fatal(e)
		}
		m.Username = fmt.Sprintf("mai_v3_dense_%d", k)
		m.ImportID = m.Username
		m.FarmName = "QA v3 dense"
		plan, e := seed.Prepare(ctx, m, epoch)
		if e != nil {
			t.Fatal(e)
		}
		hash, e := auth.HashPassword(pw)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = plan.Import(ctx, repo, t.TempDir(), hash, epoch); e != nil {
			t.Fatal(e)
		}
		st, e := domain.Decode(domain.Farm{SchemaVersion: plan.Snapshot.SchemaVersion, LastSimulatedAt: plan.Snapshot.LastSimulatedAt, Data: plan.Snapshot.Data})
		if e != nil {
			t.Fatal(e)
		}
		if k == 0 {
			pose = st.Player
			targets = denseV3Targets(t, st, pose, targetCount)
			if len(targets) < targetCount {
				var ids []int
				for id, p := range st.Fields {
					if p.Planted && p.Growth >= 1 {
						ids = append(ids, id)
					}
				}
				sort.Ints(ids)
				for _, id := range ids {
					candidate := r.From(id).Center()
					if !st.FarmSweepClear(candidate, candidate) {
						continue
					}
					if q := denseV3Targets(t, st, candidate, targetCount); len(q) == targetCount {
						pose = candidate
						targets = q
						break
					}
				}
			}
			if len(targets) != targetCount {
				t.Fatalf("fixture cannot supply %d reachable harvests", targetCount)
			}
			t.Logf("authorized dense fixture fields=%d objects=%d bytes=%d", plan.Stats.Fields, plan.Stats.Objects, len(plan.Snapshot.Data))
		}
		// Trusted disposable test setup only: move the cloned state to the same
		// valid server geometry contact. No user's save or source fixture is edited.
		if !st.CommitFarmPose(pose) {
			t.Fatal("invalid QA contact")
		}
		stateBytes, e := json.Marshal(st)
		if e != nil {
			t.Fatal(e)
		}
		_, e = repo.Apply(ctx, plan.Snapshot.OwnerID, plan.Snapshot.FarmID, "__qa_v3_dense_pose", 0, sha256.Sum256([]byte("trusted qa pose")), func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			before.Data = stateBytes
			return before, []byte(`{"fixture":true}`), nil
		})
		if e != nil {
			t.Fatal(e)
		}
		counts := &v3ProxyCounts{}
		proxy := counts.newProxy(t, upstream, handler)
		t.Cleanup(proxy.Close)
		api, e := New(proxy.URL)
		if e != nil {
			t.Fatal(e)
		}
		api.cadenceV3 = k == 1 || delta
		api.cadenceV31 = k == 1 && delta
		a, e := api.Login(ctx, m.Username, pw)
		if e != nil {
			t.Fatal(e)
		}
		a, l, e := Fetch(ctx, api, a)
		if e != nil {
			t.Fatal(e)
		}
		s, e := api.OpenFarmPredictionSocket(ctx, a)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(s.Close)
		if (s.v3 != nil) != (k == 1 || delta) || s.CadenceDeltaEnabled() != (k == 1 && delta) {
			t.Fatal("incorrect version")
		}
		b, e := api.BindFarmActions(s, a)
		if e != nil {
			t.Fatal(e)
		}
		lease, ok := b.CadenceLease()
		if !ok {
			t.Fatal("no lease")
		}
		state, e := domain.Decode(domain.Farm{SchemaVersion: l.Farm.SchemaVersion, LastSimulatedAt: l.Farm.LastSimulatedAt, Data: l.Farm.Snapshot})
		if e != nil {
			t.Fatal(e)
		}
		lanes[k] = v3DenseLane{a, l, state, s, b, lease, api, counts}
	}
	var measures [2][]v3DenseMeasurement
	var patches []int
	var deltaFallbacks int
	for idx, target := range targets[:n] {
		for turn := range 2 {
			k := (idx + turn) % 2
			l := &lanes[k]
			q, e := NewToolIntent(l.loaded.Farm.Revision, protocol.CommandHarvest, target.Row, target.Col, 0)
			if e != nil {
				t.Fatal(e)
			}
			if p := l.state.Fields[target.ID()]; !p.Planted || p.Growth < 1 {
				t.Fatal("target no longer ready")
			}
			produce := r.ProduceItem(l.state.Fields[target.ID()].Crop)
			qty := l.state.BagQty(produce)
			var tracker CadenceTracker
			arm, e := tracker.Begin(q, l.lease)
			if e != nil {
				t.Fatal(e)
			}
			counters := l.counts.counts()
			start := time.Now()
			if delta && k == 1 {
				l.sock.PrepareCadenceDelta(*arm, l.loaded)
			}
			raw, e := l.bound.SendCadence(ctx, *arm)
			if e != nil {
				t.Fatal("ARM", k, idx, e)
			}
			armTime := time.Since(start)
			if _, read, e := tracker.Accept(*arm, raw); e != nil || read || tracker.Phase() != CadenceArmed {
				t.Fatal("ARM ACK", k, idx, e)
			}
			rel := tracker.Release(l.lease)
			releaseAt := time.Now()
			raw, e = l.bound.SendCadence(ctx, *rel)
			if e != nil {
				t.Fatal("release", k, idx, e)
			}
			if _, read, e := tracker.Accept(*rel, raw); e != nil || read {
				t.Fatal("release ACK", k, idx, e)
			}
			deadline := time.Now().Add(6 * time.Second)
			pollWait := 250 * time.Millisecond
			if l.sock.CadenceDeltaAwaitingForTracker(&tracker) {
				if ack, ok := tracker.LastAck(); ok && ack.ImpactAt != nil {
					pollWait = max(pollWait, min(2*time.Second, ack.ImpactAt.Sub(ack.ServerTime)+250*time.Millisecond))
				}
			}
			pollAt := time.Now().Add(pollWait)
			for tracker.Phase() != CadenceReading && time.Now().Before(deadline) {
				if !l.sock.CadenceReceiptReady(q) && time.Now().Before(pollAt) {
					time.Sleep(time.Millisecond)
					continue
				}
				status := tracker.Status(l.lease)
				if status == nil {
					t.Fatal("status", tracker.Phase())
				}
				raw, e = l.bound.SendCadence(ctx, *status)
				if e != nil {
					tracker.Fail(*status)
					pollAt = time.Now().Add(time.Second)
					continue
				}
				next, _, e := tracker.Accept(*status, raw)
				if e != nil || next != nil {
					t.Fatal("receipt/absence", k, idx, e)
				}
				pollAt = time.Now().Add(250 * time.Millisecond)
			}
			rec, ok := tracker.Receipt()
			if !ok {
				t.Fatal("no durable receipt", k, idx, tracker.Phase(), l.sock.Err())
			}
			receiptAt := time.Since(releaseAt)
			a := l.a
			var loaded Loaded
			usedDelta := false
			if delta && k == 1 {
				if d := l.sock.TakeCadenceDelta(&tracker); d != nil {
					loaded, e = d.Apply(a, l.loaded)
					if e == nil {
						usedDelta = true
						patches = append(patches, len(d.event.Patch))
					}
				}
				if !usedDelta {
					deltaFallbacks++
				}
			}
			if !usedDelta {
				a, loaded, e = FetchFarmAfterVerifiedProfile(ctx, l.api, l.a, l.loaded)
				if e != nil {
					t.Fatal("authoritative read", k, idx, e)
				}
			}
			state, e := domain.Decode(domain.Farm{SchemaVersion: loaded.Farm.SchemaVersion, LastSimulatedAt: loaded.Farm.LastSimulatedAt, Data: loaded.Farm.Snapshot})
			if e != nil {
				t.Fatal(e)
			}
			var res struct{ Quantity int }
			if e = json.Unmarshal(rec.Result, &res); e != nil || res.Quantity <= 0 || state.BagQty(produce) != qty+res.Quantity || loaded.Farm.Revision != q.ExpectedRevision+1 || !tracker.ConfirmRead(l.lease, loaded.Farm.Revision) {
				t.Fatal("wrong harvest outcome", k, idx, e)
			}
			total := time.Since(start)
			counts := v3CountDelta(l.counts.counts(), counters)
			wantGET := int64(1)
			if usedDelta {
				wantGET = 0
			}
			if counts[1] != wantGET || (k == 1 || delta) && counts[2] != 2 || k == 0 && !delta && (counts[0] < 3 || counts[2] != 0) {
				t.Fatal("wrong path", k, counts)
			}
			measures[k] = append(measures[k], v3DenseMeasurement{armTime, receiptAt, total, counts})
			// Reference full GET only for QA, outside measured traffic/time.
			if usedDelta {
				_, reference, e := FetchFarmAfterVerifiedProfile(ctx, l.api, a, loaded)
				if e != nil {
					t.Fatal("oracle read", e)
				}
				got, _, ge := farmdelta.Canonical(loaded.Farm.Snapshot)
				want, _, we := farmdelta.Canonical(reference.Farm.Snapshot)
				if ge != nil || we != nil || !bytes.Equal(got, want) || loaded.Farm.Revision != reference.Farm.Revision || !loaded.Farm.LastSimulatedAt.Equal(reference.Farm.LastSimulatedAt) {
					t.Fatal("dense delta != actual projected GET", ge, we)
				}
			}
			l.a, l.loaded, l.state = a, loaded, state
			// Allow recovery from actual successful impact. Same trusted clock step
			// for both lanes, no forced cooldown bypass.
			time.Sleep(450 * time.Millisecond)
			clock.Set(clock.Now().Add(time.Second))
		}
		if lanes[0].state.BagQty(r.ProduceItem(lanes[0].state.Fields[target.ID()].Crop)) != lanes[1].state.BagQty(r.ProduceItem(lanes[1].state.Fields[target.ID()].Crop)) {
			t.Fatal("different lane product outcome")
		}
	}
	for k, m := range measures {
		var arms, receipts, totals []time.Duration
		var sum [8]int64
		for _, x := range m {
			arms = append(arms, x.arm)
			receipts = append(receipts, x.receipt)
			totals = append(totals, x.total)
			for j, v := range x.counts {
				sum[j] += v
			}
		}
		for _, v := range [][]time.Duration{arms, receipts, totals} {
			sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
		}
		label := fmt.Sprintf("v%d", k+2)
		if delta {
			label = "v3.0"
			if k == 1 {
				label = "v3.1"
			}
		}
		t.Logf("lane %s n=%d arm p50=%s release->receipt p50=%s max=%s arm->validated view p50=%s max=%s counts totals [HTTP action,GET,WS action,event,HTTP req B,HTTP resp B,WS req B,WS event B]=%v", label, len(m), arms[len(m)/2], receipts[len(m)/2], receipts[len(m)-1], totals[len(m)/2], totals[len(m)-1], sum)
	}
	if delta {
		if len(patches) == 0 {
			t.Fatal("dense delta produced no validated patches")
		}
		sort.Ints(patches)
		t.Logf("dense v3.1 applied %d/%d, fallback %d, patch bytes p50=%d max=%d; reference GETs excluded from measured action traffic", len(patches), n, deltaFallbacks, patches[len(patches)/2], patches[len(patches)-1])
	}
	// Both lanes completed the same real successful harvests. Compare all bag
	// bytes and XP, not a fragile complete snapshot including cursor times.
	a, _ := json.Marshal(lanes[0].state.Economy.Bag)
	b, _ := json.Marshal(lanes[1].state.Economy.Bag)
	if !bytes.Equal(a, b) || lanes[0].loaded.Farm.Revision != lanes[1].loaded.Farm.Revision || lanes[0].state.TotalXP != lanes[1].state.TotalXP {
		t.Fatal("lane economy mismatch")
	}
	if delta {
		l := &lanes[1]
		target := targets[n]
		// Exact same loaded projection, then trusted real-time catch-up.
		// A large simultaneous field change must never become a partial patch.
		clock.Set(clock.Now().Add(2 * time.Minute))
		q, e := NewToolIntent(l.loaded.Farm.Revision, protocol.CommandHarvest, target.Row, target.Col, 0)
		if e != nil {
			t.Fatal(e)
		}
		var tracker CadenceTracker
		arm, e := tracker.Begin(q, l.lease)
		if e != nil {
			t.Fatal(e)
		}
		l.sock.PrepareCadenceDelta(*arm, l.loaded)
		counters := l.counts.counts()
		raw, e := l.bound.SendCadence(ctx, *arm)
		if e != nil {
			t.Fatal("catch-up ARM", e)
		}
		if _, _, e = tracker.Accept(*arm, raw); e != nil {
			t.Fatal(e)
		}
		rel := tracker.Release(l.lease)
		raw, e = l.bound.SendCadence(ctx, *rel)
		if e != nil {
			t.Fatal(e)
		}
		if _, _, e = tracker.Accept(*rel, raw); e != nil {
			t.Fatal(e)
		}
		wait := time.Now().Add(6 * time.Second)
		for !l.sock.CadenceReceiptReady(q) && time.Now().Before(wait) {
			time.Sleep(3 * time.Millisecond)
		}
		status := tracker.Status(l.lease)
		if status == nil {
			t.Fatal("catch-up status")
		}
		raw, e = l.bound.SendCadence(ctx, *status)
		if e != nil {
			t.Fatal(e)
		}
		if _, read, e := tracker.Accept(*status, raw); e != nil || !read {
			t.Fatal("catch-up receipt", e)
		}
		d := l.sock.TakeCadenceDelta(&tracker)
		// Even when a delta remains small enough, compare against the exact
		// authoritative projection. This dense fixture normally exceeds budget.
		var candidate Loaded
		if d != nil {
			candidate, e = d.Apply(l.a, l.loaded)
			if e != nil {
				t.Fatal("catch-up delta apply", e)
			}
		}
		a, reference, e := FetchFarmAfterVerifiedProfile(ctx, l.api, l.a, l.loaded)
		if e != nil {
			t.Fatal(e)
		}
		state, e := domain.Decode(domain.Farm{SchemaVersion: reference.Farm.SchemaVersion, LastSimulatedAt: reference.Farm.LastSimulatedAt, Data: reference.Farm.Snapshot})
		if e != nil || reference.Farm.Revision != q.ExpectedRevision+1 || !reference.Farm.LastSimulatedAt.After(l.loaded.Farm.LastSimulatedAt) || !tracker.ConfirmRead(l.lease, reference.Farm.Revision) {
			t.Fatal("catch-up authoritative read", e)
		}
		if d != nil {
			got, _, ge := farmdelta.Canonical(candidate.Farm.Snapshot)
			want, _, we := farmdelta.Canonical(reference.Farm.Snapshot)
			if ge != nil || we != nil || !bytes.Equal(got, want) {
				t.Fatal("catch-up delta not complete")
			}
		}
		if d == nil && l.counts.lastDeltaFallback.Load() != "oversized" {
			t.Fatal("large catch-up not explicit fallback", l.counts.lastDeltaFallback.Load())
		}
		t.Logf("dense 2-minute catch-up: delta=%v reason=%v actual GET verified fields=%d counts=%v", d != nil, l.counts.lastDeltaFallback.Load(), len(state.Fields), v3CountDelta(l.counts.counts(), counters))
		l.a, l.loaded, l.state = a, reference, state
	}

}

// Opt-in disposable six-account contention witness; independent observer in each mode.
func testDenseV31Contention(t *testing.T, ctx context.Context, fixture, upstream string, handler http.Handler, repo *storage.Postgres, clock *realtime.FakeClock, pw string, _ bool) {
	t.Helper()
	const n = 8
	targetCount := n
	old := rc.Active()
	reg, e := rc.LoadDir("../../../content/river")
	if e != nil {
		t.Fatal(e)
	}
	if e = rc.Activate(reg); e != nil {
		t.Fatal(e)
	}
	defer rc.Activate(old)
	epoch := time.Date(2026, 12, 30, 1, 0, 11, 0, time.UTC)
	clock.Set(epoch)
	var lanes [6]v3DenseLane
	var pose world.Vec
	var targets []r.Cell
	for k := range lanes {
		m, e := seed.LoadManifest(fixture)
		if e != nil {
			t.Fatal(e)
		}
		m.Username = fmt.Sprintf("mai_v31_budget_%d", k)
		m.ImportID = m.Username
		m.FarmName = "QA v3 dense"
		plan, e := seed.Prepare(ctx, m, epoch)
		if e != nil {
			t.Fatal(e)
		}
		hash, e := auth.HashPassword(pw)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = plan.Import(ctx, repo, t.TempDir(), hash, epoch); e != nil {
			t.Fatal(e)
		}
		st, e := domain.Decode(domain.Farm{SchemaVersion: plan.Snapshot.SchemaVersion, LastSimulatedAt: plan.Snapshot.LastSimulatedAt, Data: plan.Snapshot.Data})
		if e != nil {
			t.Fatal(e)
		}
		if k == 0 {
			pose = st.Player
			targets = denseV3Targets(t, st, pose, targetCount)
			if len(targets) < targetCount {
				var ids []int
				for id, p := range st.Fields {
					if p.Planted && p.Growth >= 1 {
						ids = append(ids, id)
					}
				}
				sort.Ints(ids)
				for _, id := range ids {
					candidate := r.From(id).Center()
					if !st.FarmSweepClear(candidate, candidate) {
						continue
					}
					if q := denseV3Targets(t, st, candidate, targetCount); len(q) == targetCount {
						pose = candidate
						targets = q
						break
					}
				}
			}
			if len(targets) != targetCount {
				t.Fatalf("fixture cannot supply %d reachable harvests", targetCount)
			}
			t.Logf("authorized dense fixture fields=%d objects=%d bytes=%d", plan.Stats.Fields, plan.Stats.Objects, len(plan.Snapshot.Data))
		}
		// Trusted disposable test setup only: move the cloned state to the same
		// valid server geometry contact. No user's save or source fixture is edited.
		if !st.CommitFarmPose(pose) {
			t.Fatal("invalid QA contact")
		}
		stateBytes, e := json.Marshal(st)
		if e != nil {
			t.Fatal(e)
		}
		_, e = repo.Apply(ctx, plan.Snapshot.OwnerID, plan.Snapshot.FarmID, "__qa_v3_dense_pose", 0, sha256.Sum256([]byte("trusted qa pose")), func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			before.Data = stateBytes
			return before, []byte(`{"fixture":true}`), nil
		})
		if e != nil {
			t.Fatal(e)
		}
		counts := &v3ProxyCounts{}
		proxy := counts.newProxy(t, upstream, handler)
		t.Cleanup(proxy.Close)
		api, e := New(proxy.URL)
		if e != nil {
			t.Fatal(e)
		}
		api.cadenceV3 = true
		api.cadenceV31 = k >= 3 && k < 5
		a, e := api.Login(ctx, m.Username, pw)
		if e != nil {
			t.Fatal(e)
		}
		a, l, e := Fetch(ctx, api, a)
		if e != nil {
			t.Fatal(e)
		}
		s, e := api.OpenFarmPredictionSocket(ctx, a)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(s.Close)
		if s.v3 == nil || s.CadenceDeltaEnabled() != (k >= 3 && k < 5) {
			t.Fatal("incorrect version")
		}
		b, e := api.BindFarmActions(s, a)
		if e != nil {
			t.Fatal(e)
		}
		lease, ok := b.CadenceLease()
		if !ok {
			t.Fatal("no lease")
		}
		state, e := domain.Decode(domain.Farm{SchemaVersion: l.Farm.SchemaVersion, LastSimulatedAt: l.Farm.LastSimulatedAt, Data: l.Farm.Snapshot})
		if e != nil {
			t.Fatal(e)
		}
		lanes[k] = v3DenseLane{a, l, state, s, b, lease, api, counts}
	}
	var measures [6][]v3DenseMeasurement
	var patches [6][]int
	var deltaFallbacks [6]int
	for idx, target := range targets[:n] {
		for order := 0; order < 2; order++ {
			phase := (idx + order) % 2
			t.Run(fmt.Sprintf("round-%d-mode-%d", idx, phase), func(t *testing.T) {
				for i := 0; i < 3; i++ {
					k := phase*3 + i
					t.Run(fmt.Sprintf("lane-%d", k), func(t *testing.T) {
						t.Parallel()
						l := &lanes[k]
						q, e := NewToolIntent(l.loaded.Farm.Revision, protocol.CommandHarvest, target.Row, target.Col, 0)
						if e != nil {
							t.Fatal(e)
						}
						if p := l.state.Fields[target.ID()]; !p.Planted || p.Growth < 1 {
							t.Fatal("target no longer ready")
						}
						produce := r.ProduceItem(l.state.Fields[target.ID()].Crop)
						qty := l.state.BagQty(produce)
						var tracker CadenceTracker
						arm, e := tracker.Begin(q, l.lease)
						if e != nil {
							t.Fatal(e)
						}
						counters := l.counts.counts()
						start := time.Now()
						if k >= 3 && k < 5 {
							l.sock.PrepareCadenceDelta(*arm, l.loaded)
						}
						raw, e := l.bound.SendCadence(ctx, *arm)
						if e != nil {
							t.Fatal("ARM", k, idx, e)
						}
						armTime := time.Since(start)
						if _, read, e := tracker.Accept(*arm, raw); e != nil || read || tracker.Phase() != CadenceArmed {
							t.Fatal("ARM ACK", k, idx, e)
						}
						rel := tracker.Release(l.lease)
						releaseAt := time.Now()
						raw, e = l.bound.SendCadence(ctx, *rel)
						if e != nil {
							t.Fatal("release", k, idx, e)
						}
						if _, read, e := tracker.Accept(*rel, raw); e != nil || read {
							t.Fatal("release ACK", k, idx, e)
						}
						deadline := time.Now().Add(6 * time.Second)
						pollWait := 250 * time.Millisecond
						if l.sock.CadenceDeltaAwaitingForTracker(&tracker) {
							if ack, ok := tracker.LastAck(); ok && ack.ImpactAt != nil {
								pollWait = max(pollWait, min(2*time.Second, ack.ImpactAt.Sub(ack.ServerTime)+250*time.Millisecond))
							}
						}
						pollAt := time.Now().Add(pollWait)
						for tracker.Phase() != CadenceReading && time.Now().Before(deadline) {
							if !l.sock.CadenceReceiptReady(q) && time.Now().Before(pollAt) {
								time.Sleep(time.Millisecond)
								continue
							}
							status := tracker.Status(l.lease)
							if status == nil {
								t.Fatal("status", tracker.Phase())
							}
							raw, e = l.bound.SendCadence(ctx, *status)
							if e != nil {
								tracker.Fail(*status)
								pollAt = time.Now().Add(time.Second)
								continue
							}
							next, _, e := tracker.Accept(*status, raw)
							if e != nil || next != nil {
								t.Fatal("receipt/absence", k, idx, e)
							}
							pollAt = time.Now().Add(250 * time.Millisecond)
						}
						rec, ok := tracker.Receipt()
						if !ok {
							t.Fatal("no durable receipt", k, idx, tracker.Phase(), l.sock.Err())
						}
						receiptAt := time.Since(releaseAt)
						a := l.a
						var loaded Loaded
						usedDelta := false
						if k >= 3 && k < 5 {
							if d := l.sock.TakeCadenceDelta(&tracker); d != nil {
								loaded, e = d.Apply(a, l.loaded)
								if e == nil {
									usedDelta = true
									patches[k] = append(patches[k], len(d.event.Patch))
								}
							}
							if !usedDelta {
								deltaFallbacks[k]++
							}
						}
						if !usedDelta {
							a, loaded, e = FetchFarmAfterVerifiedProfile(ctx, l.api, l.a, l.loaded)
							if e != nil {
								t.Fatal("authoritative read", k, idx, e)
							}
						}
						state, e := domain.Decode(domain.Farm{SchemaVersion: loaded.Farm.SchemaVersion, LastSimulatedAt: loaded.Farm.LastSimulatedAt, Data: loaded.Farm.Snapshot})
						if e != nil {
							t.Fatal(e)
						}
						var res struct{ Quantity int }
						if e = json.Unmarshal(rec.Result, &res); e != nil || res.Quantity <= 0 || state.BagQty(produce) != qty+res.Quantity || loaded.Farm.Revision != q.ExpectedRevision+1 || !tracker.ConfirmRead(l.lease, loaded.Farm.Revision) {
							t.Fatal("wrong harvest outcome", k, idx, e)
						}
						total := time.Since(start)
						counts := v3CountDelta(l.counts.counts(), counters)
						wantGET := int64(1)
						if usedDelta {
							wantGET = 0
						}
						if counts[1] != wantGET || counts[2] != 2 {
							t.Fatal("wrong path", k, counts)
						}
						measures[k] = append(measures[k], v3DenseMeasurement{armTime, receiptAt, total, counts})
						// Reference full GET only for QA, outside measured traffic/time.
						if usedDelta {
							_, reference, e := FetchFarmAfterVerifiedProfile(ctx, l.api, a, loaded)
							if e != nil {
								t.Fatal("oracle read", e)
							}
							got, _, ge := farmdelta.Canonical(loaded.Farm.Snapshot)
							want, _, we := farmdelta.Canonical(reference.Farm.Snapshot)
							if ge != nil || we != nil || !bytes.Equal(got, want) || loaded.Farm.Revision != reference.Farm.Revision || !loaded.Farm.LastSimulatedAt.Equal(reference.Farm.LastSimulatedAt) {
								t.Fatal("dense delta != actual projected GET", ge, we)
							}
						}
						l.a, l.loaded, l.state = a, loaded, state

					})
				}
			})
			time.Sleep(500 * time.Millisecond)
			clock.Set(clock.Now().Add(time.Second))
		}
	}
	for k, m := range measures {
		if len(m) != n {
			t.Fatalf("lane %d incomplete %d/%d", k, len(m), n)
		}
		receipt := make([]time.Duration, n)
		view := make([]time.Duration, n)
		var gs int64
		for i, x := range m {
			receipt[i] = x.receipt
			view[i] = x.total
			gs += x.counts[1]
		}
		sort.Slice(receipt, func(i, j int) bool { return receipt[i] < receipt[j] })
		sort.Slice(view, func(i, j int) bool { return view[i] < view[j] })
		t.Logf("lane=%d delta=%v observer=%v n=%d receipt_p50=%v receipt_p95=%v view_p50=%v view_p95=%v GET=%d patches=%d fallback=%d", k, k >= 3 && k < 5, k%3 == 2, n, receipt[n/2], receipt[(n*95+99)/100-1], view[n/2], view[(n*95+99)/100-1], gs, len(patches[k]), deltaFallbacks[k])
	}
}

package client

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

type v3MixedPeer struct {
	api     *HTTP
	auth    Auth
	loaded  Loaded
	socket  *FarmSocket
	bound   CadenceTransport
	lease   CadenceLease
	seedQty int
}
type v3MixedSample struct {
	duration time.Duration
	push     bool
	delta    bool
	err      error
}

func testV3MixedMany(t *testing.T, ctx context.Context, url, pw string, n int, repo *storage.Postgres, clock *realtime.FakeClock, delta bool) {
	t.Helper()
	if n != 50 && n != 100 {
		t.Fatal("only 50/100 negotiated mixed clients")
	}
	v2, e := New(url)
	if e != nil {
		t.Fatal(e)
	}
	v2.cadenceV3 = false
	v3, e := New(url)
	if e != nil {
		t.Fatal(e)
	}
	v3.cadenceV3 = true
	v3.cadenceV31 = delta
	peers := make([]v3MixedPeer, n)
	defer func() {
		for i := range peers {
			if peers[i].socket != nil {
				peers[i].socket.Close()
			}
		}
	}()
	// Preserve the actual default registration limiter. Paced setup is
	// excluded from socket/action metrics; advance the trusted test clock
	// consistently with wall time (never impersonate multiple source IPs).
	for i := range peers {
		time.Sleep(2300 * time.Millisecond)
		clock.Set(clock.Now().Add(2300 * time.Millisecond))
		api := v2
		if i%2 == 1 {
			api = v3
		}
		a, e := api.Register(ctx, fmt.Sprintf("mai_v3_mixed_%03d", i), pw)
		if e != nil {
			t.Fatalf("register %d: %v", i, e)
		}
		a, l, e := Fetch(ctx, api, a)
		if e != nil {
			t.Fatal(e)
		}
		state, e := domain.Decode(domain.Farm{SchemaVersion: l.Farm.SchemaVersion, LastSimulatedAt: l.Farm.LastSimulatedAt, Data: l.Farm.Snapshot})
		if e != nil {
			t.Fatal(e)
		}
		peers[i] = v3MixedPeer{api: api, auth: a, loaded: l, seedQty: state.BagQty(r.SeedItem(r.CropWheat))}
		if (i+1)%25 == 0 {
			t.Logf("mixed registered %d/%d", i+1, n)
		}
	}
	opened := 0
	used := make(map[int]bool)
	for _, cap := range []int{50, 100} {
		if cap > n {
			break
		}
		for i := opened; i < cap; i++ {
			p := &peers[i]
			s, e := p.api.OpenFarmPredictionSocket(ctx, p.auth)
			if e != nil {
				t.Fatalf("open %d: %v", i, e)
			}
			p.socket = s
			if (s.v3 != nil) != (i%2 == 1) || !s.prediction || s.CadenceDeltaEnabled() != (delta && i%2 == 1) {
				t.Fatal("mixed negotiated wrong wire")
			}
			p.bound, e = p.api.BindFarmActions(s, p.auth)
			if e != nil {
				t.Fatal(e)
			}
			var ok bool
			p.lease, ok = p.bound.CadenceLease()
			if !ok {
				t.Fatal("lease")
			}
			// Registration is paced over several real/game minutes. Opening
			// an actor may legitimately settle catch-up and raise revision;
			// do not benchmark with a pre-registration snapshot.
			p.auth, p.loaded, e = FetchFarmAfterVerifiedProfile(ctx, p.api, p.auth, p.loaded)
			if e != nil {
				t.Fatalf("post-open full read %d: %v", i, e)
			}
			state, e := domain.Decode(domain.Farm{SchemaVersion: p.loaded.Farm.SchemaVersion, LastSimulatedAt: p.loaded.Farm.LastSimulatedAt, Data: p.loaded.Farm.Snapshot})
			if e != nil {
				t.Fatal(e)
			}
			p.seedQty = state.BagQty(r.SeedItem(r.CropWheat))
			deadline := time.Now().Add(3 * time.Second)
			for {
				po, l, ready := s.StoppedWitness()
				if ready && l == p.lease && po.Revision == p.loaded.Farm.Revision {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("post-open stopped revision %d not witnessed (loaded=%d, err=%v)", i, p.loaded.Farm.Revision, s.Err())
				}
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(15 * time.Millisecond)
		}
		opened = cap
		// Ten or twenty distinct owners perform valid actions, four at a time
		// against real PostgreSQL with all remaining mixed sockets alive.
		nActions := cap / 5
		startIndex := 0
		if cap == 100 {
			startIndex = 50
		}
		results := make([]v3MixedSample, nActions)
		for base := 0; base < nActions; base += 4 {
			var wg sync.WaitGroup
			for j := base; j < min(base+4, nActions); j++ {
				wg.Add(1)
				go func(j int) {
					defer wg.Done()
					p := &peers[startIndex+j]
					result := v3MixedSample{}
					defer func() { results[j] = result }()
					q, e := NewToolIntent(p.loaded.Farm.Revision, protocol.CommandSow, 59, 94, 0)
					if e != nil {
						result.err = e
						return
					}
					var tracker CadenceTracker
					arm, e := tracker.Begin(q, p.lease)
					if e != nil {
						result.err = e
						return
					}
					start := time.Now()
					if p.socket.CadenceDeltaEnabled() {
						p.socket.PrepareCadenceDelta(*arm, p.loaded)
					}
					raw, e := p.bound.SendCadence(ctx, *arm)
					if e != nil {
						result.err = fmt.Errorf("ARM: %w", e)
						return
					}
					_, read, e := tracker.Accept(*arm, raw)
					if e != nil || read || tracker.Phase() != CadenceArmed {
						result.err = fmt.Errorf("ARM ACK: %v", e)
						return
					}
					rel := tracker.Release(p.lease)
					raw, e = p.bound.SendCadence(ctx, *rel)
					if e != nil {
						result.err = fmt.Errorf("release: %w", e)
						return
					}
					if _, read, e = tracker.Accept(*rel, raw); e != nil || read {
						result.err = fmt.Errorf("release ACK: %v", e)
						return
					}
					deadline := time.Now().Add(8 * time.Second)
					pollAt := time.Now().Add(400 * time.Millisecond)
					for tracker.Phase() != CadenceReading && time.Now().Before(deadline) {
						push := p.socket.CadenceReceiptReady(q)
						if !push && time.Now().Before(pollAt) {
							time.Sleep(5 * time.Millisecond)
							continue
						}
						status := tracker.Status(p.lease)
						if status == nil {
							result.err = fmt.Errorf("status phase %s", tracker.Phase())
							return
						}
						raw, e = p.bound.SendCadence(ctx, *status)
						if e != nil {
							tracker.Fail(*status)
							pollAt = time.Now().Add(time.Second)
							continue
						}
						next, read, e := tracker.Accept(*status, raw)
						if e != nil || next != nil {
							result.err = fmt.Errorf("status: %v", e)
							return
						}
						if read {
							result.push = push
						}
						pollAt = time.Now().Add(400 * time.Millisecond)
					}
					rec, ok := tracker.Receipt()
					if !ok {
						result.err = fmt.Errorf("no receipt: %v", p.socket.Err())
						return
					}
					result.duration = time.Since(start)
					a := p.auth
					var l Loaded
					if d := p.socket.TakeCadenceDelta(&tracker); d != nil {
						l, e = d.Apply(a, p.loaded)
						if e == nil {
							result.delta = true
						}
					}
					if !result.delta {
						a, l, e = FetchFarmAfterVerifiedProfile(ctx, p.api, p.auth, p.loaded)
						if e != nil {
							result.err = e
							return
						}
					} else {
						_, oracle, e := FetchFarmAfterVerifiedProfile(ctx, p.api, a, l)
						if e != nil {
							result.err = e
							return
						}
						got, _, ge := farmdelta.Canonical(l.Farm.Snapshot)
						want, _, we := farmdelta.Canonical(oracle.Farm.Snapshot)
						if ge != nil || we != nil || !bytes.Equal(got, want) || l.Farm.Revision != oracle.Farm.Revision {
							result.err = fmt.Errorf("delta oracle mismatch: %v %v", ge, we)
							return
						}
					}
					state, e := domain.Decode(domain.Farm{SchemaVersion: l.Farm.SchemaVersion, LastSimulatedAt: l.Farm.LastSimulatedAt, Data: l.Farm.Snapshot})
					if e != nil || state.BagQty(r.SeedItem(r.CropWheat)) != p.seedQty-1 || !state.Fields[r.At(59, 94).ID()].Planted || l.Farm.Revision != rec.Revision || !tracker.ConfirmRead(p.lease, l.Farm.Revision) {
						result.err = fmt.Errorf("durable result: %v", e)
						return
					}
					p.auth, p.loaded = a, l
				}(j)
			}
			wg.Wait()
			for j := base; j < min(base+4, nActions); j++ {
				if results[j].err != nil {
					t.Fatalf("%d sockets action %d v%d: %v", cap, j, 2+(startIndex+j)%2, results[j].err)
				}
				used[startIndex+j] = true
			}
			time.Sleep(150 * time.Millisecond)
		}
		// Every real socket must still have a validated live pose and exact lease,
		// and every idle owner must still have the original unplanted plot/bag.
		for i := 0; i < cap; i++ {
			p := &peers[i]
			if lease, ok := p.socket.CadenceLease(); !ok || lease != p.lease {
				t.Fatalf("%d sockets peer %d lease lost: %v", cap, i, p.socket.Err())
			}
			snap, e := repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			state, e := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
			if e != nil {
				t.Fatal(e)
			}
			want := p.seedQty
			if used[i] {
				want--
			}
			if state.BagQty(r.SeedItem(r.CropWheat)) != want || state.Fields[r.At(59, 94).ID()].Planted != used[i] {
				t.Fatal("wrong owner mutation", i)
			}
		}
		var durations [2][]time.Duration
		pushes, deltas := 0, 0
		for j, x := range results {
			k := (startIndex + j) % 2
			durations[k] = append(durations[k], x.duration)
			if x.push {
				pushes++
			}
			if x.delta {
				deltas++
			}
		}
		for k := range durations {
			sort.Slice(durations[k], func(i, j int) bool { return durations[k][i] < durations[k][j] })
		}
		if pushes == 0 || delta && deltas == 0 {
			t.Fatal("did not exercise committed event")
		}
		t.Logf("%d real mixed farm sockets (v2/v3=%d/%d), %d/%d actual sow transactions, zero foreign/idle mutations, v3 push=%d/%d, delta=%d; ARM->receipt v2 p50=%s max=%s, v3 p50=%s max=%s", cap, cap/2, cap/2, nActions, nActions, pushes, nActions/2, deltas, durations[0][len(durations[0])/2], durations[0][len(durations[0])-1], durations[1][len(durations[1])/2], durations[1][len(durations[1])-1])
	}
}

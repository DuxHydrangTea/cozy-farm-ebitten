//go:build s1s2_integration

package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

type pauliProofABCodec struct {
	inner         persistv2.Codec
	joins, splits atomic.Int64
}

func (p *pauliProofABCodec) Split(raw []byte) (persistv2.Projection, error) {
	p.splits.Add(1)
	return p.inner.Split(raw)
}
func (p *pauliProofABCodec) Join(q persistv2.Projection) ([]byte, error) {
	p.joins.Add(1)
	return p.inner.Join(q)
}

// Opt-in read-only A/B: same 4 accounts, settled server-owned UTC fixed, real
// HTTP/PG, no WS/cadence or resumed offline catch-up. 10 rounds ×4, 350ms
// cadence below unchanged rate limits. This is read-path microbenchmark only.
func TestPauliProof96ConditionalAB(t *testing.T) {
	if os.Getenv("COZYFARM_S1_READ_AB") != "1" {
		t.Skip("explicit disposable read A/B")
	}
	for _, size := range []int{16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx, db := representationHTTPDB(t)
			db.SetMaxOpenConns(12)
			db.SetMaxIdleConns(8)
			codec, e := storagecodec.NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
			if e != nil {
				t.Fatal(e)
			}
			counts := &pauliProofABCodec{inner: codec}
			var validates atomic.Int64
			repo, e := storage.NewWithProjection(db, counts, func(s storage.Snapshot) error {
				validates.Add(1)
				_, e := domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			if e = repo.Migrate(ctx); e != nil {
				t.Fatal(e)
			}
			at := time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)
			clock := realtime.NewFakeClock(at)
			handler, e := NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
			if e != nil {
				t.Fatal(e)
			}
			srv := httptest.NewServer(handler)
			defer srv.Close()
			transport := &http.Transport{MaxIdleConnsPerHost: 16}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
			type person struct {
				auth   protocol.AuthResponse
				token  string
				before storage.Snapshot
			}
			people := make([]person, 4)
			for i := range people {
				res := representationHTTPCall(t, ctx, client, srv.URL, "POST", protocol.RouteRegister, "", "", protocol.RegisterRequest{Username: fmt.Sprintf("qa_proof_ab_%d", i), Password: "qa-proof-ab-synthetic-password"}, 201)
				if json.Unmarshal(res.body, &people[i].auth) != nil || people[i].auth.FarmID == "" {
					t.Fatal("register")
				}
				a := people[i].auth
				hash := sha256.Sum256([]byte("synthetic-proof-read-ab"))
				if _, e = repo.Apply(ctx, a.Account.ID, a.FarmID, "proof-ab-fixture", 0, hash, func(s storage.Snapshot) (storage.Snapshot, []byte, error) {
					st, e := domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
					if e != nil {
						return storage.Snapshot{}, nil, e
					}
					n := 0
					for y := 0; y < r.Rows && n < 8500; y++ {
						for x := 0; x < r.Cols && n < 8500; x++ {
							c := r.At(y, x)
							if _, ok := st.Fields[c.ID()]; ok || !st.CanCultivate(c) {
								continue
							}
							st.Fields[c.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Moist: 80, Growth: float64(n%10) / 10}
							n++
						}
					}
					if n != 8500 {
						return storage.Snapshot{}, nil, fmt.Errorf("legal plots %d", n)
					}
					if e = st.Validate(); e != nil {
						return storage.Snapshot{}, nil, e
					}
					s.Data, e = json.Marshal(st)
					return s, []byte(`{"qa_fixture":true}`), e
				}); e != nil {
					t.Fatal(e)
				}
				v, e := repo.GetFarm(ctx, a.Account.ID, a.FarmID)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = repo.MigrateFarmV2(ctx, a.Account.ID, a.FarmID, v.Revision, sha256.Sum256(v.Data)); e != nil {
					t.Fatal(e)
				}
				people[i].before, e = repo.GetFarm(ctx, a.Account.ID, a.FarmID)
				if e != nil {
					t.Fatal(e)
				}
				initial := representationHTTPCall(t, ctx, client, srv.URL, "GET", protocol.RouteFarm, a.AccessToken, protocol.FarmViewInit, nil, 200)
				if !protocol.ValidFarmViewToken(initial.token) {
					t.Fatal("initial proof")
				}
				people[i].token = initial.token
			}
			var receiptsBefore, receiptsAfter, ledgerBefore, ledgerAfter int
			if e = db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM farm_command_receipts),(SELECT count(*) FROM economy_ledger)").Scan(&receiptsBefore, &ledgerBefore); e != nil {
				t.Fatal(e)
			}
			type result struct {
				ms    float64
				bytes int64
				err   error
			}
			for _, mode := range []string{"full", "conditional"} {
				time.Sleep(time.Second)
				counts.joins.Store(0)
				counts.splits.Store(0)
				validates.Store(0)
				var durations []float64
				var totalBytes int64
				for round := 0; round < 10; round++ {
					startRound := time.Now()
					ch := make(chan result, 4)
					for _, p := range people {
						go func(p person) {
							req, e := http.NewRequestWithContext(ctx, "GET", srv.URL+protocol.RouteFarm, nil)
							if e != nil {
								ch <- result{err: e}
								return
							}
							req.Header.Set("Authorization", "Bearer "+p.auth.AccessToken)
							if mode == "conditional" {
								req.Header.Set(protocol.FarmViewHeader, p.token)
							}
							start := time.Now()
							resp, e := client.Do(req)
							if e != nil {
								ch <- result{err: e}
								return
							}
							raw, e := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes+4096))
							resp.Body.Close()
							ms := float64(time.Since(start)) / float64(time.Millisecond)
							if e != nil || resp.StatusCode != 200 {
								ch <- result{err: fmt.Errorf("GET status=%d", resp.StatusCode)}
								return
							}
							if mode == "conditional" {
								var v protocol.FarmUnchangedResponse
								if json.Unmarshal(raw, &v) != nil || !v.Unchanged || v.FarmID != p.auth.FarmID || v.Revision != p.before.Revision || resp.Header.Get(protocol.FarmViewHeader) != p.token || bytes.Contains(raw, []byte(`"snapshot"`)) {
									ch <- result{err: fmt.Errorf("conditional response")}
									return
								}
							} else {
								var v protocol.FarmResponse
								if json.Unmarshal(raw, &v) != nil || v.FarmID != p.auth.FarmID || v.Revision != p.before.Revision || len(v.Snapshot) == 0 {
									ch <- result{err: fmt.Errorf("full response")}
									return
								}
							}
							ch <- result{ms: ms, bytes: int64(len(raw))}
						}(p)
					}
					for range people {
						v := <-ch
						if v.err != nil {
							t.Fatal(v.err)
						}
						durations = append(durations, v.ms)
						totalBytes += v.bytes
					}
					if d := 350*time.Millisecond - time.Since(startRound); d > 0 {
						time.Sleep(d)
					}
				}
				sort.Float64s(durations)
				pc := func(q float64) float64 { return durations[int(math.Ceil(q*float64(len(durations))))-1] }
				t.Logf("READ_AB chunk=%d mode=%s n=%d p50_ms=%.2f p95_ms=%.2f p99_ms=%.2f response_bytes=%d joins=%d splits=%d anchor_validates=%d", size, mode, len(durations), pc(.50), pc(.95), pc(.99), totalBytes, counts.joins.Load(), counts.splits.Load(), validates.Load())
				if mode == "conditional" && (counts.joins.Load() != 0 || counts.splits.Load() != 0 || validates.Load() != 0) {
					t.Fatal("conditional did canonical work")
				}
			}
			if e = db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM farm_command_receipts),(SELECT count(*) FROM economy_ledger)").Scan(&receiptsAfter, &ledgerAfter); e != nil || receiptsBefore != receiptsAfter || ledgerBefore != ledgerAfter {
				t.Fatal("read durable rows changed")
			}
			for _, p := range people {
				got, e := repo.GetFarm(ctx, p.auth.Account.ID, p.auth.FarmID)
				if e != nil || got.Revision != p.before.Revision || got.Representation != p.before.Representation || !bytes.Equal(got.Data, p.before.Data) {
					t.Fatal("read changed farm")
				}
			}
		})
	}
}

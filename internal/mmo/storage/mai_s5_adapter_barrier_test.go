//go:build s1s2_integration

package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Test-only query tracer on the dedicated reader pool. No SQL arguments,
// tokens, raw snapshot, or row IDs are logged. The writer uses another pool.
type maiS5QueryBarrier struct {
	needle  string
	after   bool
	ready   chan struct{}
	release chan struct{}
	once    sync.Once
}
type maiS5TraceKey struct{}

func (g *maiS5QueryBarrier) wait(ctx context.Context) {
	g.once.Do(func() {
		close(g.ready)
		select {
		case <-g.release:
		case <-ctx.Done():
		}
	})
}
func (g *maiS5QueryBarrier) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if !strings.Contains(data.SQL, g.needle) {
		return ctx
	}
	if g.after {
		return context.WithValue(ctx, maiS5TraceKey{}, true)
	}
	g.wait(ctx)
	return ctx
}
func (g *maiS5QueryBarrier) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if after, _ := ctx.Value(maiS5TraceKey{}).(bool); after && data.Err == nil {
		g.wait(ctx)
	}
}
func maiS5AssertCanonical(t *testing.T, want, got Snapshot) {
	t.Helper()
	if got.OwnerID != want.OwnerID || got.FarmID != want.FarmID || got.Revision != want.Revision || got.SchemaVersion != want.SchemaVersion || !got.LastSimulatedAt.Equal(want.LastSimulatedAt) {
		t.Fatalf("mixed anchor metadata got revision=%d want=%d", got.Revision, want.Revision)
	}
	a, e := domain.Decode(spatialDomain(want))
	if e != nil {
		t.Fatal(e)
	}
	b, e := domain.Decode(spatialDomain(got))
	if e != nil {
		t.Fatal(e)
	}
	j1, e := json.Marshal(a)
	if e != nil {
		t.Fatal(e)
	}
	j2, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(j1, j2) {
		t.Fatal("typed canonical V12 state differs")
	}
}
func maiS5GatedRead(t *testing.T, ctx context.Context, cfg *pgx.ConnConfig, codec persistv2.Codec, want Snapshot, needle string, after bool, writer func()) {
	t.Helper()
	gate := &maiS5QueryBarrier{needle: needle, after: after, ready: make(chan struct{}), release: make(chan struct{})}
	cc := cfg.Copy()
	cc.Tracer = gate
	db := stdlib.OpenDB(*cc)
	db.SetMaxOpenConns(1)
	defer db.Close()
	readCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	released := false
	defer func() {
		if !released {
			close(gate.release)
		}
	}()
	reader, e := NewWithProjection(db, codec, func(s Snapshot) error { _, e := projectionDomainState(s); return e })
	if e != nil {
		t.Fatal(e)
	}
	type result struct {
		v Snapshot
		e error
	}
	done := make(chan result, 1)
	go func() { v, e := reader.GetFarm(readCtx, want.OwnerID, want.FarmID); done <- result{v, e} }()
	select {
	case <-gate.ready:
	case res := <-done:
		t.Fatalf("read returned before reaching barrier: %v", res.e)
	case <-readCtx.Done():
		t.Fatal("query barrier not reached", readCtx.Err())
	}
	writer() // actual writer commits before reader's remaining reads proceed
	close(gate.release)
	released = true
	select {
	case got := <-done:
		if got.e != nil {
			t.Fatal("in-flight read failed", got.e)
		}
		maiS5AssertCanonical(t, want, got.v)
		if got.v.Representation != want.Representation {
			t.Fatal("in-flight representation changed across barrier")
		}
	case <-readCtx.Done():
		t.Fatal("reader did not finish", readCtx.Err())
	}
}

func maiS5AssertCurrentProof(t *testing.T, ctx context.Context, p *Postgres, v Snapshot, layout2 bool) {
	t.Helper()
	fp, e := p.GetOwnedFarmFingerprint(ctx, v.OwnerID, v.FarmID)
	if e != nil {
		t.Fatal("fresh fingerprint", e)
	}
	if fp.OwnerID != v.OwnerID || fp.FarmID != v.FarmID || fp.Revision != v.Revision || fp.SchemaVersion != v.SchemaVersion || !fp.LastSimulatedAt.Equal(v.LastSimulatedAt) {
		t.Fatal("proof metadata mismatch")
	}
	if layout2 {
		if !v.Representation.Valid() || fp.Representation != v.Representation || fp.Size != 0 || fp.Digest != ([32]byte{}) {
			t.Fatal("V2 full/fast proof mismatch")
		}
	} else {
		if v.Representation != (RepresentationFingerprint{}) || fp.Representation != (RepresentationFingerprint{}) || fp.Size != len(v.Data) || fp.Digest != sha256.Sum256(v.Data) {
			t.Fatal("V1 representation namespace changed")
		}
	}
}

func TestPostgresIntegrationMaiS5ActualHybridBarrier(t *testing.T) {
	for _, size := range []int{16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx, db, cfg := postgresIntegrationDB(t)
			plain := New(db)
			if e := plain.Migrate(ctx); e != nil {
				t.Fatal(e)
			}
			codec, e := storagecodec.NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
			if e != nil {
				t.Fatal(e)
			}
			writer, e := NewWithProjection(db, codec, func(s Snapshot) error { _, e := projectionDomainState(s); return e })
			if e != nil {
				t.Fatal(e)
			}
			at := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
			f, e := domain.NewFarm(ctx, at)
			if e != nil {
				t.Fatal(e)
			}
			// Synthetic state from actual domain commands; two prepared plots allow
			// two distinct harvests at different read barriers without restoring state.
			for _, col := range []int{94, 95} {
				for _, kind := range []string{"sow", "water"} {
					payload := fmt.Sprintf(`{"row":59,"col":%d}`, col)
					if kind == "sow" {
						payload = fmt.Sprintf(`{"row":59,"col":%d,"crop_id":0}`, col)
					}
					f, _, e = domain.Execute(ctx, f, at, domain.Command{Type: kind, Payload: json.RawMessage(payload)})
					if e != nil {
						t.Fatal("fixture", kind, col, e)
					}
				}
			}
			sync, e := domain.Sync(ctx, f, at.Add(301*time.Minute))
			if e != nil {
				t.Fatal(e)
			}
			f = sync.Farm
			dry, e := domain.Decode(f)
			if e != nil {
				t.Fatal(e)
			}
			for _, col := range []int{94, 95} {
				if p := dry.Fields[r.At(59, col).ID()]; !p.Planted || p.Growth < 1 {
					t.Fatal("fixture crop not ripe", col, p.Growth)
				}
			}
			initial := Snapshot{FarmID: integrationFarm, OwnerID: integrationOwner, SchemaVersion: f.SchemaVersion, Revision: 0, LastSimulatedAt: f.LastSimulatedAt, Data: bytes.Clone(f.Data)}
			if e = plain.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "mai_s5_owner", at), initial); e != nil {
				t.Fatal(e)
			}
			foreign := initial
			foreign.OwnerID = integrationOtherOwner
			foreign.FarmID = integrationOtherFarm
			if e = plain.CreateAccountAndFarm(ctx, integrationAccount(foreign.OwnerID, "mai_s5_other", at), foreign); e != nil {
				t.Fatal(e)
			}
			maiS5AssertCurrentProof(t, ctx, writer, initial, false)
			maiS5GatedRead(t, ctx, cfg, codec, initial, " FROM farms WHERE ", true, func() {
				rec, e := writer.MigrateFarmV2(ctx, initial.OwnerID, initial.FarmID, 0, sha256.Sum256(initial.Data))
				if e != nil || rec.Replayed || rec.ChunkSize != size {
					t.Fatal("migration", rec, e)
				}
			})
			if _, e = plain.GetFarm(ctx, initial.OwnerID, initial.FarmID); !errors.Is(e, ErrUnavailable) {
				t.Fatal("old repository served layout2", e)
			}
			current, e := writer.GetFarm(ctx, initial.OwnerID, initial.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			maiS5AssertCanonical(t, initial, current)
			maiS5AssertCurrentProof(t, ctx, writer, current, true)
			t.Log("actual layout flip: pinned old read coherent; fresh V2 canonical")
			for i, needle := range []string{"WITH owned AS MATERIALIZED", "WITH owned AS MATERIALIZED"} {
				col := 94 + i
				cmd := domain.Command{Type: "harvest", Payload: json.RawMessage(fmt.Sprintf(`{"row":59,"col":%d}`, col))}
				expectedF, out, e := domain.Execute(ctx, spatialDomain(current), current.LastSimulatedAt, cmd)
				if e != nil || out.Quantity != 100 {
					t.Fatal("oracle harvest", out, e)
				}
				expected := spatialWithDomain(current, expectedF)
				expected.Revision++
				expected.Representation = RepresentationFingerprint{}
				wantResponse, e := json.Marshal(out)
				if e != nil {
					t.Fatal(e)
				}
				id := integrationID(800 + i)
				h := integrationHash(id)
				maiS5GatedRead(t, ctx, cfg, codec, current, needle, false, func() {
					rec, e := writer.Apply(ctx, current.OwnerID, current.FarmID, id, current.Revision, h, func(v Snapshot) (Snapshot, []byte, error) {
						next, res, e := domain.Execute(ctx, spatialDomain(v), v.LastSimulatedAt, cmd)
						if e != nil {
							return Snapshot{}, nil, e
						}
						b, e := json.Marshal(res)
						candidate := spatialWithDomain(v, next)
						candidate.Representation = RepresentationFingerprint{}
						return candidate, b, e
					})
					if e != nil || rec.Revision != expected.Revision || !bytes.Equal(rec.Response, wantResponse) {
						t.Fatal("harvest commit", rec, e)
					}
				})
				fresh, e := writer.GetFarm(ctx, current.OwnerID, current.FarmID)
				if e != nil {
					t.Fatal(e)
				}
				maiS5AssertCanonical(t, expected, fresh)
				maiS5AssertCurrentProof(t, ctx, writer, fresh, true)
				if fresh.Representation == current.Representation {
					t.Fatal("proof did not change after harvest")
				}
				replay, e := writer.Apply(ctx, current.OwnerID, current.FarmID, id, current.Revision, h, func(Snapshot) (Snapshot, []byte, error) { return Snapshot{}, nil, errors.New("replay called mutator") })
				if e != nil || !replay.Replayed || !bytes.Equal(replay.Response, wantResponse) {
					t.Fatal("exact receipt replay", e)
				}
				current = fresh
				t.Logf("actual barrier %s: old coherent, fresh revision=%d wheat=%d", needle, current.Revision, 100*(i+1))
			}
			other, e := writer.GetFarm(ctx, foreign.OwnerID, foreign.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			maiS5AssertCanonical(t, foreign, other)
			maiS5AssertCurrentProof(t, ctx, writer, other, false)
			if _, e = writer.GetOwnedFarmFingerprint(ctx, foreign.OwnerID, current.FarmID); !errors.Is(e, ErrForbidden) {
				t.Fatal("foreign proof accepted", e)
			}
			// Corrupt only the trusted SQL cursor of this disposable farm; payload
			// remains internally self-consistent but must fail the anchor validator.
			projectionExec(t, ctx, db, "UPDATE farms SET last_simulated_at=last_simulated_at+interval '1 second' WHERE farm_id=$1", current.FarmID)
			if _, e = writer.GetFarm(ctx, current.OwnerID, current.FarmID); !errors.Is(e, ErrUnavailable) {
				t.Fatal("anchor mismatch accepted", e)
			}
			if fp, e := writer.GetOwnedFarmFingerprint(ctx, current.OwnerID, current.FarmID); e == nil && fp.Representation == current.Representation {
				t.Fatal("cursor corruption reused prior proof")
			}

			ran := false
			if _, e = writer.Apply(ctx, current.OwnerID, current.FarmID, integrationID(899), current.Revision, integrationHash("corrupt-anchor"), func(v Snapshot) (Snapshot, []byte, error) { ran = true; return v, []byte("{}"), nil }); !errors.Is(e, ErrUnavailable) || ran {
				t.Fatal("mutated corrupt anchor", ran, e)
			}
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1", current.FarmID); n != 2 {
				t.Fatal("receipt count", n)
			}
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1 AND delta=100", current.FarmID); n != 2 {
				t.Fatal("ledger wheat count", n)
			}
			projectionExec(t, ctx, db, "UPDATE farms SET last_simulated_at=$1 WHERE farm_id=$2", current.LastSimulatedAt, current.FarmID)
			fresh, e := writer.GetFarm(ctx, current.OwnerID, current.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			maiS5AssertCanonical(t, current, fresh)
			maiS5AssertCurrentProof(t, ctx, writer, fresh, true)
			if fresh.Representation != current.Representation {
				t.Fatal("restored anchor changed proof")
			}
			// Same revision, duplicate aux member with unchanged other rows.
			// A fresh fingerprint can describe malformed bytes but must never
			// equal the prior validated descriptor; full view must fail.
			var aux []byte
			if e = db.QueryRowContext(ctx, "SELECT aux FROM farm_projections WHERE farm_id=$1", current.FarmID).Scan(&aux); e != nil {
				t.Fatal(e)
			}
			trimmed := bytes.TrimSpace(aux)
			if !bytes.Contains(trimmed, []byte(`"Minutes"`)) || trimmed[len(trimmed)-1] != '}' {
				t.Fatal("invalid test aux")
			}
			corrupt := append(bytes.Clone(trimmed[:len(trimmed)-1]), []byte(`,"Minutes":0}`)...)
			projectionExec(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", corrupt, current.FarmID)
			if fp, e := writer.GetOwnedFarmFingerprint(ctx, current.OwnerID, current.FarmID); e == nil && fp.Representation == current.Representation {
				t.Fatal("same revision corrupt aux reused proof")
			}
			if _, e = writer.GetFarm(ctx, current.OwnerID, current.FarmID); !errors.Is(e, ErrUnavailable) {
				t.Fatal("duplicate aux accepted", e)
			}
			projectionExec(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", aux, current.FarmID)
			fresh, e = writer.GetFarm(ctx, current.OwnerID, current.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			maiS5AssertCanonical(t, current, fresh)
			maiS5AssertCurrentProof(t, ctx, writer, fresh, true)
			if fresh.Representation != current.Representation {
				t.Fatal("restored aux changed proof")
			}
			if n := projectionCount(t, ctx, db, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1", current.FarmID); n != 2 {
				t.Fatal("read perturbed receipts", n)
			}
			t.Log("proof full/fast exact; same-revision cursor/duplicate aux invalidated prior proof; restore exact")
			t.Log("cursor anchor mismatch fails closed; fresh command not executed; two receipts and ledgers, foreign unchanged")
		})
	}
}

package farmservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	r "cozyfarm.local/golang/internal/world/river"
)

func sampleRepresentation(label string) storage.RepresentationFingerprint {
	return storage.RepresentationFingerprint{Layout: 2, Codec: 2, Framing: 1, Rows: 38, Size: 12345, Digest: sha256.Sum256([]byte(label))}
}

// The fake models a trusted coherent read of freshly framed storage rows,
// deliberately independent of canonical JSON hash/size. Actual PG row framing
// and coherent reads are the storage integration tests' separate responsibility.
func putRepresentation(t *testing.T, f *fingerprintRepo, who, id string, rep storage.RepresentationFingerprint) storage.Snapshot {
	t.Helper()
	v, err := f.fakeRepo.GetFarm(context.Background(), who, id)
	if err != nil {
		t.Fatal(err)
	}
	v.Representation = rep
	f.mu.Lock()
	f.farms[id] = cloneSnapshot(v)
	f.mu.Unlock()
	return v
}

func TestConditionalRepresentationHitAndFallback(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := conditionalFixture(t)
	rep := sampleRepresentation("actual rows")
	initial := putRepresentation(t, repo, owner, farmID, rep)
	putRepresentation(t, repo, stranger, strangerFarm, rep)
	calls := 0
	hook := func() { calls++ }
	token := issueTestView(t, s, owner, farmID)
	if s.views == nil {
		t.Fatal("no memo")
	}
	entry, ok := s.views.get(token)
	if !ok || entry.proof.key.representation != rep || entry.proof.key.size != 0 || entry.proof.key.digest != ([32]byte{}) {
		t.Fatal("mixed proof namespaces")
	}
	clock.Advance(10 * time.Second)
	for i := 0; i < 3; i++ {
		got, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, hook)
		if err != nil || !got.Unchanged || got.ViewToken != token || got.Snapshot.Data != nil || got.Snapshot.Representation != (storage.RepresentationFingerprint{}) || got.Snapshot.Revision != initial.Revision || !got.Snapshot.LastSimulatedAt.Equal(initial.LastSimulatedAt) || !got.ServerTime.Equal(clock.Now()) {
			t.Fatal("V2 hit", err)
		}
	}
	if repo.full.Load() != 1 || repo.meta.Load() != 3 || repo.commits != 0 || len(repo.receipts) != 0 || calls != 0 {
		t.Fatal("unchanged performed full read or write/hook")
	}
	stored, err := repo.fakeRepo.GetFarm(ctx, owner, farmID)
	if err != nil || !reflect.DeepEqual(stored, initial) {
		t.Fatal("unchanged altered checkpoint", err)
	}
	other, err := s.ReadConditional(ctx, stranger, strangerFarm, token, 1)
	if err != nil || other.Unchanged || other.Snapshot.OwnerID != stranger || s.IssueProjectedView(other) == token {
		t.Fatal("cross owner token honored", err)
	}
	if _, err = s.ReadConditional(ctx, stranger, farmID, token, 1); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("cross owner read", err)
	}
	repo.failMeta.Store(true)
	got, err := s.ReadConditional(ctx, owner, farmID, token, 1)
	if err != nil || got.Unchanged || !bytes.Equal(got.Snapshot.Data, initial.Data) || s.IssueProjectedView(got) != token {
		t.Fatal("metadata error fallback", err)
	}
	restart, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	got, err = restart.ReadConditional(ctx, owner, farmID, token, 1)
	if err != nil || got.Unchanged || restart.IssueProjectedView(got) == token {
		t.Fatal("restart accepted prior proof", err)
	}
	clock.Advance(-11 * time.Second)
	repo.failMeta.Store(false)
	if got, err = s.ReadConditional(ctx, owner, farmID, token, 1); !errors.Is(err, domain.ErrClockBackwards) || got.Unchanged {
		t.Fatal("rollback hidden", err)
	}
}

func TestConditionalRepresentationDriftAndMalformed(t *testing.T) {
	rep := sampleRepresentation("original rows")
	for _, tc := range []struct {
		name   string
		mutate func(*storage.RepresentationFingerprint)
		valid  bool
	}{
		{"digest", func(p *storage.RepresentationFingerprint) { p.Digest[0] ^= 1 }, true},
		{"row count", func(p *storage.RepresentationFingerprint) { p.Rows++ }, true},
		{"byte count", func(p *storage.RepresentationFingerprint) { p.Size++ }, true},
		{"codec marker", func(p *storage.RepresentationFingerprint) { p.Codec = 1 }, true},
		{"legacy marker", func(p *storage.RepresentationFingerprint) { *p = storage.RepresentationFingerprint{} }, true},
		{"partial layout zero", func(p *storage.RepresentationFingerprint) { p.Layout = 0 }, false},
		{"unknown layout", func(p *storage.RepresentationFingerprint) { p.Layout = 3 }, false},
		{"unknown codec", func(p *storage.RepresentationFingerprint) { p.Codec = 3 }, false},
		{"unknown framing", func(p *storage.RepresentationFingerprint) { p.Framing = 2 }, false},
		{"zero rows", func(p *storage.RepresentationFingerprint) { p.Rows = 0 }, false},
		{"large rows", func(p *storage.RepresentationFingerprint) { p.Rows = storage.MaxRepresentationRows + 1 }, false},
		{"zero size", func(p *storage.RepresentationFingerprint) { p.Size = 0 }, false},
		{"negative size", func(p *storage.RepresentationFingerprint) { p.Size = -1 }, false},
		{"large size", func(p *storage.RepresentationFingerprint) { p.Size = storage.MaxRepresentationBytes + 1 }, false},
		{"zero digest", func(p *storage.RepresentationFingerprint) { p.Digest = [32]byte{} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s, repo, _ := conditionalFixture(t)
			initial := putRepresentation(t, repo, owner, farmID, rep)
			putRepresentation(t, repo, stranger, strangerFarm, rep)
			lease, _ := openTest(t, s, owner, farmID, "one")
			other, _ := openTest(t, s, stranger, strangerFarm, "two")
			token := issueTestView(t, s, owner, farmID)
			move(t, s, lease, 1, protocol.DirectionRight, 2)
			changed := rep
			tc.mutate(&changed)
			putRepresentation(t, repo, owner, farmID, changed)
			out, err := s.ReadConditional(ctx, owner, farmID, token, 1)
			if err != nil || out.Unchanged || !bytes.Equal(out.Snapshot.Data, initial.Data) {
				t.Fatal("drift suppressed", err)
			}
			next := s.IssueProjectedView(out)
			if tc.valid {
				if !protocol.ValidFarmViewToken(next) || next == token {
					t.Fatal("new proof absent")
				}
			} else if next != "" {
				t.Fatal("malformed proof published")
			}
			if _, err = s.MovementPose(lease); !errors.Is(err, storage.ErrUnauthenticated) {
				t.Fatal("stale actor retained", err)
			}
			if _, err = s.MovementPose(other); err != nil {
				t.Fatal("unrelated actor revoked", err)
			}
			if repo.commits != 0 || len(repo.receipts) != 0 {
				t.Fatal("read mutated state")
			}
		})
	}
}

func TestConditionalRepresentationKnownDriftInLockedCallback(t *testing.T) {
	for _, kind := range []string{"changed", "missing", "malformed", "identical"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, repo, clock := conditionalFixture(t)
			rep := sampleRepresentation("before")
			initial := putRepresentation(t, repo, owner, farmID, rep)
			lease, _ := openTest(t, s, owner, farmID, "one")
			token := issueTestView(t, s, owner, farmID)
			moved := move(t, s, lease, 1, protocol.DirectionRight, 2)
			want := r.FarmTownGate().Center()
			if kind != "identical" {
				replace, err := domain.CheckpointPose(ctx, fromSnapshot(initial), want)
				if err != nil {
					t.Fatal(err)
				}
				initial.Data = replace.Data
			}
			switch kind {
			case "changed":
				initial.Representation = sampleRepresentation("actual locked changed rows")
			case "missing":
				initial.Representation = storage.RepresentationFingerprint{}
			case "malformed":
				initial.Representation.Framing = 0
			}
			s.repo = &lockedDriftRepo{fingerprintRepo: repo, replacement: initial}
			// Metadata failure still requires the full owned read, then checks it
			// again inside the owned lock before selecting actual RAM pose.
			repo.failMeta.Store(true)
			clock.Advance(time.Minute)
			calls := 0
			out, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, func() { calls++ })
			if err != nil || out.Unchanged || out.Snapshot.Revision != 1 || repo.commits != 1 || len(repo.receipts) != 1 || calls != 1 {
				t.Fatal("catchup failed", err, calls)
			}
			state, err := domain.Decode(fromSnapshot(out.Snapshot))
			if err != nil {
				t.Fatal(err)
			}
			if kind == "identical" {
				if state.Player.X != moved.X || state.Player.Y != moved.Y {
					t.Fatal("matching proof lost RAM pose")
				}
				if _, err = s.MovementPose(lease); err != nil {
					t.Fatal("matching proof revoked actor", err)
				}
			} else {
				if state.Player != want {
					t.Fatal("stale pose overwrote checkpoint")
				}
				if _, err = s.MovementPose(lease); !errors.Is(err, storage.ErrUnauthenticated) {
					t.Fatal("obsolete actor retained", err)
				}
			}
			// The fake commits the candidate directly rather than projecting real
			// storage rows. It must never receive the predecessor proof.
			if out.Snapshot.Representation != (storage.RepresentationFingerprint{}) {
				t.Fatal("candidate carried stale row proof")
			}
		})
	}
}

func TestConditionalRepresentationPrivateAndCandidateClear(t *testing.T) {
	rep := sampleRepresentation("private")
	rep.Rows = storage.MaxRepresentationRows
	rep.Size = storage.MaxRepresentationBytes
	if !rep.Valid() {
		t.Fatal("inclusive bounds")
	}
	snap := storage.Snapshot{Representation: rep}
	fp := storage.FarmFingerprint{Representation: rep}
	for _, v := range []any{snap, fp} {
		b, err := json.Marshal(v)
		if err != nil || bytes.Contains(b, []byte("Representation")) || bytes.Contains(b, []byte("Framing")) {
			t.Fatal("representation exposed", err)
		}
	}
	next := withFarm(snap, domain.Farm{})
	if next.Representation != (storage.RepresentationFingerprint{}) || snap.Representation != rep {
		t.Fatal("candidate proof not cleared")
	}
}

type conditionalCooldownRepo struct {
	*fingerprintRepo
	cooldown *cadenceFakeRepo
}

func (f *conditionalCooldownRepo) ApplyWithCooldown(ctx context.Context, who, id, req string, rev int64, hash [32]byte, p storage.CooldownPolicy, mutate storage.Mutator) (storage.Receipt, error) {
	return f.cooldown.ApplyWithCooldown(ctx, who, id, req, rev, hash, p, mutate)
}
func (f *conditionalCooldownRepo) NextActionNotBefore(ctx context.Context, who, id string) (time.Time, error) {
	return f.cooldown.NextActionNotBefore(ctx, who, id)
}

func TestConditionalRepresentationLeavesCooldownAndReceiptUntouched(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := conditionalFixture(t)
	initial := putRepresentation(t, repo, owner, farmID, sampleRepresentation("cooldown"))
	deadline := clock.Now().Add(45 * time.Second)
	saved := savedReceipt{hash: sha256.Sum256([]byte("past receipt")), receipt: storage.Receipt{RequestID: "past", BaseRevision: 0, Revision: 1, Response: []byte("{}")}}
	repo.receipts[farmID+"|past"] = saved
	// Model an existing committed receipt/deadline independently of current
	// row framing. This read must never consult/consume/extend either gate.
	cd := &cadenceFakeRepo{fakeRepo: repo.fakeRepo, deadlines: map[string]time.Time{farmID: deadline}}
	s.repo = &conditionalCooldownRepo{fingerprintRepo: repo, cooldown: cd}
	token := issueTestView(t, s, owner, farmID)
	clock.Advance(15 * time.Second)
	calls := 0
	out, err := s.ReadConditionalBeforeSync(ctx, owner, farmID, token, 1, func() { calls++ })
	if err != nil || !out.Unchanged || calls != 0 || cd.gateCalls != 0 || repo.commits != 0 || !cd.deadlines[farmID].Equal(deadline) || len(repo.receipts) != 1 || !reflect.DeepEqual(repo.receipts[farmID+"|past"], saved) {
		t.Fatal("hit altered recovery/receipt", err)
	}
	stored, err := repo.fakeRepo.GetFarm(ctx, owner, farmID)
	if err != nil || !reflect.DeepEqual(stored, initial) {
		t.Fatal("hit altered snapshot", err)
	}
}

func TestConditionalRepresentationLegacyToV2AndCorruptFallback(t *testing.T) {
	for _, kind := range []string{"legacy to V2", "V2 corrupt full fallback"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, repo, _ := conditionalFixture(t)
			rep := sampleRepresentation("V2")
			if kind != "legacy to V2" {
				putRepresentation(t, repo, owner, farmID, rep)
			}
			lease, _ := openTest(t, s, owner, farmID, "one")
			token := issueTestView(t, s, owner, farmID)
			raw := putRepresentation(t, repo, owner, farmID, sampleRepresentation("different rows"))
			repo.failMeta.Store(true)
			if kind == "V2 corrupt full fallback" {
				raw.Data = []byte("{")
				repo.mu.Lock()
				repo.farms[farmID] = cloneSnapshot(raw)
				repo.mu.Unlock()
			}
			out, err := s.ReadConditional(ctx, owner, farmID, token, 1)
			if kind == "legacy to V2" {
				if err != nil || out.Unchanged || s.IssueProjectedView(out) == token {
					t.Fatal("layout flip hidden", err)
				}
			} else if !errors.Is(err, domain.ErrSnapshot) || out.Unchanged || s.IssueProjectedView(out) != "" {
				t.Fatal("corrupt fallback hidden", err)
			}
			if _, err = s.MovementPose(lease); !errors.Is(err, storage.ErrUnauthenticated) {
				t.Fatal("obsolete actor not invalidated", err)
			}
		})
	}
}

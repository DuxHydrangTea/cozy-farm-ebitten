package farmservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

// This fake models the optional trusted repository contract and counts
// service calls. Actual CTE/row locks/DB validation have separate PG tests.
type cadenceProofRepo struct {
	*cadenceFakeRepo
	full, arms, probes int
	probeErr           error
}

func fakeCadenceRepresentation(data []byte) storage.RepresentationFingerprint {
	return storage.RepresentationFingerprint{Layout: 2, Codec: 2, Framing: 1, Rows: 45, Size: int64(len(data)) + 100, Digest: sha256.Sum256(data)}
}
func (r *cadenceProofRepo) Apply(ctx context.Context, owner, farm, request string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	r.full++
	return r.fakeRepo.Apply(ctx, owner, farm, request, rev, hash, mutate)
}
func (r *cadenceProofRepo) ApplyWithCooldown(ctx context.Context, owner, farm, request string, rev int64, hash [32]byte, p storage.CooldownPolicy, mutate storage.Mutator) (storage.Receipt, error) {
	r.arms++
	r.mu.Lock()
	wasV2 := r.farms[farm].Representation.Valid()
	r.mu.Unlock()
	rec, err := r.cadenceFakeRepo.ApplyWithCooldown(ctx, owner, farm, request, rev, hash, p, mutate)
	if err == nil && !rec.Replayed && wasV2 {
		r.mu.Lock()
		s := r.farms[farm]
		if s.Representation != (storage.RepresentationFingerprint{}) {
			r.mu.Unlock()
			panic("candidate inherited predecessor proof")
		}
		// Simulate newly persisted layout-2 rows; only a new full read may
		// observe this proof, never the service's candidate.
		s.Representation = fakeCadenceRepresentation(s.Data)
		r.farms[farm] = s
		r.mu.Unlock()
	}
	return rec, err
}
func (r *cadenceProofRepo) ProbePendingReceipt(ctx context.Context, owner, farm, request string, rev int64, hash [32]byte, fp storage.FarmFingerprint) (storage.Receipt, bool, error) {
	r.probes++
	if r.probeErr != nil {
		return storage.Receipt{}, false, r.probeErr
	}
	if err := ctx.Err(); err != nil {
		return storage.Receipt{}, false, err
	}
	rec, err := r.fakeRepo.Apply(ctx, owner, farm, request, rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		if !fp.Representation.Valid() || fp.Representation != before.Representation || fp.OwnerID != before.OwnerID || fp.FarmID != before.FarmID || fp.SchemaVersion != before.SchemaVersion || fp.Revision != before.Revision || !fp.LastSimulatedAt.Equal(before.LastSimulatedAt) {
			return storage.Snapshot{}, nil, storage.ErrRepresentationDrift
		}
		return storage.Snapshot{}, nil, errProbeOnly
	})
	if errors.Is(err, errProbeOnly) {
		return storage.Receipt{}, true, nil
	}
	return rec, false, err
}

func cadenceProofFixture(t *testing.T, v2 bool) (*Service, *cadenceProofRepo, *realtime.FakeClock) {
	t.Helper()
	_, base, clock := testCadence(t, nil)
	repo := &cadenceProofRepo{cadenceFakeRepo: base}
	if v2 {
		for id, v := range base.farms {
			v.Representation = fakeCadenceRepresentation(v.Data)
			base.farms[id] = v
		}
	}
	s, err := NewWithCadence(repo, clock, CadenceOptions{MonotonicNow: clock.Now, ImpactGate: func(_ context.Context, _, _, _ string, run func() error) error { return run() }})
	if err != nil {
		t.Fatal(err)
	}
	return s, repo, clock
}

func pendingWitness(t *testing.T, s *Service, l MovementLease) cadenceProof {
	t.Helper()
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.movement.release(l.farm, e)
	if e.actor == nil || e.actor.pending == nil || e.actor.lease != l {
		t.Fatal("pending missing")
	}
	return e.actor.pending.proof
}
func tamperCadenceSnapshot(t *testing.T, repo *cadenceProofRepo, mutate func(*storage.Snapshot)) {
	t.Helper()
	repo.mu.Lock()
	defer repo.mu.Unlock()
	v := cloneSnapshot(repo.farms[farmID])
	mutate(&v)
	repo.farms[farmID] = v
}

func TestPendingProofLiveOnlyNoWritesAndWeakPublish(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := cadenceProofFixture(t, true)
	l, _ := openTest(t, s, owner, farmID, "a")
	req := toolReq(100, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	p := pendingWitness(t, s, l)
	if !p.valid() || repo.arms != 1 || repo.full != 0 || repo.probes != 0 {
		t.Fatal("ARM did not bind full validation")
	}
	armTest(t, s, l, req)
	if pendingWitness(t, s, l) != p {
		t.Fatal("duplicate rebound proof")
	}
	if _, err := s.StatusAction(ctx, owner, farmID, "other", MovementLease{}, req); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("old session leaked pending", err)
	}
	if repo.full != 1 || repo.probes != 0 {
		t.Fatal("wrong lease used fast path")
	}
	releaseTest(t, s, l, req)
	out, err := s.StatusAction(ctx, owner, farmID, "a", l, req)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionScheduled || repo.probes != 2 || repo.full != 1 {
		t.Fatal("live probe not used", err)
	}
	out, err = s.CancelAction(ctx, owner, farmID, "a", l, req)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled || repo.probes != 3 || repo.commits != 0 || len(repo.receipts) != 0 || len(repo.deadlines) != 0 {
		t.Fatal("cancel changed durable state", err)
	}
	req = toolReq(101, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	releaseTest(t, s, l, req)
	i, _ := domain.PrepareToolIntent(req)
	clock.Advance(i.ImpactDelay())
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil || repo.commits != 1 || repo.arms != 4 {
		t.Fatal("impact must use full apply", done, repo.arms)
	}
	// Candidate publication does not invent a representation. Reorder the
	// canonical JSON to model hybrid Join; typed durable equality is stable.
	e, err := s.movement.acquire(farmID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if e.actor.viewProof.valid() {
		t.Fatal("candidate got projected row proof")
	}
	s.movement.release(farmID, e)
	tamperCadenceSnapshot(t, repo, func(v *storage.Snapshot) {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(v.Data, &fields); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		v.Data = b
		v.Representation = fakeCadenceRepresentation(b)
	})
	clock.Advance(i.Recovery())
	next := toolReq(102, 1, "water", `{"row":59,"col":94}`)
	armTest(t, s, l, next)
	if !pendingWitness(t, s, l).valid() {
		t.Fatal("weak verified publish did not acquire proof")
	}
	releaseTest(t, s, l, next)
	out, err = s.StatusAction(ctx, owner, farmID, "a", l, next)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionScheduled {
		t.Fatal("reordered JSON invalidated strong state", err)
	}
	out, err = s.StatusAction(ctx, owner, farmID, "old", MovementLease{}, req)
	if err != nil || out.Receipt == nil || !out.Receipt.Replayed || !bytes.Equal(out.Receipt.Response, done[0].Receipt.Response) {
		t.Fatal("receipt not account scoped", err)
	}
}
func TestPendingProofDefiniteDriftAndTransient(t *testing.T) {
	for _, stage := range []string{"arm", "repeat arm", "release", "status", "cancel", "impact", "transient", "canceled context", "legacy"} {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			s, repo, clock := cadenceProofFixture(t, stage != "legacy")
			l, _ := openTest(t, s, owner, farmID, "a")
			other, _ := openTest(t, s, stranger, strangerFarm, "b")
			req := toolReq(201, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
			if stage != "arm" {
				armTest(t, s, l, req)
			}
			if stage == "impact" {
				releaseTest(t, s, l, req)
			}
			if stage != "transient" && stage != "canceled context" && stage != "legacy" {
				tamperCadenceSnapshot(t, repo, func(v *storage.Snapshot) { v.Representation.Digest[0] ^= 1 })
			}
			var out ActionOutcome
			var err error
			switch stage {
			case "arm", "repeat arm":
				out, err = s.ArmAction(ctx, owner, farmID, "a", l, req)
			case "release":
				out, err = s.ReleaseAction(ctx, owner, farmID, "a", l, req)
			case "status":
				out, err = s.StatusAction(ctx, owner, farmID, "a", l, req)
			case "cancel":
				out, err = s.CancelAction(ctx, owner, farmID, "a", l, req)
			case "impact":
				i, _ := domain.PrepareToolIntent(req)
				clock.Advance(i.ImpactDelay())
				done := s.RunDueActions(ctx, 1)
				if len(done) != 1 || done[0].Receipt != nil {
					t.Fatal("drift impact unexpectedly resolved", done)
				}
				err = done[0].Err
			case "transient":
				repo.probeErr = storage.ErrUnavailable
				out, err = s.ReleaseAction(ctx, owner, farmID, "a", l, req)
				if !errors.Is(err, storage.ErrUnavailable) || out.Ack != nil {
					t.Fatal("fabricated transient release", err)
				}
				repo.probeErr = nil
				out, err = s.StatusAction(ctx, owner, farmID, "a", l, req)
				if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionArmed {
					t.Fatal("transient retired pending", err)
				}
				return
			case "canceled context":
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				out, err = s.CancelAction(canceled, owner, farmID, "a", l, req)
				if !errors.Is(err, context.Canceled) || out.Ack != nil {
					t.Fatal("fabricated canceled result", err)
				}
				out, err = s.StatusAction(ctx, owner, farmID, "a", l, req)
				if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionArmed {
					t.Fatal("canceled request retired pending", err)
				}
				return
			case "legacy":
				releaseTest(t, s, l, req)
				if repo.probes != 0 || repo.full != 1 || pendingWitness(t, s, l).valid() {
					t.Fatal("V1 used optimization")
				}
				return
			}
			if !errors.Is(err, storage.ErrRepresentationDrift) || out.Ack != nil || out.Receipt != nil || repo.commits != 0 || len(repo.receipts) != 0 || len(repo.deadlines) != 0 {
				t.Fatal("definite drift didn't fail closed", err)
			}
			if _, err = s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
				t.Fatal("stale actor retained", err)
			}
			if _, err = s.MovementPose(other); err != nil {
				t.Fatal("unrelated actor revoked", err)
			}
		})
	}
}

func TestPendingProofWeakActorRejectsSemanticDriftAndNoPromotion(t *testing.T) {
	ctx := context.Background()
	t.Run("postcommit durable semantic drift", func(t *testing.T) {
		s, repo, clock := cadenceProofFixture(t, true)
		l, _ := openTest(t, s, owner, farmID, "a")
		req := toolReq(401, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
		armTest(t, s, l, req)
		releaseTest(t, s, l, req)
		i, _ := domain.PrepareToolIntent(req)
		clock.Advance(i.ImpactDelay())
		done := s.RunDueActions(ctx, 1)
		if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
			t.Fatal("fixture impact", done)
		}
		clock.Advance(i.Recovery())
		tamperCadenceSnapshot(t, repo, func(v *storage.Snapshot) {
			state, err := domain.Decode(fromSnapshot(*v))
			if err != nil {
				t.Fatal(err)
			}
			state.Coins++
			data, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			v.Data = data
			v.Representation = fakeCadenceRepresentation(data)
		})
		next := toolReq(402, 1, "water", `{"row":59,"col":94}`)
		out, err := s.ArmAction(ctx, owner, farmID, "a", l, next)
		if !errors.Is(err, storage.ErrRepresentationDrift) || out.Ack != nil || repo.commits != 1 {
			t.Fatal("weak actor stale view armed", err)
		}
		if _, err = s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
			t.Fatal("weak stale actor retained", err)
		}
	})
	t.Run("unproven existing pending stays full", func(t *testing.T) {
		s, repo, _ := cadenceProofFixture(t, false)
		l, _ := openTest(t, s, owner, farmID, "a")
		req := toolReq(403, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
		armTest(t, s, l, req)
		if pendingWitness(t, s, l).valid() {
			t.Fatal("legacy fabricated proof")
		}
		tamperCadenceSnapshot(t, repo, func(v *storage.Snapshot) { v.Representation = fakeCadenceRepresentation(v.Data) })
		armTest(t, s, l, req)
		if pendingWitness(t, s, l).valid() {
			t.Fatal("duplicate ARM promoted unproven pending")
		}
		releaseTest(t, s, l, req)
		if repo.probes != 0 || repo.full != 1 || repo.commits != 0 {
			t.Fatal("unproven pending used fast path")
		}
	})
}

func TestPendingProofProjectedProvenanceAndRegistry(t *testing.T) {
	ctx := context.Background()
	t.Run("postcommit projected to legacy marker drift", func(t *testing.T) {
		s, repo, clock := cadenceProofFixture(t, true)
		l, _ := openTest(t, s, owner, farmID, "a")
		req := toolReq(411, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
		armTest(t, s, l, req)
		releaseTest(t, s, l, req)
		i, _ := domain.PrepareToolIntent(req)
		clock.Advance(i.ImpactDelay())
		done := s.RunDueActions(ctx, 1)
		if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
			t.Fatal("fixture impact", done)
		}
		clock.Advance(i.Recovery())
		tamperCadenceSnapshot(t, repo, func(v *storage.Snapshot) { v.Representation = storage.RepresentationFingerprint{} })
		next := toolReq(412, 1, "water", `{"row":59,"col":94}`)
		out, err := s.ArmAction(ctx, owner, farmID, "a", l, next)
		if !errors.Is(err, storage.ErrRepresentationDrift) || out.Ack != nil || repo.commits != 1 {
			t.Fatal("known projected actor downgraded", err)
		}
		if _, err = s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
			t.Fatal("marker drift actor retained", err)
		}
	})
	t.Run("pending prior registry cannot rebind", func(t *testing.T) {
		s, repo, _ := cadenceProofFixture(t, true)
		l, _ := openTest(t, s, owner, farmID, "a")
		req := toolReq(413, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
		armTest(t, s, l, req)
		old := rc.Active()
		// Activate is a startup operation, not supported during gameplay;
		// simulate that invalid change using only the same validated registry.
		if err := rc.Activate(old); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := rc.Activate(old); err != nil {
				t.Error(err)
			}
		}()
		if rc.Active() == old {
			t.Fatal("registry identity did not change")
		}
		out, err := s.ReleaseAction(ctx, owner, farmID, "a", l, req)
		if !errors.Is(err, storage.ErrRepresentationDrift) || out.Ack != nil || repo.commits != 0 || repo.probes != 0 || repo.full != 1 {
			t.Fatal("old registry accepted/optimized", err)
		}
	})
}

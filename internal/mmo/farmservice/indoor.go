package farmservice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
)

// ReadCommitted returns a verified owned durable checkpoint without advancing
// server time or consulting any RAM actor. Used to reconcile indoor collision,
// or for read-only disconnected/alternate-session views.
func (s *Service) ReadCommitted(ctx context.Context, owner, farm string) (ReadResult, error) {
	e, err := s.movement.acquire(farm, true, true)
	if err != nil {
		return ReadResult{}, err
	}
	defer s.movement.release(farm, e)
	snap, err := s.repo.GetFarm(ctx, owner, farm)
	if err != nil {
		return ReadResult{}, err
	}
	if snap.OwnerID != owner || snap.FarmID != farm {
		return ReadResult{}, storage.ErrForbidden
	}
	if snap.Revision < 0 {
		return ReadResult{}, domain.ErrSnapshot
	}
	if _, err = domain.Decode(fromSnapshot(snap)); err != nil {
		return ReadResult{}, err
	}
	return ReadResult{Snapshot: snap, ServerTime: s.clock.Now().UTC()}, nil
}

// EnterIndoorAtDoor consumes exactly the live farm lease after a verified
// private CAS. Account-mode gate must surround this call and actor publication.
// No indoor actor or visit is persisted; failure after a possible commit
// retires unsafe RAM state and the next farm connection opens the checkpoint.
func (s *Service) EnterIndoorAtDoor(ctx context.Context, l MovementLease, expected int64) (domain.IndoorAnchor, int64, error) {
	var zero domain.IndoorAnchor
	e, err := s.movement.acquire(l.farm, false, true)
	if err != nil {
		return zero, 0, err
	}
	defer s.movement.release(l.farm, e)
	if !e.matches(l, s.movement.tick.Load()) {
		return zero, 0, storage.ErrUnauthenticated
	}
	a := e.actor
	if a.suspended {
		return zero, 0, storage.ErrUnavailable
	}
	if expected != a.rev || expected < 0 || expected == math.MaxInt64 {
		return zero, 0, storage.ErrStaleRevision
	}
	if s.CadenceEnabled() {
		if err = a.observeCadence(s.cadence.now()); err != nil {
			return zero, 0, err
		}
		if a.pending != nil {
			return zero, 0, ErrActionBusy
		}
	}
	preview := *a.view
	preview.Player = a.pos
	if !preview.NearInteriorEntrance() {
		return zero, 0, domain.ErrInvalidAction
	}
	a.stop()
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return zero, 0, storage.ErrUnavailable
	}
	id := internalPosePrefix + "indoor:" + hex.EncodeToString(nonce[:])
	hash := sha256.Sum256([]byte(id))
	observed := s.clock.Now().UTC()
	staged := false
	rec, err := s.repo.Apply(ctx, l.owner, l.farm, id, expected, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		if before.OwnerID != l.owner || before.FarmID != l.farm {
			return storage.Snapshot{}, nil, storage.ErrForbidden
		}
		entry, err := domain.StageIndoorEnter(ctx, fromSnapshot(before), observed, a.pos)
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		staged = true
		return withFarm(before, entry.Farm), []byte(`{"entered":true}`), nil
	})
	if err != nil {
		// A callback which never produced a candidate cannot commit. Stale
		// CAS invalidates obsolete geometry; uncertain post-candidate outcome
		// retires rather than allowing automatic dirty checkpoint overwrite.
		if staged || errors.Is(err, storage.ErrStaleRevision) || errors.Is(err, storage.ErrRequestConflict) {
			e.actor = nil
		}
		return zero, 0, err
	}
	e.actor = nil
	if !staged || rec.Replayed || rec.Revision != expected+1 {
		return zero, 0, storage.ErrUnavailable
	}
	snap, err := s.repo.GetFarm(ctx, l.owner, l.farm)
	if err != nil {
		return zero, 0, err
	}
	if snap.OwnerID != l.owner || snap.FarmID != l.farm || snap.Revision != rec.Revision {
		return zero, 0, storage.ErrStaleRevision
	}
	anchor, err := domain.LoadIndoorAnchor(fromSnapshot(snap))
	if err != nil || anchor.Exterior() != a.pos {
		return zero, 0, storage.ErrUnavailable
	}
	return anchor, snap.Revision, nil
}

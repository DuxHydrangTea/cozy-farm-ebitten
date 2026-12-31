package domain

import (
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// townFishingProjection remains strictly runtime-only. The closure is scoped
// to the one State owned by the attempt; it validates exact pose/visit before
// restoring the durable gate. Reprojection must reuse this State pointer to
// preserve River's private fishing authority.
type townFishingProjection struct {
	pose    TownCommandPose
	restore func() error
	visit   r.TownVisit
	version int
}

func (t *townFishingProjection) project(s *r.State) error {
	if t == nil || t.restore != nil {
		return ErrFishingLease
	}
	restore, err := projectTown(s, t.pose)
	if err != nil {
		return err
	}
	t.restore = restore
	t.visit = *s.TownVisit
	t.version = s.Version
	return nil
}

// Check the immutable projected location even when this server tick does
// not cross a UTC second (and therefore would not need restoration).
func (t *townFishingProjection) valid(s *r.State) bool {
	return t != nil && t.restore != nil && s != nil && s.InTown() && !s.InInterior() &&
		s.TownVisit != nil && *s.TownVisit == t.visit && s.Player == t.pose.Position && s.Version == t.version
}

func (t *townFishingProjection) restoreFarm() error {
	if t == nil || t.restore == nil {
		return ErrFishingLease
	}
	restore := t.restore
	t.restore = nil
	return restore()
}
func townFishingFacing(p TownCommandPose) (r.FishingFacing, bool) {
	if !p.Facing.IsMoving() {
		return 0, false
	}
	switch p.Facing.CardinalFacing() {
	case protocol.DirectionUp:
		return r.FishNorth, true
	case protocol.DirectionRight:
		return r.FishEast, true
	case protocol.DirectionDown:
		return r.FishSouth, true
	case protocol.DirectionLeft:
		return r.FishWest, true
	default:
		return 0, false
	}
}

// StageFishingTownIntroduce must receive the live server-owned scene pose
// under the authenticated room lease/mode gate. The provided private farm
// snapshot remains at its exact real gate, never persists TownVisit/remote
// player coordinates. CAS the candidate and immutable receipt together.
func StageFishingTownIntroduce(ctx context.Context, f Farm, observed time.Time, pose TownCommandPose, intent FishingIntent) (Farm, FishingOutcome, error) {
	facing, ok := townFishingFacing(pose)
	if !ok || intent.Action != FishingIntroduce || !validFishingIntent(intent) {
		return Farm{}, FishingOutcome{}, ErrInvalidAction
	}
	s, err := fishState(ctx, f, observed)
	if err != nil {
		return Farm{}, FishingOutcome{}, err
	}
	t := &townFishingProjection{pose: pose}
	if err = t.project(s); err != nil {
		return Farm{}, FishingOutcome{}, err
	}
	return stageFishingIntroduction(ctx, s, facing, t.restoreFarm)
}

// StageFishingTownStart opens a transient pond projection from the verified
// server pose. Like StageFishingStart, returns an inactive runtime and the
// private-farm candidate with the consumed serial. Caller must commit exact
// owner/farm/revision before Activate and cancel if mode/pose/lease changes.
func StageFishingTownStart(ctx context.Context, f Farm, observed time.Time, pose TownCommandPose, mode r.FishingMode, generation uint64, expectedRevision int64) (Farm, *FishingRuntime, error) {
	facing, ok := townFishingFacing(pose)
	if !ok || !validFishingStart(mode, generation, expectedRevision) {
		return Farm{}, nil, ErrInvalidAction
	}
	s, err := fishState(ctx, f, observed)
	if err != nil {
		return Farm{}, nil, err
	}
	t := &townFishingProjection{pose: pose}
	if err = t.project(s); err != nil {
		return Farm{}, nil, err
	}
	return stageFishingStartState(ctx, s, facing, mode, generation, expectedRevision, t)
}

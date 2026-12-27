package domain

import (
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// IndoorAnchor is a private server projection of a validated initialized
// farmhouse, not a client room selection. Its exterior position must be the
// exact checkpoint at the actual authored door. Only a verified committed
// snapshot may be used by the transport to publish or replace a live actor.
type IndoorAnchor struct {
	exterior world.Vec
	geometry *r.IndoorGeometry
}

func (a IndoorAnchor) Ready() bool                 { return a.geometry != nil && a.geometry.Ready() }
func (a IndoorAnchor) Exterior() world.Vec         { return a.exterior }
func (a IndoorAnchor) Geometry() *r.IndoorGeometry { return a.geometry }
func (a IndoorAnchor) SameDoor(b IndoorAnchor) bool {
	return a.Ready() && b.Ready() && a.exterior == b.exterior && a.geometry.RoomID() == b.geometry.RoomID()
}
func (a IndoorAnchor) SameCheckpoint(b IndoorAnchor) bool {
	return a.SameDoor(b) && a.geometry.SameLayout(b.geometry)
}

// IndoorEntry holds a detached candidate plus room collision. The repository
// must commit and verify Farm first; an uncommitted result is never a lease.
type IndoorEntry struct {
	Farm   Farm
	Anchor IndoorAnchor
}

func indoorAnchor(s *r.State) (IndoorAnchor, error) {
	if s == nil || s.InTown() || s.InInterior() || s.Interior == nil || !s.NearInteriorEntrance() || s.Routes() != "" {
		return IndoorAnchor{}, ErrInvalidAction
	}
	geometry, err := s.NewIndoorGeometry()
	if err != nil {
		return IndoorAnchor{}, ErrInvalidAction
	}
	return IndoorAnchor{exterior: s.Player, geometry: geometry}, nil
}

// LoadIndoorAnchor rebuilds collision only from a verified private farm
// checkpoint after an entry/furniture/CAS/read. Legacy persisted visits are
// rejected, not converted from client or stale snapshot coordinates.
func LoadIndoorAnchor(f Farm) (IndoorAnchor, error) {
	s, err := Decode(f)
	if err != nil {
		return IndoorAnchor{}, err
	}
	return indoorAnchor(s)
}

// StageIndoorEnter uses the exact live FARM feet supplied by the server's
// movement lease. Future transport locks that farm entry and account gate,
// checks its revision, and commits this candidate atomically before revoking
// the farm lease. The native action initializes starter furniture once.
// Visit never persists, and the precise outdoor doorstep is restored rather
// than replacing it with the offline canonical return anchor.
func StageIndoorEnter(ctx context.Context, f Farm, observed time.Time, exterior world.Vec) (IndoorEntry, error) {
	if err := ctx.Err(); err != nil {
		return IndoorEntry{}, err
	}
	if room := r.ActiveInteriorRoom(); room == nil || room.ID != r.MMOIndoorRoomID {
		return IndoorEntry{}, ErrInvalidAction
	}
	s, err := Decode(f)
	if err != nil {
		return IndoorEntry{}, err
	}
	if s.InTown() || s.InInterior() || !s.CommitFarmPose(exterior) || !s.NearInteriorEntrance() {
		return IndoorEntry{}, ErrInvalidAction
	}
	plan, err := s.Realtime.Plan(observed.UTC(), MaxSyncMinutes)
	if err != nil {
		return IndoorEntry{}, err
	}
	if plan.ClockBackwards {
		return IndoorEntry{}, ErrClockBackwards
	}
	if plan.RemainingMinutes != 0 {
		return IndoorEntry{}, ErrCatchupRequired
	}
	if plan.After != plan.Before {
		s, err = s.StageRealtimeChunk(plan)
		if err != nil {
			return IndoorEntry{}, err
		}
	}
	s.ObserveRealtimeUnix(s.Realtime.AppliedUnix)
	if s.Player != exterior || !s.NearInteriorEntrance() {
		return IndoorEntry{}, ErrInvalidAction
	}
	version := s.Version
	if !s.EnterInterior() || !s.InInterior() || s.InTown() || s.Interior == nil || s.Interior.Visit == nil || s.Version != version || !s.NearInteriorExit() {
		return IndoorEntry{}, ErrInvalidAction
	}
	// The native visit establishes verified starter stock/placements and the
	// canonical indoor spawn; only the temporary mode/feet are discarded.
	s.Interior.Visit = nil
	s.Player = exterior
	anchor, err := indoorAnchor(s)
	if err != nil {
		return IndoorEntry{}, err
	}
	committed, err := encode(ctx, s)
	if err != nil {
		return IndoorEntry{}, err
	}
	return IndoorEntry{Farm: committed, Anchor: anchor}, nil
}

// IndoorCommandPose is a trusted captured, frozen indoor actor position and
// its exact private exterior checkpoint. No field belongs to command JSON.
type IndoorCommandPose struct {
	Exterior world.Vec
	Position world.Vec
	Facing   protocol.Direction
}

// projectIndoor creates the native temporary interior mode on the detached
// already-settled farm. Native furniture tickets see the actual indoor feet;
// placement checks include all required routes. No town projection or
// uninitialized house may be substituted.
func projectIndoor(s *r.State, pose IndoorCommandPose) (func() error, error) {
	anchor, err := indoorAnchor(s)
	if err != nil || anchor.Exterior() != pose.Exterior || !validTownFacing(pose.Facing) || !anchor.Geometry().RoutesFrom(pose.Position) {
		return nil, ErrInvalidAction
	}
	version := s.Version
	if !s.EnterInterior() || !s.InInterior() || s.InTown() || s.Version != version {
		return nil, ErrInvalidAction
	}
	nativeReturn := s.Player
	house, room := s.Interior.HouseID, s.Interior.RoomID
	if !s.InteriorFits(pose.Position) {
		return nil, ErrInvalidAction
	}
	s.Interior.Visit.Position = pose.Position
	return func() error {
		if !s.InInterior() || s.InTown() || s.Interior.HouseID != house || s.Interior.RoomID != room || s.Version != version || s.Player != nativeReturn || s.InteriorPosition() != pose.Position {
			return ErrInvalidAction
		}
		// Validate the NEW geometry at the exact frozen actor feet, not only
		// the door/spawn. This covers every authored interaction and route.
		geometry, e := s.NewIndoorGeometry()
		if e != nil || !geometry.RoutesFrom(pose.Position) {
			return ErrInvalidAction
		}
		s.Interior.Visit = nil
		s.Player = pose.Exterior
		if _, e = indoorAnchor(s); e != nil {
			return e
		}
		return nil
	}, nil
}

// VerifyIndoorExit is a read-only native exit witness against the current
// verified durable farm. The server still must recheck the exact indoor
// lease/generation/revision under its account gate before removing it.
// It never moves the persisted farm or serializes the interior visit.
func VerifyIndoorExit(ctx context.Context, f Farm, pose IndoorCommandPose) (world.Vec, error) {
	if err := ctx.Err(); err != nil {
		return world.Vec{}, err
	}
	s, err := Decode(f)
	if err != nil {
		return world.Vec{}, err
	}
	if _, err = projectIndoor(s, pose); err != nil {
		return world.Vec{}, err
	}
	version := s.Version
	if !s.NearInteriorExit() || !s.LeaveInterior() || s.InInterior() || s.InTown() || s.Version != version {
		return world.Vec{}, ErrInvalidAction
	}
	s.Player = pose.Exterior
	if _, err = indoorAnchor(s); err != nil {
		return world.Vec{}, err
	}
	if err = s.Validate(); err != nil {
		return world.Vec{}, ErrInvalidAction
	}
	return pose.Exterior, nil
}

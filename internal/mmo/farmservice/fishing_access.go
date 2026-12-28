package farmservice

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
)

// FishingMovementAccess is a server-only, short-lived witness. The caller
// holds the account gate; this adapter holds only the exact farm entry lock
// for run, including an eventual storage Apply. No global registry lock or
// room lock is held across IO. A missing/invalid lease is a nil Pose, allowing
// the controller to look up owner-scoped receipts before mode admission.
type FishingMovementAccess struct {
	Pose       *FarmPose
	NoActor    bool
	Publish    func(storage.Snapshot)
	Invalidate func()
	StillValid func() bool
}

func (s *Service) WithFishingMovement(owner, farm, session string, lease *MovementLease, run func(FishingMovementAccess) error) error {
	if run == nil {
		return storage.ErrInvalid
	}
	e, err := s.movement.acquire(farm, true, true)
	if err != nil {
		return err
	}
	defer s.movement.release(farm, e)
	a := e.actor
	out := FishingMovementAccess{StillValid: func() bool {
		return lease != nil && e.actor != nil && e.matches(*lease, s.movement.tick.Load()) && !e.actor.suspended && e.actor.direction == protocol.DirectionStop && !e.actor.moving
	}, NoActor: a == nil, Publish: func(v storage.Snapshot) { e.publish(v, v.Revision) }, Invalidate: func() {
		if e.actor != nil && e.actor.lease.owner == owner {
			e.actor.suspend()
		}
	}}
	if a != nil && lease != nil && samePrincipal(*lease, owner, farm, session) && e.matches(*lease, s.movement.tick.Load()) && !a.suspended && a.direction == protocol.DirectionStop && !a.moving && a.pending == nil && (!s.CadenceEnabled() || !a.busyAt(s.cadence.now())) {
		v := a.pose(s.movement.tick.Load())
		out.Pose = &v
	}
	return run(out)
}

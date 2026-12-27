package town

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// Generation is a correlation value, not a capability: all operations still
// use the exact private Lease stored in the server socket.
func (l Lease) Generation() uint64 { return l.generation }

// FishingPose accepts only a genuinely stationary connected actor, not one
// whose direction is held against a wall. Caller holds account gate and all
// transport movement inputs use that gate, so ticks cannot move this actor
// during the subsequent short IO transaction. Never hold the room lock then.
func (s *Service) FishingPose(l Lease) (world.Vec, protocol.Direction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, e := s.leaseActor(l)
	if e != nil {
		return world.Vec{}, protocol.DirectionStop, e
	}
	if s.tick-a.lastTouch >= ConnectionTimeoutTicks || a.direction != protocol.DirectionStop || a.motion != protocol.MotionIdle || !finite(a.pos) || s.nav == nil || !s.nav.Fits(a.pos) {
		return world.Vec{}, protocol.DirectionStop, protocol.ErrorFor(protocol.CodeForbidden)
	}
	return a.pos, a.facing, nil
}

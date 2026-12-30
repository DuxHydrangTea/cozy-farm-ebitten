package auth

import (
	"context"
	"crypto/sha256"
)

// Only the exact verified persisted session gets a turn. Idle entries are
// removed; waiting on a turn observes cancellation without holding turnMu.
type sessionTurn struct {
	token chan struct{}
	refs  int
}

func (s *Service) acquireSession(ctx context.Context, id string) (func(), bool) {
	if id == "" || ctx.Err() != nil {
		return nil, false
	}
	s.turnMu.Lock()
	turn := s.turns[id]
	if turn == nil {
		turn = &sessionTurn{token: make(chan struct{}, 1)}
		s.turns[id] = turn
	}
	turn.refs++
	s.turnMu.Unlock()
	drop := func() {
		s.turnMu.Lock()
		turn.refs--
		if turn.refs == 0 {
			delete(s.turns, id)
		}
		s.turnMu.Unlock()
	}
	select {
	case turn.token <- struct{}{}:
		if ctx.Err() != nil {
			<-turn.token
			drop()
			return nil, false
		}
		return func() { <-turn.token; drop() }, true
	case <-ctx.Done():
		drop()
		return nil, false
	}
}

// Reserve the prospective digest before persistence so concurrent issuance
// cannot collide or consume a refresh credential before detecting collision.
// Reservations have their own fixed bound and are removed on every exit.
func (s *Service) reserveGrant(digest [sha256.Size]byte) bool {
	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	if _, ok := s.grants[digest]; ok {
		return false
	}
	if _, ok := s.reserved[digest]; ok || len(s.reserved) >= s.opts.MaxAccessGrants {
		return false
	}
	s.reserved[digest] = struct{}{}
	return true
}
func (s *Service) unreserveGrant(digest [sha256.Size]byte) {
	s.grantMu.Lock()
	delete(s.reserved, digest)
	s.grantMu.Unlock()
}
func (s *Service) grantSession(digest [sha256.Size]byte) (string, bool) {
	s.grantMu.RLock()
	g, ok := s.grants[digest]
	s.grantMu.RUnlock()
	return g.identity.SessionID, ok
}
func (s *Service) invalidateGrant(digest [sha256.Size]byte, expected accessGrant) {
	s.grantMu.Lock()
	if current, ok := s.grants[digest]; ok && current == expected {
		delete(s.grants, digest)
	}
	s.grantMu.Unlock()
}

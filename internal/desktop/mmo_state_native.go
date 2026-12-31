//go:build !js

package desktop

import "time"

// Return true only on entry. Repeated observations of the same failure
// must not restart backoff or close a newly established socket.
func (r *mmoAutoRecovery) enter(kind string, now time.Time) bool {
	if r.active && r.kind == kind {
		return false
	}
	r.active = true
	r.kind = kind
	r.attempts = 0
	r.next = now.Add(mmoRecoveryDelay(r.owner, r.epoch, 0))
	return true
}

func (r *mmoAutoRecovery) ready(now time.Time, waiting bool) bool {
	if waiting {
		return false
	}
	if r.next.IsZero() {
		r.next = now.Add(mmoRecoveryDelay(r.owner, r.epoch, r.attempts))
		return false
	}
	return !now.Before(r.next)
}

// Mode handoffs are deliberately not playable locations. Connection recovery
// is orthogonal: it must not erase the location being recovered.
type mmoLocation uint8

const (
	locationTransition mmoLocation = iota
	locationFarm
	locationTown
	locationIndoor
)

func (g *mmoPlayerController) location() mmoLocation {
	switch {
	case g.indoor.mode == "room" && g.town.mode == "":
		return locationIndoor
	case g.town.mode == "town" && g.indoor.mode == "":
		return locationTown
	case g.town.mode == "" && g.indoor.mode == "":
		return locationFarm
	default:
		return locationTransition
	}
}

package river

import rc "cozyfarm.local/golang/content/river"

// MMO has no renderer/camera in the transaction. A ceremony can only be
// acknowledged at the real, collision-reachable board approach.
func (s *State) AtGardenCeremony() bool {
	if s == nil || s.InInterior() || s.gardenLocation() != GardenOK {
		return false
	}
	landmark, approach, ok := rc.CommunityGardenLandmark(&rc.Active().Town)
	return ok && landmark.Cell == ([2]int{4, 44}) && approach == ([2]int{4, 43}) && townNear(s.Player, townCell(approach).Center())
}

// A server-side greeting must use an exact real actor. Counter introductions
// use the same authoritative clock as gifts, rather than the old UI subtick 0.
func (s *State) GreetExactResidentAt(id string, clock TownPoseTime) (bool, bool) {
	if s == nil || s.InInterior() || !s.InTown() || id == "" {
		return false, false
	}
	if s.NearbyResidentGreetingAt(clock) == id {
		actual, first := s.GreetResidentAt(clock)
		return actual == id, first
	}
	if s.nearbyCounterResident() != id || s.NearbyAffinityResidentAt(clock) != id {
		return false, false
	}
	first := s.recordResidentMeeting(id)
	s.recordAffinityTalk(id)
	return true, first
}

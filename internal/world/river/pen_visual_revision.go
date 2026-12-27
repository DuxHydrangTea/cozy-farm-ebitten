package river

// PenVisualRevision is an opaque comparable key for visual-only projections.
// Reading it never synchronizes the layout or starts a transaction session.
type PenVisualRevision struct {
	structure, layout, session, layoutEpoch uint64
}

// PenVisualRevision reads both completed structure and occupancy revisions,
// and the existing load session. In particular a Standard-only scene may
// have no pen session yet; rendering must not create one.
func (s *State) PenVisualRevision() PenVisualRevision {
	if s == nil {
		return PenVisualRevision{}
	}
	return PenVisualRevision{s.structureEpoch, s.penLayout.revision, s.penLayout.session, s.penLayout.epoch}
}

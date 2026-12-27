package river

// FenceGateEnds returns the N/E/S/W mask of fence arms ending beside a
// gate that does not hinge onto that arm. The existing joined-fence collision
// deliberately still reaches the cell boundary, so the renderer should finish
// the arm with a post inside the fence cell rather than show an uncapped beam.
// Empty neighbors and the supported side of a gate need no extra cap.
func (s *State) FenceGateEnds(p Cell) uint8 {
	var ends uint8
	for i, d := range [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
		q := p.Add(d.Row, d.Col)
		j := s.Index(q)
		if j < 0 || ContentGroundKind(s.Objects[j].Kind) != "gate" {
			continue
		}
		hinge := s.GateGroundAt(q)
		// A hinge shifted toward this fence connects the rail across the
		// boundary. Else the real opening starts there.
		if hinge.DrawShift.X*d.Col+hinge.DrawShift.Y*d.Row >= 0 {
			ends |= 1 << i
		}
	}
	return ends
}

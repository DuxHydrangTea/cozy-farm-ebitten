package townclient

// ConfirmConnected adopts only the channel identity after a validated live
// self snapshot (e.g. recovery of an idempotent join). Existing occupancy
// observations remain untouched; a refresh must obtain the real counts.
func (s *Selector) ConfirmConnected(id string) error {
	if !validText(id, maxIDBytes) {
		return ErrChannelUnavailable
	}
	s.epoch++
	s.pending = ""
	s.current = id
	s.message = ""
	s.listError = false
	return nil
}

package bag

// Scroll accumulates only unclaimed, in-world scroll fragments. It is never
// serialized with the farm. Call Clear on a new input context or profile.
type Scroll struct{ remainder float32 }

func (s *Scroll) Clear() { s.remainder = 0 }

// Pick mirrors hotbar_scroll_plan in the Odin reference. F32 is intentional:
// a ten-event 0.1 touchpad gesture must not take eleven input updates.
func (s *Scroll) Pick(slot, direct int, wheel float32, previous, next bool) (int, bool) {
	const count = 9
	slot = min(count-1, max(0, slot))
	if direct >= 0 && direct < count {
		s.Clear()
		return direct, true
	}
	if previous || next {
		s.Clear()
		switch {
		case previous && next:
			return slot, false
		case previous:
			return (slot + count - 1) % count, true
		default:
			return (slot + 1) % count, true
		}
	}
	if !(wheel >= -1000 && wheel <= 1000) {
		s.Clear()
		return slot, false
	}
	total := s.remainder + wheel
	rounded := total + 0.00001
	if total < 0 {
		rounded = total - 0.00001
	}
	notches := int(rounded)
	s.remainder = total - float32(notches)
	if s.remainder > -0.00001 && s.remainder < 0.00001 {
		s.Clear()
	}
	if notches == 0 {
		return slot, false
	}
	return (slot - notches%count + count) % count, true
}

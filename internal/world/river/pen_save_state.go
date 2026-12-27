package river

import "fmt"

// PenSaveVersion protects stable IDs, levels and Custom modes from older
// readers. Old saves remain at their historical version until a successful
// change actually creates durable pen state. High-water IDs are not recycled.
const PenSaveVersion = 6

func (s *State) hasPenState() bool {
	if s.NextPenID != 0 {
		return true
	}
	for _, o := range s.Objects {
		if o.Pen != nil {
			return true
		}
	}
	return false
}

// Save validation is intentionally based on the durable tier ceiling, not
// currently usable pasture area, safe anchors or closed-fence state. Removing
// a fence or changing fields can make Capacity=0 without invalidating a save.
func (s *State) validatePenDurable() error {
	seen := make(map[uint64]bool)
	bad := fmt.Errorf("dữ liệu chuồng không hợp lệ")
	for _, o := range s.Objects {
		if !o.Kind.Pen() {
			if o.Pen != nil {
				return bad
			}
			continue
		}
		mode, level := PenStandard, 1
		if p := o.Pen; p != nil {
			mode, level = p.Mode, p.Level
			if p.Schema != PenMetaSchema || p.ID == 0 || p.ID > s.NextPenID || seen[p.ID] {
				return bad
			}
			seen[p.ID] = true
		}
		limit := PenLevelCapacity(mode, level)
		if limit == 0 || len(o.Herd) > limit || o.Feed < 0 || o.Feed > 3*limit {
			return bad
		}
	}
	return nil
}

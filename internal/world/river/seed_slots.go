package river

import "encoding/json"

// SeedPocket is the species in slot 2 (default: wheat for old saves).
// It stores no quantity. Stable crop IDs already identify the physical stacks.
type SeedPocket Crop

func (p *SeedPocket) UnmarshalJSON(data []byte) error {
	var c Crop
	if json.Unmarshal(data, &c) != nil || !c.Valid() {
		c = CropWheat
	}
	*p = SeedPocket(c)
	return nil
}

const quickSeedBase QuickItemID = 0x100

func QuickSeed(c Crop) QuickItemID {
	if !c.Valid() {
		return QuickEmpty
	}
	return quickSeedBase + QuickItemID(SeedItem(c))
}
func (id QuickItemID) Seed() (Crop, bool) {
	if id < quickSeedBase || id >= quickSeedBase+QuickItemID(cropCount) {
		return 0, false
	}
	c := Crop(id - quickSeedBase)
	return c, c.Valid()
}
func (s *State) PrimarySeed() Crop {
	if c := Crop(s.SeedPocket); c.Valid() {
		return c
	}
	return CropWheat
}
func (s *State) SeedSlot(c Crop) int {
	if !c.Valid() {
		return 0
	}
	if c == s.PrimarySeed() {
		return 2
	}
	for i, id := range s.Hotbar {
		if id == QuickSeed(c) {
			return i + 6
		}
	}
	return 0
}

// SuggestedSeedSlot reuses existing bindings, then chooses the first empty
// quick slot. If all are occupied the explicitly labeled seed pocket is used,
// never a construction or material link.
func (s *State) SuggestedSeedSlot(c Crop) int {
	if n := s.SeedSlot(c); n != 0 {
		return n
	}
	for i, id := range s.Hotbar {
		if id == QuickEmpty {
			return 6 + i
		}
	}
	return 2
}

// PinNewSeed only fills a vacant link for obtained stock. No prior binding
// (including a temporarily depleted seed) is replaced.
func (s *State) PinNewSeed(c Crop) {
	if s.BagQty(SeedItem(c)) <= 0 || s.SeedSlot(c) != 0 {
		return
	}
	if slot := s.SuggestedSeedSlot(c); slot >= 6 {
		s.Hotbar.Assign(s, slot-6, QuickSeed(c))
	}
}

// EquipSeed binds on an intentional inventory action. If both seed species
// were pinned, swap their spots; never duplicate stock or a seed binding.
func (s *State) EquipSeed(c Crop, slot int) bool {
	if !c.Valid() || s.BagQty(SeedItem(c)) <= 0 {
		return false
	}
	if slot == 0 {
		slot = s.SuggestedSeedSlot(c)
	}
	if slot != 2 && (slot < 6 || slot > 8) {
		return false
	}
	old := s.SeedSlot(c)
	if old != slot {
		if slot == 2 {
			if old >= 6 {
				s.Hotbar[old-6] = QuickSeed(s.PrimarySeed())
			}
			s.SeedPocket = SeedPocket(c)
		} else {
			dst := s.Hotbar[slot-6]
			if old == 2 {
				// The seed pocket can only hold seeds. With no second species
				// at the destination, keep this seed on 2 rather than duplicate it.
				other, ok := dst.Seed()
				if !ok {
					return false
				}
				s.SeedPocket = SeedPocket(other)
			} else if old >= 6 {
				s.Hotbar[old-6] = dst
			}
			s.Hotbar[slot-6] = QuickSeed(c)
		}
	}
	s.SelectedCrop = c
	return true
}

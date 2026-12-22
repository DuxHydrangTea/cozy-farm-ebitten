package river

// FarmBagSpace describes only the produce/seed bag. Queued shipments and the
// personal construction inventory do not take slots here.
type FarmBagSpace struct {
	UsedSlots int
	ItemRoom  int
}

// BagSpace returns the actual count of stacks occupied and how many more of
// the selected item can fit. With all slots used, a partial stack can still
// accept items of that same kind.
func (s *State) BagSpace(item FarmItem) FarmBagSpace {
	if s == nil || s.Economy == nil {
		return FarmBagSpace{}
	}
	used := usedSlots(s.Economy.Bag)
	room := 0
	if item.valid() && used <= BagSlots {
		room = farmStackRoom(s.BagQty(item), BagSlots-used)
	}
	return FarmBagSpace{UsedSlots: used, ItemRoom: room}
}

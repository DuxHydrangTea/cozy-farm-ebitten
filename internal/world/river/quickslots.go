package river

import (
	"encoding/json"
	"slices"
)

// QuickItemID identifies an inventory entry independently of its quantity.
type QuickItemID uint16

const (
	QuickEmpty QuickItemID = iota
	QuickMaterials
	quickConstructionBase
)

// QuickConstruction returns a shortcut ID only for owned-build-stock kinds.
func QuickConstruction(kind Kind) QuickItemID {
	if kind < 0 || kind >= Count || !slices.Contains(Buildable, kind) {
		return QuickEmpty
	}
	return quickConstructionBase + QuickItemID(kind)
}

func (id QuickItemID) Construction() (Kind, bool) {
	if id < quickConstructionBase {
		return 0, false
	}
	kind := Kind(id - quickConstructionBase)
	if QuickConstruction(kind) != id {
		return 0, false
	}
	return kind, true
}

func (id QuickItemID) valid() bool {
	if _, ok := id.Seed(); ok {
		return true
	}
	if id == QuickMaterials {
		return true
	}
	_, ok := id.Construction()
	return ok
}

// Quantity reflects the farm's live stock; a depleted shortcut owns nothing.
func (id QuickItemID) Quantity(s *State) int {
	if s == nil {
		return 0
	}
	if c, ok := id.Seed(); ok {
		return s.BagQty(SeedItem(c))
	}
	if id == QuickMaterials {
		return max(0, s.Wood)
	}
	if kind, ok := id.Construction(); ok {
		return max(0, s.Stock[kind])
	}
	return 0
}

const QuickSlotCount = 3

// QuickSlots are stable, per-farm shortcuts, not extra inventory.
// Indexes 0–2 correspond to the three visible hotbar slots 6–8.
type QuickSlots [QuickSlotCount]QuickItemID

// UnmarshalJSON treats bad optional shortcut preferences as empty links rather
// than preventing the rest of the farm from opening. A valid link does not
// have to have current stock.
func (q *QuickSlots) UnmarshalJSON(data []byte) error {
	*q = QuickSlots{}
	var slots []json.RawMessage
	if err := json.Unmarshal(data, &slots); err != nil || len(slots) != QuickSlotCount {
		return nil
	}
	for i, raw := range slots {
		var id QuickItemID
		if err := json.Unmarshal(raw, &id); err == nil {
			q[i] = id
		}
	}
	q.normalize()
	return nil
}

func (q *QuickSlots) normalize() {
	for i, id := range q {
		if !id.valid() || slices.Contains(q[:i], id) {
			q[i] = QuickEmpty
		}
	}
}

func (q *QuickSlots) containsIndex(slot int) bool {
	return q != nil && slot >= 0 && slot < len(q)
}

// Assign drops a nonempty inventory item on a slot and replaces its shortcut.
// If the item was already bound elsewhere, that previous binding is cleared.
func (q *QuickSlots) Assign(s *State, slot int, id QuickItemID) bool {
	if !q.containsIndex(slot) || id.Quantity(s) <= 0 || q[slot] == id {
		return false
	}
	for i, bound := range q {
		if bound == id {
			q[i] = QuickEmpty
		}
	}
	q[slot] = id
	return true
}

// Move drops one shortcut on another slot, swapping their positions if needed.
func (q *QuickSlots) Move(from, to int) bool {
	if !q.containsIndex(from) || !q.containsIndex(to) || from == to ||
		!q[from].valid() || q[from] == q[to] || (q[to] != QuickEmpty && !q[to].valid()) {
		return false
	}
	q[from], q[to] = q[to], q[from]
	return true
}

// Remove clears a shortcut; the item remains in its original inventory.
func (q *QuickSlots) Remove(slot int) bool {
	if !q.containsIndex(slot) || !q[slot].valid() {
		return false
	}
	q[slot] = QuickEmpty
	return true
}

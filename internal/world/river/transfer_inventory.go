package river

import (
	"errors"
	"math"
	"reflect"

	"cozyfarm.local/golang/internal/world"
)

// InventoryDirection applies only to the Riverside material (Wood); build
// stock, money and water are deliberately not transferable through this API.
type InventoryDirection uint8

const (
	InventoryDeposit InventoryDirection = iota + 1
	InventoryWithdraw
)

var (
	ErrInventoryShed    = errors.New("warehouse unavailable")
	ErrInventoryRange   = errors.New("warehouse out of reach")
	ErrInventoryAmount  = errors.New("invalid or unavailable amount")
	ErrInventoryChanged = errors.New("inventory or warehouse changed")
)

type InventoryRef struct {
	Foot           Cell
	SubRow, SubCol int
}

type InventoryQuote struct {
	Ref                                    InventoryRef
	Direction                              InventoryDirection
	Amount, Wood, Stored                   int
	witness                                Object
	sealedRef                              InventoryRef
	sealedDirection                        InventoryDirection
	sealedAmount, sealedWood, sealedStored int
	valid                                  bool
}

// InventoryShedRef creates a stable, location-based reference, never a slice
// index; confirmation resolves it afresh and rejects missing/ambiguous sheds.
func (s *State) InventoryShedRef(index int) (InventoryRef, bool) {
	if s == nil || index < 0 || index >= len(s.Objects) || s.Objects[index].Kind != Shed {
		return InventoryRef{}, false
	}
	o := s.Objects[index]
	ref := InventoryRef{Foot: o.Foot, SubRow: o.SubRow, SubCol: o.SubCol}
	_, ok := s.InventoryShed(ref)
	return ref, ok
}

func (s *State) InventoryShed(ref InventoryRef) (int, bool) {
	if s == nil || !ref.Foot.Valid() {
		return -1, false
	}
	found := -1
	for i, o := range s.Objects {
		if o.Kind == Shed && o.Foot == ref.Foot && o.SubRow == ref.SubRow && o.SubCol == ref.SubCol {
			if found >= 0 {
				return -1, false
			}
			found = i
		}
	}
	return found, found >= 0
}

func (s *State) inventoryShedInRange(ref InventoryRef) (int, error) {
	if s.InTown() {
		return -1, ErrInventoryRange
	}
	i, ok := s.InventoryShed(ref)
	if !ok {
		return -1, ErrInventoryShed
	}
	d := world.Dist2(s.Objects[i].Door().Center(), s.Player)
	if math.IsNaN(d) || math.IsInf(d, 0) || d > 25*25 {
		return -1, ErrInventoryRange
	}
	return i, nil
}

func (s *State) inventoryTransferAmountOK(stored int, direction InventoryDirection, amount int) bool {
	if amount <= 0 || s.Wood < 0 || stored < 0 {
		return false
	}
	maxInt := int(^uint(0) >> 1)
	switch direction {
	case InventoryDeposit:
		return amount <= s.Wood && amount <= maxInt-stored
	case InventoryWithdraw:
		return amount <= stored && amount <= maxInt-s.Wood
	default:
		return false
	}
}

// CanWithdrawAtInventoryDoor describes what the player could take upon
// reaching this walkable entrance. It cannot authorize a transfer: preview
// and commit still require the player to be physically in range.
func (s *State) CanWithdrawAtInventoryDoor(ref InventoryRef, amount int) bool {
	i, ok := s.InventoryShed(ref)
	return ok && !s.InTown() && s.inventoryTransferAmountOK(s.Objects[i].Stored, InventoryWithdraw, amount) &&
		s.Fits(s.Objects[i].Door().Center())
}

func (s *State) PreviewInventoryTransfer(ref InventoryRef, direction InventoryDirection, amount int) (InventoryQuote, error) {
	i, err := s.inventoryShedInRange(ref)
	if err != nil {
		return InventoryQuote{}, err
	}
	o := s.Objects[i]
	if !s.inventoryTransferAmountOK(o.Stored, direction, amount) {
		return InventoryQuote{}, ErrInventoryAmount
	}
	// A Shed normally has no herd, but copy the slice so a later in-place
	// mutation of any object field cannot silently mutate our witness.
	if o.Herd != nil {
		o.Herd = append(make([]Animal, 0, len(o.Herd)), o.Herd...)
	}
	return InventoryQuote{Ref: ref, Direction: direction, Amount: amount, Wood: s.Wood, Stored: o.Stored, witness: o, sealedRef: ref, sealedDirection: direction, sealedAmount: amount, sealedWood: s.Wood, sealedStored: o.Stored, valid: true}, nil
}

func (s *State) CommitInventoryTransfer(q InventoryQuote) error {
	if !q.valid || q.Ref != q.sealedRef || q.Direction != q.sealedDirection || q.Amount != q.sealedAmount || q.Wood != q.sealedWood || q.Stored != q.sealedStored {
		return ErrInventoryChanged
	}
	i, err := s.inventoryShedInRange(q.Ref)
	if err != nil {
		return err
	}
	if s.Wood != q.Wood || s.Objects[i].Stored != q.Stored || !reflect.DeepEqual(s.Objects[i], q.witness) {
		return ErrInventoryChanged
	}
	fresh, err := s.PreviewInventoryTransfer(q.Ref, q.Direction, q.Amount)
	if err != nil {
		return err
	}
	switch fresh.Direction {
	case InventoryDeposit:
		s.Wood -= fresh.Amount
		s.Objects[i].Stored += fresh.Amount
		s.markObjectDirty(i)
	case InventoryWithdraw:
		s.Wood += fresh.Amount
		s.Objects[i].Stored -= fresh.Amount
		s.markObjectDirty(i)
	}
	return nil
}

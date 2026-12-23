package river

const StallMaterialPrice = 2

type StallMaterialSale struct {
	Quantity, Have, Value, Keep int
	Ready                       bool
}

// PlanStallMaterialSale is a read-only quote for the chosen amount at one
// existing stall. It does not touch produce shipments or receipts.
func (s *State) PlanStallMaterialSale(i, n int) StallMaterialSale {
	p := StallMaterialSale{Quantity: n, Have: s.Wood, Keep: s.Wood}
	maxInt := int(^uint(0) >> 1)
	if s.InTown() || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Stall ||
		n <= 0 || n > s.Wood || s.Coins < 0 || n > (maxInt-s.Coins)/StallMaterialPrice {
		return p
	}
	p.Ready, p.Value, p.Keep = true, n*StallMaterialPrice, s.Wood-n
	return p
}

func (s *State) SellStallMaterials(i, n int) bool {
	p := s.PlanStallMaterialSale(i, n)
	if !p.Ready {
		return false
	}
	s.Wood = p.Keep
	s.Coins += p.Value
	return true
}

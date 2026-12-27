package clientreceipt

import (
	"reflect"
	"slices"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func forgeInterior(k protocol.CommandType, p any, v domain.Result) bool {
	b := basic(v)
	switch k {
	case protocol.CommandForgeUpgrade:
		b.Forge = v.Forge
		q := p.(protocol.ForgeUpgradePayload)
		x := v.Forge
		return exact(v, b) && v.Affected == 1 && emptyItem(v) && x != nil && x.Tool == q.Tool && x.Tier == 1 && x.CoinDelta == -12000 && x.WoodDelta == -10 && x.OreDelta == -4
	case protocol.CommandFurnitureBuy, protocol.CommandFurniturePlace, protocol.CommandFurnitureMove, protocol.CommandFurnitureReclaim:
		b.Furniture = v.Furniture
		x := v.Furniture
		if !exact(v, b) || v.Affected != 1 || !emptyItem(v) || x == nil {
			return false
		}
		room := r.ActiveInteriorRoom()
		if room == nil {
			return false
		}
		decor, ok := room.Find(x.Decor)
		if !ok {
			return false
		}
		if x.Placement != nil {
			z := x.Placement
			if z.X < 0 || z.Y < 0 || z.X >= room.Size[0] || z.Y >= room.Size[1] || z.X%decor.Step != 0 || z.Y%decor.Step != 0 {
				return false
			}
		}
		want := domain.FurnitureMutationResult{}
		switch k {
		case protocol.CommandFurnitureBuy:
			q := p.(protocol.FurnitureBuyPayload)
			if x.CoinDelta != -authoredReceiptRules().CoinScale(decor.Price) {
				return false
			}
			want = domain.FurnitureMutationResult{Decor: q.Decor, CoinDelta: x.CoinDelta, StockDelta: 1}
		case protocol.CommandFurniturePlace:
			q := p.(protocol.FurniturePlacePayload)
			if x.Placement == nil || x.Placement.PlacementID == 0 {
				return false
			}
			ref := protocol.FurnitureRef{PlacementID: x.Placement.PlacementID, Decor: q.Decor, X: q.X, Y: q.Y}
			want = domain.FurnitureMutationResult{Decor: q.Decor, Placement: &ref, StockDelta: -1}
		case protocol.CommandFurnitureMove:
			q := p.(protocol.FurnitureMovePayload)
			ref := q.Target
			if ref.X == q.To.X && ref.Y == q.To.Y {
				return false
			}
			ref.X = q.To.X
			ref.Y = q.To.Y
			want = domain.FurnitureMutationResult{Decor: ref.Decor, Placement: &ref}
		case protocol.CommandFurnitureReclaim:
			q := p.(protocol.FurnitureReclaimPayload)
			want = domain.FurnitureMutationResult{Decor: q.Target.Decor, Placement: &q.Target, StockDelta: 1}
		}
		return reflect.DeepEqual(*x, want)
	case protocol.CommandKitchenStart, protocol.CommandKitchenCollect:
		b.Kitchen = v.Kitchen
		x := v.Kitchen
		if !exact(v, b) || x == nil || x.StationID != r.KitchenStationID || x.Job == nil {
			return false
		}
		j := x.Job
		c, ok := r.CookingCandidateByID(r.CookingID(j.RecipeID))
		out, ok2 := r.KitchenProduct(r.CookingID(j.RecipeID))
		if !ok || !ok2 || j.ID == 0 || j.Batches < 1 || j.Batches > c.MaxBatch || v.Affected != j.Batches || !nonnegative(j.StartMinute) || !positive(j.ReadyMinute) || int64(j.ReadyMinute)-int64(j.StartMinute) != int64(c.DurationMinutes*j.Batches) {
			return false
		}
		amount := c.OutputUnits * j.Batches * unitYield(int(out))
		if k == protocol.CommandKitchenCollect {
			q := p.(protocol.KitchenCollectPayload)
			return j.ID == q.JobID && len(j.PendingOutputs) == 0 && item(v, int(out)) && v.Quantity == amount && reflect.DeepEqual(x.Bag, oneBag(int(out), amount))
		}
		q := p.(protocol.KitchenStartPayload)
		if !emptyItem(v) || j.RecipeID != q.RecipeID || j.Batches != q.Batches || len(q.Choices) != len(c.Ingredients) || !reflect.DeepEqual(j.PendingOutputs, []domain.ResultItem{{ItemID: int(out), Quantity: amount}}) {
			return false
		}
		m := map[int]int{}
		for i, id := range q.Choices {
			slot := c.Ingredients[i]
			if !slices.Contains(slot.Allowed, r.FarmItem(id)) {
				return false
			}
			m[id] -= slot.Units * q.Batches * unitYield(id)
		}
		return reflect.DeepEqual(x.Bag, orderedBag(m))
	}
	return false
}

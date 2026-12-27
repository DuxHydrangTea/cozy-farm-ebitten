package clientreceipt

import (
	"math"
	"slices"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func cell(row, col int) bool {
	return row >= 0 && row < protocol.FarmRows && col >= 0 && col < protocol.FarmCols
}
func debit(x int) bool       { return x <= 0 && x >= -math.MaxInt32 }
func nonnegative(x int) bool { return x >= 0 && x <= math.MaxInt32 }
func building(k protocol.CommandType, p any, v domain.Result) bool {
	if v.Building != nil {
		x := v.Building
		if !exact(v, domain.Result{Affected: 1, Building: x}) || !debit(x.CoinDelta) || !debit(x.WoodDelta) {
			return false
		}
		kind := r.Kind(x.Kind)
		if kind < 0 || kind >= r.Count || kind.Natural() || kind == r.Hive {
			return false
		}
		switch k {
		case protocol.CommandBuildAcquire:
			q := p.(protocol.BuildAcquirePayload)
			return slices.Contains(r.Buildable, kind) && x.Kind == q.Kind && x.Ref == nil && x.StockDelta == 1 && !x.RetiredPath &&
				(q.Craft && x.CoinDelta == 0 && x.WoodDelta == -v12Rules().BuildCost(kind, true) || !q.Craft && x.CoinDelta == -v12Rules().BuildCost(kind, false) && x.WoodDelta == 0)
		case protocol.CommandBuildPlace:
			q := p.(protocol.BuildPlacePayload)
			if !slices.Contains(r.Buildable, kind) || x.Kind != q.Kind || x.Ref == nil || x.StockDelta != -1 || x.CoinDelta != 0 || x.WoodDelta != 0 || x.RetiredPath {
				return false
			}
			ref := x.Ref
			if ref.Kind != q.Kind || ref.Row != q.Row || ref.Col != q.Col || ref.SubRow != q.SubRow || ref.SubCol != q.SubCol {
				return false
			}
			// IDs may be allocated by placement. Accept only the exact domain kind
			// that owns each identity, and require allocated custom pen/warehouse.
			if kind == r.Shed || q.CustomPen && kind.Pen() {
				return ref.ObjectID != 0 && ref.StationID == ""
			}
			return ref.ObjectID == 0 && ref.StationID == ""
		case protocol.CommandBuildMove:
			q := p.(protocol.BuildMovePayload)
			ref := q.From
			ref.Row = q.To.Row
			ref.Col = q.To.Col
			ref.SubRow = q.To.SubRow
			ref.SubCol = q.To.SubCol
			return kind != r.Path && ref != q.From && x.Kind == q.From.Kind && x.Ref != nil && *x.Ref == ref && x.StockDelta == 0 && x.CoinDelta == 0 && x.WoodDelta == 0 && !x.RetiredPath
		case protocol.CommandBuildReclaim:
			q := p.(protocol.BuildReclaimPayload)
			path := kind == r.Path
			if (path || kind.Interactive()) && !q.Confirm {
				return false
			}
			delta := 1
			if path {
				delta = 0
			}
			return x.Kind == q.Target.Kind && x.Ref != nil && *x.Ref == q.Target && x.StockDelta == delta && x.RetiredPath == path && x.CoinDelta == 0 && x.WoodDelta == 0
		}
		return false
	}
	x := v.Tree
	if x == nil || !exact(v, domain.Result{Affected: v.Affected, Tree: x}) || !r.IsPlantableTreeSpecies(x.Species) || !debit(x.CoinDelta) {
		return false
	}
	switch k {
	case protocol.CommandTreeBuy:
		q := p.(protocol.TreeBuyPayload)
		unit := 0
		for _, sp := range v12Rules().TreeCatalog() {
			if sp.ID == q.Species {
				unit = sp.UnitPrice
			}
		}
		return v.Affected == q.Quantity && x.Species == q.Species && x.TreeID == 0 && x.Row == 0 && x.Col == 0 && x.StockDelta == q.Quantity && exactProduct(q.Quantity, unit, -x.CoinDelta)
	case protocol.CommandTreePlace:
		q := p.(protocol.TreePlacePayload)
		return v.Affected == 1 && x.Species == q.Species && x.TreeID != 0 && x.Row == q.Row && x.Col == q.Col && x.StockDelta == -1 && x.CoinDelta == 0
	case protocol.CommandTreeMove:
		q := p.(protocol.TreeMovePayload)
		return v.Affected == 1 && q.From != q.To && x.TreeID == q.TreeID && x.Row == q.To.Row && x.Col == q.To.Col && x.StockDelta == 0 && x.CoinDelta == 0
	case protocol.CommandTreeReturn:
		q := p.(protocol.TreeReturnPayload)
		return v.Affected == 1 && x.TreeID == q.TreeID && x.Row == q.Row && x.Col == q.Col && x.StockDelta == 1 && x.CoinDelta == 0
	}
	return false
}
func penHive(k protocol.CommandType, p any, v domain.Result) bool {
	if x := v.Pen; x != nil {
		if !exact(v, domain.Result{Affected: 1, Pen: x}) || !cell(x.Row, x.Col) || !r.Kind(x.Kind).Pen() || x.Mode < 0 || x.Mode > int(r.PenCustom) || !nonnegative(x.Feed) || !nonnegative(x.Stored) || !nonnegative(x.AnimalID) {
			return false
		}
		limit := r.PenLevelCapacity(r.PenMode(x.Mode), x.Level)
		if limit <= 0 || x.Herd < 0 || x.Herd > limit || x.Capacity < 0 || x.Capacity > limit || !debit(x.CoinsDelta) || !debit(x.WoodDelta) || !debit(x.StoneDelta) || !debit(x.FenceDelta) || !debit(x.GateDelta) {
			return false
		}
		zeroResources := x.WoodDelta == 0 && x.StoneDelta == 0 && x.FenceDelta == 0 && x.GateDelta == 0
		identity := func(id uint64, row, col int) bool {
			return x.Row == row && x.Col == col && x.PenID != 0 && (id == 0 || x.PenID == id)
		}
		switch k {
		case protocol.CommandPenBuy:
			q := p.(protocol.PenTargetPayload)
			return identity(q.PenID, q.Row, q.Col) && x.AnimalID > 0 && x.Herd > 0 && x.Herd <= x.Capacity && x.CoinsDelta == -v12Rules().PenAnimalPrice(r.Kind(x.Kind)) && zeroResources
		case protocol.CommandPenUpgrade:
			q := p.(protocol.PenTargetPayload)
			cost, ok := v12Rules().PenUpgradePrice(r.Kind(x.Kind), x.Level)
			return ok && identity(q.PenID, q.Row, q.Col) && x.AnimalID == 0 && x.Level >= 2 && x.Mode == int(r.PenCustom) && x.CoinsDelta == -cost.Coins && x.WoodDelta == -cost.Wood && x.StoneDelta == -cost.Stone && x.FenceDelta == 0 && x.GateDelta == 0
		case protocol.CommandPenConvert:
			q := p.(protocol.PenConvertPayload)
			// The server chooses a potentially relocated foot; no client position
			// or computed fence geometry is required in the receipt.
			return x.PenID != 0 && (q.PenID == 0 || x.PenID == q.PenID) && x.AnimalID == 0 && x.Level == 1 && x.Mode == int(r.PenCustom) && x.CoinsDelta == 0 && x.WoodDelta == 0 && x.StoneDelta == 0
		case protocol.CommandPenRetire:
			q := p.(protocol.PenRetirePayload)
			// Retiring a legacy pen animal need not allocate a pen identity.
			return x.PenID == q.PenID && x.Row == q.Row && x.Col == q.Col && x.AnimalID == q.AnimalID && x.CoinsDelta == 0 && zeroResources
		}
		return false
	}
	x := v.Hive
	if x == nil || !exact(v, domain.Result{Affected: 1, Hive: x}) || !debit(x.CoinDelta) {
		return false
	}
	if k == protocol.CommandHiveBuy {
		return x.HiveID == 0 && x.Row == 0 && x.Col == 0 && x.Level == 0 && x.Honey == 0 && x.Capacity == 0 && x.NextReadyMinute == 0 && x.StockDelta == 1 && x.CoinDelta == -v12Rules().HiveBuildCost()
	}
	if x.HiveID == 0 || !cell(x.Row, x.Col) || r.HiveCapacity(x.Level) == 0 || x.Capacity != v12Rules().HiveCapacity(x.Level) || !nonnegative(x.Honey) || x.Honey > x.Capacity || !positive(x.NextReadyMinute) || x.CoinDelta != 0 {
		return false
	}
	switch k {
	case protocol.CommandHivePlace:
		q := p.(protocol.TilePayload)
		return x.Row == q.Row && x.Col == q.Col && x.Level == 1 && x.Honey == 0 && x.StockDelta == -1
	case protocol.CommandHiveMove:
		q := p.(protocol.HiveMovePayload)
		return q.From != q.To && x.HiveID == q.HiveID && x.Row == q.To.Row && x.Col == q.To.Col && x.StockDelta == 0
	case protocol.CommandHiveReturn:
		q := p.(protocol.HiveReturnPayload)
		return x.HiveID == q.HiveID && x.Row == q.Row && x.Col == q.Col && x.Level == 1 && x.Honey == 0 && x.StockDelta == 1
	}
	return false
}

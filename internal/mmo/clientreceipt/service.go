package clientreceipt

import (
	"reflect"
	"unicode"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func service(k protocol.CommandType, p any, v domain.Result) bool {
	x := v.Service
	b := basic(v)
	b.Service = x
	if x == nil || !exact(v, b) {
		return false
	}
	match := func(w domain.ServiceResult) bool { return reflect.DeepEqual(*x, w) }
	switch k {
	case protocol.CommandSiloDeposit, protocol.CommandSiloWithdraw:
		q := p.(protocol.SiloTransferPayload)
		n := q.Quantity
		delta := n
		if k == protocol.CommandSiloWithdraw {
			delta = -n
		}
		return v.Affected == 1 && item(v, int(r.RationItem)) && v.Quantity == n && x.Reserve != nil && nonnegative(*x.Reserve) && *x.Reserve >= delta && x.Auto != nil &&
			match(domain.ServiceResult{Ref: &q.Target, Reserve: x.Reserve, ReserveDelta: delta, Auto: x.Auto, Bag: []domain.InventoryItemDelta{{ItemID: int(r.RationItem), Delta: -delta}}})
	case protocol.CommandSiloToggleAuto:
		q := p.(protocol.SiloTogglePayload)
		return v.Affected == 1 && v.Quantity == 0 && v.ItemID == nil && x.Reserve != nil && nonnegative(*x.Reserve) && x.Auto != nil && match(domain.ServiceResult{Ref: &q.Target, Reserve: x.Reserve, Auto: x.Auto})
	case protocol.CommandGreenhouseSeed:
		q := p.(protocol.GreenhouseSeedPayload)
		crop := r.Crop(q.CropID)
		return v.Affected == 1 && item(v, int(r.SeedItem(crop))) && v.Quantity == r.GreenhouseSeedOutput && len(x.Bag) == 2 && x.Bag[0].ItemID == int(r.ProduceItem(crop)) && x.Bag[0].Delta == -v12Rules().ItemYield(r.ProduceItem(crop)) &&
			x.Bag[1].ItemID == int(r.SeedItem(crop)) && x.Bag[1].Delta == v.Quantity && match(domain.ServiceResult{Ref: &q.Target, Bag: x.Bag})
	case protocol.CommandStationStart:
		q := p.(protocol.StationStartPayload)
		recipe, ok := r.TimedRecipe(int(q.RecipeKind), r.Crop(q.CropID))
		if !ok || x.Job == nil || x.Ref == nil || !validJob(x.Job) || x.Job.RecipeID != recipe.ID || !validJobDuration(x.Job, recipe.DurationMinutes) || x.Job.Batches != q.Batches || v.Affected != q.Batches || v.ItemID != nil || v.Quantity != 0 || len(x.Bag) != len(recipe.Inputs) || len(x.Job.PendingOutputs) != len(recipe.Outputs) {
			return false
		}
		ref := q.Target
		if ref.StationID == "" {
			ref.StationID = x.Ref.StationID
		}
		if ref.StationID == "" || *x.Ref != ref || !validStationID(ref.StationID) {
			return false
		}
		for i, a := range x.Bag {
			if a.ItemID != int(recipe.Inputs[i].Item) || a.Delta != -recipe.Inputs[i].Quantity*q.Batches*v12Rules().ItemYield(recipe.Inputs[i].Item) {
				return false
			}
		}
		for i, a := range x.Job.PendingOutputs {
			if a.ItemID != int(recipe.Outputs[i].Item) || a.Quantity != recipe.Outputs[i].Quantity*q.Batches*v12Rules().ItemYield(recipe.Outputs[i].Item) {
				return false
			}
		}
		return match(domain.ServiceResult{Ref: &ref, Bag: x.Bag, Job: x.Job})
	case protocol.CommandStationCollect:
		q := p.(protocol.StationCollectPayload)
		if v.Affected != 1 || x.Job == nil || !validJob(x.Job) || x.Job.ID != q.JobID || len(x.Job.PendingOutputs) != 0 || len(x.Bag) != 1 {
			return false
		}
		// The command doesn't carry recipe ID; correlate the returned ID with the
		// immutable recipe catalog, not local pending-job UI or guessed outputs.
		var output r.FarmItem
		quantity := 0
		found := false
		for k := 0; k <= 1; k++ {
			for _, c := range r.TimedRecipeCrops(k) {
				recipe, ok := r.TimedRecipe(k, c)
				if ok && recipe.ID == x.Job.RecipeID && validJobDuration(x.Job, recipe.DurationMinutes) {
					output = recipe.Outputs[0].Item
					quantity = recipe.Outputs[0].Quantity * x.Job.Batches * v12Rules().ItemYield(output)
					found = true
				}
			}
		}
		return found && item(v, int(output)) && v.Quantity == quantity && x.Bag[0].ItemID == int(output) && x.Bag[0].Delta == v.Quantity && match(domain.ServiceResult{Ref: &q.Target, Bag: x.Bag, Job: x.Job})
	case protocol.CommandWateringUpgrade:
		return v.Affected == 1 && v.Quantity == 0 && v.ItemID == nil && x.CoinDelta == -v12Rules().CoinScale(25) && x.Level != nil && *x.Level >= 1 && *x.Level <= 4 && x.Water != nil && x.WaterCapacity != nil && *x.Water == *x.WaterCapacity && *x.WaterCapacity == 20*(1+*x.Level) &&
			match(domain.ServiceResult{CoinDelta: x.CoinDelta, Level: x.Level, Water: x.Water, WaterCapacity: x.WaterCapacity})
	}
	return false
}
func validJob(j *domain.ServiceJobResult) bool {
	return j.ID != 0 && j.Batches >= 1 && j.Batches <= r.MaxFarmBatchSize && nonnegative(j.StartMinute) && positive(j.ReadyMinute) && j.ReadyMinute > j.StartMinute
}

// Times and batches have portable bounds; use int64 for even the intermediate
// calculation so the result remains identical on desktop and WASM.
func validJobDuration(j *domain.ServiceJobResult, minutes int) bool {
	return validJob(j) && positive(minutes) &&
		int64(j.ReadyMinute)-int64(j.StartMinute) == int64(minutes)*int64(j.Batches)
}
func validStationID(s string) bool {
	// Reuse exact BuildingRef validation via strict command payload would be
	// excessive; the stable ID is an opaque, bounded, non-space string.
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) || unicode.IsSpace(c) {
			return false
		}
	}
	return true
}

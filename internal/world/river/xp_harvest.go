package river

// cropHarvestXP uses normal 1:1 catalog minutes even in an accelerated QA farm.
// An old, non-realtime orchard has no durable first/regrowing marker; its
// canonical first cycle is the fallback until the realtime migration supplies
// OrchardPicked. Never infer a cycle from actual waiting time or yield.
func cropHarvestXP(p Plot) int64 {
	if !p.Crop.Valid() {
		return 0
	}
	rules := DefaultRealtimeProductionRules()
	minutes := rules.CropMinutes[p.Crop]
	if p.Crop.Orchard() && p.OrchardPicked {
		minutes = rules.OrchardRegrowMinutes[p.Crop]
	}
	return XPFor(XPCrop, int64(minutes))
}

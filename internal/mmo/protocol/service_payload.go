package protocol

const (
	CommandSiloDeposit     CommandType = "silo_deposit"
	CommandSiloWithdraw    CommandType = "silo_withdraw"
	CommandSiloToggleAuto  CommandType = "silo_toggle_auto"
	CommandGreenhouseSeed  CommandType = "greenhouse_seed"
	CommandStationStart    CommandType = "station_start"
	CommandStationCollect  CommandType = "station_collect"
	CommandWateringUpgrade CommandType = "watering_upgrade"
)

// Use the existing exact stable building reference rather than indexes or
// mutable object payloads. Only a user-selected transfer amount, crop and
// batch count are accepted; balances, prices, outputs and timing are derived.
type SiloTransferPayload struct {
	Target   BuildingRef `json:"target" required:"true"`
	Quantity int         `json:"quantity" required:"true"`
}
type SiloTogglePayload struct {
	Target BuildingRef `json:"target" required:"true"`
}
type GreenhouseSeedPayload struct {
	Target BuildingRef `json:"target" required:"true"`
	CropID uint8       `json:"crop_id" required:"true"`
}
type StationStartPayload struct {
	Target     BuildingRef `json:"target" required:"true"`
	RecipeKind uint8       `json:"recipe_kind" required:"true"`
	CropID     uint8       `json:"crop_id" required:"true"`
	Batches    int         `json:"batches" required:"true"`
}
type StationCollectPayload struct {
	Target BuildingRef `json:"target" required:"true"`
	JobID  uint64      `json:"job_id" required:"true"`
}
type WateringUpgradePayload struct{}

func (p SiloTransferPayload) validate() error {
	if p.Target.Kind != 26 || !validInventoryQuantity(p.Quantity) {
		return ErrorFor(CodeInvalidAction)
	}
	return p.Target.validate()
}
func (p SiloTogglePayload) validate() error {
	if p.Target.Kind != 26 {
		return ErrorFor(CodeInvalidAction)
	}
	return p.Target.validate()
}
func (p GreenhouseSeedPayload) validate() error {
	if p.Target.Kind != 5 || p.CropID > MaxCropID {
		return ErrorFor(CodeInvalidAction)
	}
	return p.Target.validate()
}
func (p StationStartPayload) validate() error {
	if (p.Target.Kind != 6 && p.Target.Kind != 7) || p.RecipeKind > 1 || p.CropID > MaxCropID || p.Batches < 1 || p.Batches > 10 {
		return ErrorFor(CodeInvalidAction)
	}
	return p.Target.validate()
}
func (p StationCollectPayload) validate() error {
	if (p.Target.Kind != 6 && p.Target.Kind != 7) || p.JobID == 0 || p.Target.StationID == "" {
		return ErrorFor(CodeInvalidAction)
	}
	return p.Target.validate()
}
func (p WateringUpgradePayload) validate() error { return nil }

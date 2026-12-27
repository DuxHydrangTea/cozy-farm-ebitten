package protocol

const (
	CommandForgeUpgrade     CommandType = "forge_upgrade"
	CommandFurnitureBuy     CommandType = "furniture_buy"
	CommandFurniturePlace   CommandType = "furniture_place"
	CommandFurnitureMove    CommandType = "furniture_move"
	CommandFurnitureReclaim CommandType = "furniture_reclaim"
	CommandKitchenStart     CommandType = "kitchen_start"
	CommandKitchenCollect   CommandType = "kitchen_collect"
	MaxInteriorCoordinate               = 2047 // actual room bounds and step validated by River
)

type ForgeUpgradePayload struct {
	Tool string `json:"tool" required:"true"`
}
type FurnitureBuyPayload struct {
	Decor string `json:"decor" required:"true"`
}
type FurniturePlacePayload struct {
	Decor string `json:"decor" required:"true"`
	X     int    `json:"x" required:"true"`
	Y     int    `json:"y" required:"true"`
}
type FurnitureRef struct {
	PlacementID uint64 `json:"placement_id" required:"true"`
	Decor       string `json:"decor" required:"true"`
	X           int    `json:"x" required:"true"`
	Y           int    `json:"y" required:"true"`
}
type FurnitureDestination struct {
	X int `json:"x" required:"true"`
	Y int `json:"y" required:"true"`
}
type FurnitureMovePayload struct {
	Target FurnitureRef         `json:"target" required:"true"`
	To     FurnitureDestination `json:"to" required:"true"`
}
type FurnitureReclaimPayload struct {
	Target  FurnitureRef `json:"target" required:"true"`
	Confirm bool         `json:"confirm" required:"true"`
}
type KitchenStartPayload struct {
	RecipeID string `json:"recipe_id" required:"true"`
	Choices  []int  `json:"choices" required:"true"`
	Batches  int    `json:"batches" required:"true"`
}
type KitchenCollectPayload struct {
	JobID uint64 `json:"job_id" required:"true"`
}

func (p ForgeUpgradePayload) validate() error {
	if p.Tool != "axe" && p.Tool != "hoe" {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func validFurnitureKey(id string) bool { return validOpaqueID(id, 128) }
func validFurniturePoint(x, y int) bool {
	return x >= 0 && y >= 0 && x <= MaxInteriorCoordinate && y <= MaxInteriorCoordinate
}
func (p FurnitureBuyPayload) validate() error {
	if !validFurnitureKey(p.Decor) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p FurniturePlacePayload) validate() error {
	if !validFurnitureKey(p.Decor) || !validFurniturePoint(p.X, p.Y) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p FurnitureRef) validate() error {
	if p.PlacementID == 0 || !validFurnitureKey(p.Decor) || !validFurniturePoint(p.X, p.Y) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p FurnitureDestination) validate() error {
	if !validFurniturePoint(p.X, p.Y) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p FurnitureMovePayload) validate() error {
	if err := p.Target.validate(); err != nil {
		return err
	}
	return p.To.validate()
}
func (p FurnitureReclaimPayload) validate() error {
	if !p.Confirm {
		return ErrorFor(CodeInvalidAction)
	}
	return p.Target.validate()
}
func (p KitchenStartPayload) validate() error {
	if p.Batches < 1 || p.Batches > 10 {
		return ErrorFor(CodeInvalidAction)
	}
	slots := 0
	switch p.RecipeID {
	case "omelette", "bread":
		slots = 1
	case "salad", "fish_dish":
		slots = 2
	case "fruit_tart":
		slots = 3
	}
	if slots == 0 || len(p.Choices) != slots {
		return ErrorFor(CodeInvalidAction)
	}
	for _, id := range p.Choices {
		if !validFarmItemID(id) {
			return ErrorFor(CodeInvalidAction)
		}
	}
	return nil
}
func (p KitchenCollectPayload) validate() error {
	if p.JobID == 0 {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

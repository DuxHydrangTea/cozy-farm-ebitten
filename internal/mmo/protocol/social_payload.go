package protocol

const (
	CommandGardenDonate       CommandType = "garden_donate"
	CommandGardenClaim        CommandType = "garden_claim"
	CommandGardenInauguration CommandType = "garden_inauguration"
	CommandResidentGreet      CommandType = "resident_greet"
	CommandResidentStory      CommandType = "resident_story"
	CommandResidentGift       CommandType = "resident_gift"
	CommandResidentPin        CommandType = "resident_pin"
	CommandCollectionClaim    CommandType = "collection_claim"
)

type GardenDonatePayload struct {
	Material string `json:"material" required:"true"`
	Quantity int    `json:"quantity" required:"true"`
}
type GardenClaimPayload struct{}
type GardenInaugurationPayload struct{}
type ResidentGreetPayload struct {
	ResidentID string `json:"resident_id" required:"true"`
}
type ResidentStoryPayload struct {
	ResidentID string `json:"resident_id" required:"true"`
	Milestone  int    `json:"milestone" required:"true"`
}
type ResidentGiftPayload struct {
	ResidentID string `json:"resident_id" required:"true"`
	ItemID     int    `json:"item_id" required:"true"`
}
type ResidentPinPayload struct {
	OfferID string `json:"offer_id" required:"true"`
	Pinned  bool   `json:"pinned" required:"true"`
}
type CollectionClaimPayload struct {
	MilestoneID string `json:"milestone_id" required:"true"`
}

func (p GardenDonatePayload) validate() error {
	if !validInventoryQuantity(p.Quantity) {
		return ErrorFor(CodeInvalidAction)
	}
	switch p.Material {
	case "wood", "stone", "wheat", "coins":
		return nil
	}
	return ErrorFor(CodeInvalidAction)
}
func (GardenClaimPayload) validate() error        { return nil }
func (GardenInaugurationPayload) validate() error { return nil }
func (p ResidentGreetPayload) validate() error {
	if !validOpaqueID(p.ResidentID, 64) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p ResidentStoryPayload) validate() error {
	if !validOpaqueID(p.ResidentID, 64) || p.Milestone < 0 || p.Milestone > 3 {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p ResidentGiftPayload) validate() error {
	if !validOpaqueID(p.ResidentID, 64) || !validFarmItemID(p.ItemID) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p ResidentPinPayload) validate() error {
	if !validOpaqueID(p.OfferID, 128) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p CollectionClaimPayload) validate() error {
	if !validOpaqueID(p.MilestoneID, 64) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

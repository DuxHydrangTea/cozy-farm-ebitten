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
	CommandCollectionObserve  CommandType = "collection_observe"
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

// The player chooses one exact fixture; no observation ID, readiness, time,
// coordinates, quantity, reward or generic event can be supplied.
type CollectionObservePayload struct {
	FixtureID string `json:"fixture_id" required:"true"`
}

func NatureObservationID(fixture string) (string, bool) {
	switch fixture {
	case "central-cluster-a":
		return "nature.flower-pink", true
	case "central-cluster-b":
		return "nature.flower-blue", true
	case "meadow-gold":
		return "nature.flower-purple", true
	case "garden-butterfly":
		return "nature.butterfly", true
	}
	return "", false
}
func (p CollectionObservePayload) validate() error {
	if _, ok := NatureObservationID(p.FixtureID); !ok {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}

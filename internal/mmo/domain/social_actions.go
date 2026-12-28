package domain

import (
	"strings"
	"time"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type SocialResult struct {
	ProjectID        string               `json:"project_id,omitempty"`
	Material         string               `json:"material,omitempty"`
	Phase            r.GardenPhase        `json:"phase,omitempty"`
	ReadyMinute      *int                 `json:"ready_minute,omitempty"`
	NextClaimDay     *int                 `json:"next_claim_day,omitempty"`
	InaugurationSeen *bool                `json:"inauguration_seen,omitempty"`
	ResidentID       string               `json:"resident_id,omitempty"`
	FirstMeeting     *bool                `json:"first_meeting,omitempty"`
	Score            *int                 `json:"score,omitempty"`
	MilestoneID      string               `json:"milestone_id,omitempty"`
	FixtureID        string               `json:"fixture_id,omitempty"`
	ObservationID    string               `json:"observation_id,omitempty"`
	StoryIndex       *int                 `json:"story_index,omitempty"`
	OfferID          string               `json:"offer_id,omitempty"`
	Pinned           *bool                `json:"pinned,omitempty"`
	CoinDelta        int                  `json:"coin_delta,omitempty"`
	WoodDelta        int                  `json:"wood_delta,omitempty"`
	Bag              []InventoryItemDelta `json:"bag,omitempty"`
}

func gardenResult(s *r.State) *SocialResult {
	p := s.CommunityGarden
	return &SocialResult{ProjectID: p.ID, Phase: p.Phase, ReadyMinute: &p.ReadyMinute, NextClaimDay: &p.NextClaimDawnDay, InaugurationSeen: &p.InaugurationSeen}
}
func applyGardenDonate(s *r.State, p protocol.GardenDonatePayload) (Result, error) {
	t, e := s.PreviewGardenDonate(r.GardenMaterial(p.Material), p.Quantity)
	if e != nil {
		return Result{}, ErrInvalidAction
	}
	coins, wood := s.Coins, s.Wood
	receipt, e := s.CommitGardenDonate(t)
	if e != nil || receipt.Quantity != p.Quantity {
		return Result{}, ErrInvalidAction
	}
	out := gardenResult(s)
	out.Material = p.Material
	out.CoinDelta = s.Coins - coins
	out.WoodDelta = s.Wood - wood
	for _, a := range receipt.Event.Transaction.Inputs {
		out.Bag = append(out.Bag, InventoryItemDelta{ItemID: int(a.Item), Delta: -a.Quantity})
	}
	return Result{Affected: 1, Quantity: receipt.Quantity, Social: out}, nil
}
func applyGardenClaim(s *r.State, _ protocol.GardenClaimPayload) (Result, error) {
	t, e := s.PreviewGardenClaim()
	if r.GardenReason(e) == r.GardenBagFull {
		return Result{}, ErrBagFull
	}
	if e != nil {
		return Result{}, ErrInvalidAction
	}
	receipt, e := s.CommitGardenClaim(t)
	if e != nil {
		return Result{}, ErrInvalidAction
	}
	id := int(receipt.Reward.Item)
	out := gardenResult(s)
	out.Bag = []InventoryItemDelta{{ItemID: id, Delta: receipt.Reward.Quantity}}
	return Result{Affected: 1, Quantity: receipt.Reward.Quantity, ItemID: &id, Social: out}, nil
}
func applyGardenInauguration(s *r.State, _ protocol.GardenInaugurationPayload) (Result, error) {
	if !s.AtGardenCeremony() || !s.MarkGardenInaugurationSeen() {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Social: gardenResult(s)}, nil
}
func socialClock(s *r.State) r.TownPoseTime {
	return r.RealtimeTownPoseTime(float64(time.Unix(s.Realtime.AppliedUnix, 0).UTC().Second()))
}
func applyResidentGreet(s *r.State, p protocol.ResidentGreetPayload) (Result, error) {
	clock := socialClock(s)
	before := s.ResidentAffinityAt(p.ResidentID, clock)
	ok, first := s.GreetExactResidentAt(p.ResidentID, clock)
	if !ok {
		return Result{}, ErrInvalidAction
	}
	after := s.ResidentAffinityAt(p.ResidentID, clock)
	affected := 0
	if first || before.Score != after.Score || before.TalkToday != after.TalkToday {
		affected = 1
	}
	return Result{Affected: affected, Social: &SocialResult{ResidentID: p.ResidentID, FirstMeeting: &first, Score: &after.Score}}, nil
}
func applyResidentStory(s *r.State, p protocol.ResidentStoryPayload) (Result, error) {
	v := s.ResidentAffinityAt(p.ResidentID, socialClock(s))
	if !v.Met || p.Milestone < 0 || p.Milestone >= len(v.Stories) || !v.Stories[p.Milestone].Unlocked || v.Stories[p.Milestone].Seen || !s.ReadAffinityStory(p.ResidentID, p.Milestone) {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Social: &SocialResult{ResidentID: p.ResidentID, StoryIndex: &p.Milestone, Score: &v.Score}}, nil
}
func applyResidentGift(s *r.State, p protocol.ResidentGiftPayload) (Result, error) {
	if s.InInterior() {
		return Result{}, ErrInvalidAction
	}
	item := r.FarmItem(p.ItemID)
	clock := socialClock(s)
	before := s.BagQty(item)
	t, e := s.PreviewAffinityGiftAt(p.ResidentID, item, clock)
	if e != nil {
		return Result{}, ErrInvalidAction
	}
	receipt, e := s.CommitAffinityGiftAt(t, clock)
	if e != nil || s.BagQty(item) != before-1 {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, ItemID: &p.ItemID, Quantity: 1, Social: &SocialResult{ResidentID: receipt.ResidentID, Score: &receipt.After, Bag: []InventoryItemDelta{{ItemID: p.ItemID, Delta: -1}}}}, nil
}
func applyResidentPin(s *r.State, p protocol.ResidentPinPayload) (Result, error) {
	if e := s.RefreshResidentOrders(); e != nil {
		return Result{}, ErrInvalidAction
	}
	for _, o := range s.ResidentOffers() {
		if o.ID == p.OfferID && o.Pinned == p.Pinned && !o.Fulfilled {
			return Result{}, ErrInvalidAction
		}
	}
	if !s.PinResidentOffer(p.OfferID, p.Pinned) {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Social: &SocialResult{OfferID: p.OfferID, Pinned: &p.Pinned}}, nil
}

// The callback is ONLY validation of the detached candidate; the outer
// transaction installs state and receipt together under repository CAS.
func validateSocialCandidate(s *r.State) error { return s.Validate() }
func applyCollectionClaim(s *r.State, p protocol.CollectionClaimPayload) (Result, error) {
	return applyCollectionClaimWithNature(s, p, NatureReadiness{})
}
func applyCollectionClaimWithNature(s *r.State, p protocol.CollectionClaimPayload, nature NatureReadiness) (Result, error) {
	ready := nature.Ready()
	if strings.HasPrefix(p.MilestoneID, "nature:") {
		if !ready || !validNatureMilestone(s, p.MilestoneID) {
			return Result{}, ErrInvalidAction
		}
	}
	coins := s.Coins
	ok, e := s.ClaimCollectionMilestone(p.MilestoneID, true, ready, validateSocialCandidate)
	if !ok || e != nil || s.Coins <= coins {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Social: &SocialResult{MilestoneID: p.MilestoneID, CoinDelta: s.Coins - coins}}, nil
}

// No imported save entitlement is inferred. Native historical claims for
// other categories remain unchanged; online Nature has exactly four rows.
func validNatureMilestone(s *r.State, id string) bool {
	if s == nil || !s.UnitEconomyActive() || s.Collection == nil || s.Collection.Schema != collection.UnitSchemaVersion {
		return false
	}
	var threshold, coins int
	switch id {
	case "nature:25":
		threshold, coins = 1, 300
	case "nature:50":
		threshold, coins = 2, 500
	case "nature:100":
		threshold, coins = 4, 1000
	default:
		return false
	}
	m, ok := s.Collection.Milestones[id]
	if !ok || m.Claimed || m.TotalAtEarn != 4 || m.EarnedCount < threshold || m.EarnedCount > 4 || m.Reward != (collection.Reward{Coins: coins}) {
		return false
	}
	for _, g := range s.CollectionGroups(true) {
		if g.ID == "nature" {
			return g.Total == 4 && g.Discovered >= threshold
		}
	}
	return false
}
func applyCollectionObserve(s *r.State, p protocol.CollectionObservePayload) (Result, error) {
	return applyCollectionObserveWithNature(s, p, NatureReadiness{})
}
func applyCollectionObserveWithNature(s *r.State, p protocol.CollectionObservePayload, nature NatureReadiness) (Result, error) {
	observation, ok := protocol.NatureObservationID(p.FixtureID)
	if !ok || !nature.Ready() || !s.InTown() || s.InInterior() {
		return Result{}, ErrInvalidAction
	}
	coins, wood := s.Coins, s.Wood
	yes, e := s.ObserveCollection(p.FixtureID, true, true, validateSocialCandidate)
	if e != nil || !yes || s.Coins != coins || s.Wood != wood {
		return Result{}, ErrInvalidAction
	}
	return Result{Affected: 1, Social: &SocialResult{FixtureID: p.FixtureID, ObservationID: observation}}, nil
}

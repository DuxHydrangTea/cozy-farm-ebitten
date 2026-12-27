package clientreceipt

import (
	"reflect"
	"strings"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func knownResident(id string) bool {
	for _, n := range rc.Active().Town.Residents {
		if n.ID == id {
			return true
		}
	}
	return false
}

func social(k protocol.CommandType, p any, v domain.Result) bool {
	b := basic(v)
	b.Social = v.Social
	if !exact(v, b) || v.Social == nil {
		return false
	}
	x := v.Social
	if k != protocol.CommandResidentGreet && v.Affected != 1 {
		return false
	}
	want := domain.SocialResult{}
	switch k {
	case protocol.CommandGardenDonate, protocol.CommandGardenClaim, protocol.CommandGardenInauguration:
		if x.ProjectID != r.GardenProjectID || x.ReadyMinute == nil || x.NextClaimDay == nil || x.InaugurationSeen == nil || !nonnegative(*x.ReadyMinute) || !nonnegative(*x.NextClaimDay) {
			return false
		}
		switch x.Phase {
		case r.GardenFunding:
			if *x.ReadyMinute != 0 || *x.NextClaimDay != 0 || *x.InaugurationSeen {
				return false
			}
		case r.GardenConstruction:
			if *x.ReadyMinute <= 0 || *x.NextClaimDay != 0 || *x.InaugurationSeen {
				return false
			}
		case r.GardenCompleted:
			if *x.ReadyMinute <= 0 {
				return false
			}
		default:
			return false
		}
		want = domain.SocialResult{ProjectID: r.GardenProjectID, Phase: x.Phase, ReadyMinute: x.ReadyMinute, NextClaimDay: x.NextClaimDay, InaugurationSeen: x.InaugurationSeen}
		switch k {
		case protocol.CommandGardenDonate:
			q := p.(protocol.GardenDonatePayload)
			if v.ItemID != nil || v.Quantity != q.Quantity || x.Phase == r.GardenCompleted {
				return false
			}
			want.Material = q.Material
			switch q.Material {
			case "wood":
				want.WoodDelta = -q.Quantity
			case "stone":
				want.Bag = oneBag(int(r.StoneItem), -q.Quantity)
			case "wheat":
				want.Bag = oneBag(int(r.ProduceItem(r.CropWheat)), -q.Quantity)
			case "coins":
				want.CoinDelta = -q.Quantity
			default:
				return false
			}
		case protocol.CommandGardenClaim:
			if x.Phase != r.GardenCompleted || !item(v, int(r.SeedItem(r.CropWheat))) || v.Quantity != 3 || *x.NextClaimDay < 1 {
				return false
			}
			want.Bag = oneBag(int(r.SeedItem(r.CropWheat)), v.Quantity)
		case protocol.CommandGardenInauguration:
			if !emptyItem(v) || x.Phase != r.GardenCompleted || !*x.InaugurationSeen {
				return false
			}
		}
	case protocol.CommandResidentGreet:
		q := p.(protocol.ResidentGreetPayload)
		if !knownResident(q.ResidentID) || !emptyItem(v) || v.Affected > 1 || x.FirstMeeting == nil || x.Score == nil || *x.Score < 0 || *x.Score > 100 || *x.FirstMeeting && v.Affected != 1 {
			return false
		}
		if _, ok := r.AffinityProfile(q.ResidentID); !ok && *x.Score != 0 {
			return false
		}
		want = domain.SocialResult{ResidentID: q.ResidentID, FirstMeeting: x.FirstMeeting, Score: x.Score}
	case protocol.CommandResidentStory:
		q := p.(protocol.ResidentStoryPayload)
		if _, ok := r.AffinityProfile(q.ResidentID); !ok || !emptyItem(v) || x.Score == nil || *x.Score < (q.Milestone+1)*25 || *x.Score > 100 {
			return false
		}
		want = domain.SocialResult{ResidentID: q.ResidentID, StoryIndex: &q.Milestone, Score: x.Score}
	case protocol.CommandResidentGift:
		q := p.(protocol.ResidentGiftPayload)
		if r.AffinityGiftValue(q.ResidentID, r.FarmItem(q.ItemID)) <= 0 || !item(v, q.ItemID) || v.Quantity != 1 || x.Score == nil || *x.Score <= 0 || *x.Score > 100 {
			return false
		}
		want = domain.SocialResult{ResidentID: q.ResidentID, Score: x.Score, Bag: oneBag(q.ItemID, -1)}
	case protocol.CommandResidentPin:
		q := p.(protocol.ResidentPinPayload)
		if !validOfferID(q.OfferID) || !emptyItem(v) {
			return false
		}
		want = domain.SocialResult{OfferID: q.OfferID, Pinned: &q.Pinned}
	case protocol.CommandCollectionClaim:
		q := p.(protocol.CollectionClaimPayload)
		reward, ok := collection.MilestoneRewardForSchema(collection.UnitSchemaVersion, q.MilestoneID)
		category, _, _ := strings.Cut(q.MilestoneID, ":")
		// Only authored groups parse as successful receipt claims. The server
		// owns Nature readiness; this validator checks exact arithmetic/shape.
		if !ok || (category != "crops" && category != "animals" && category != "processed" && category != "fish" && category != "nature") || !emptyItem(v) || !positive(x.CoinDelta) || x.CoinDelta != reward.Coins {
			return false
		}
		want = domain.SocialResult{MilestoneID: q.MilestoneID, CoinDelta: x.CoinDelta}
	case protocol.CommandCollectionObserve:
		q := p.(protocol.CollectionObservePayload)
		obs, ok := protocol.NatureObservationID(q.FixtureID)
		if !ok || !emptyItem(v) {
			return false
		}
		want = domain.SocialResult{FixtureID: q.FixtureID, ObservationID: obs}
	default:
		return false
	}
	return reflect.DeepEqual(*x, want)
}

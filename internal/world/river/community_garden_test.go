package river

import (
	fx "cozyfarm.local/golang/internal/testfixture/garden"
	"encoding/json"
	"reflect"
	"testing"
)

func gardenTestTown(t testing.TB, s *State) {
	t.Helper()
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town entry")
	}
	for i, p := range fx.RouteFromArrival {
		goal := At(p[0], p[1]).Center()
		if i == 0 && s.Player != goal {
			t.Fatal("unexpected arrival", s.Player)
		}
		for s.Player != goal {
			dx, dy := goal.X-s.Player.X, goal.Y-s.Player.Y
			dx = max(-2., min(2., dx))
			dy = max(-2., min(2., dy))
			old := s.Player
			s.Move(dx, dy)
			if s.Player == old {
				t.Fatal("garden walk blocked", p, s.Player)
			}
		}
	}
	if s.NearbyVenue() != GardenBoardID {
		t.Fatal("authored board", s.NearbyVenue())
	}
}
func gardenTestLeave(t testing.TB, s *State) {
	t.Helper()
	s.Player = TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("town exit")
	}
}
func gardenTestFund(t testing.TB, s *State) {
	t.Helper()
	for _, k := range gardenMaterials {
		q, e := s.PreviewGardenDonate(k, gardenCost().get(k))
		if e != nil {
			t.Fatal(k, e)
		}
		if _, e = s.CommitGardenDonate(q); e != nil {
			t.Fatal(k, e)
		}
	}
}
func gardenTestState(t testing.TB) *State {
	t.Helper()
	s := New()
	s.Wood = 20
	s.Coins = 120
	s.Economy.Bag[StoneItem] = 8
	s.Economy.Bag[ProduceItem(CropWheat)] = 6
	gardenTestTown(t, s)
	return s
}
func gardenTestBytes(t testing.TB, s *State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func gardenTestUnchanged(t testing.TB, s *State, b []byte) {
	t.Helper()
	if !reflect.DeepEqual(b, gardenTestBytes(t, s)) {
		t.Fatal("read/error mutated persistent state")
	}
}

func TestCommunityGardenMissingBoardFailsClosed(t *testing.T) {
	fx.ActivateWithout(t)
	s := New()
	before := gardenTestBytes(t, s)
	v := s.CommunityGardenView()
	if v.Phase != GardenFunding || v.ClaimDisabled != GardenUnavailable || v.Lines[0].Disabled != GardenUnavailable || v.NearBoard || v.SeedReward != gardenReward() {
		t.Fatal(v)
	}
	if _, e := s.PreviewGardenDonate(GardenWood, 1); GardenReason(e) != GardenUnavailable {
		t.Fatal(e)
	}
	if _, e := s.PreviewGardenClaim(); GardenReason(e) != GardenUnavailable {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, before)
}

func TestCommunityGardenDonateAtomicQuotesAndLocation(t *testing.T) {
	fx.Activate(t)
	s := gardenTestState(t)
	b := gardenTestBytes(t, s)
	v := s.CommunityGardenView()
	if v.Phase != GardenFunding || !v.NearBoard || v.Lines[0].Max != 20 || s.CommunityGarden != nil {
		t.Fatal(v)
	}
	gardenTestUnchanged(t, s, b)
	for _, x := range []struct {
		k   GardenMaterial
		n   int
		why GardenBlockReason
	}{{"gold", 1, GardenInvalidMaterial}, {GardenWood, 0, GardenInvalidQuantity}, {GardenStone, -1, GardenInvalidQuantity}, {GardenCoins, 121, GardenOverNeed}, {GardenWheat, 7, GardenOverNeed}} {
		if _, e := s.PreviewGardenDonate(x.k, x.n); GardenReason(e) != x.why {
			t.Fatal(x, e)
		}
		gardenTestUnchanged(t, s, b)
	}
	// Shipping/shed/escrow are not part of Owned. Put wheat in shipping, leaving none in bag.
	gardenTestLeave(t, s)
	if !s.Ship(ProduceItem(CropWheat), 6) {
		t.Fatal("shipping fixture")
	}
	gardenTestTown(t, s)
	s.Wood = 0
	s.Coins = 0
	s.Economy.Bag[StoneItem] = 0
	b = gardenTestBytes(t, s)
	for _, k := range gardenMaterials {
		q, e := s.PreviewGardenDonate(k, 1)
		if q != nil || GardenReason(e) != GardenInsufficient {
			t.Fatal(k, e)
		}
		gardenTestUnchanged(t, s, b)
	}
	s.Wood = 20
	s.Coins = 120
	s.Economy.Bag[StoneItem] = 8
	s.Economy.Bag[ProduceItem(CropWheat)] = 6
	b = gardenTestBytes(t, s)
	q, e := s.PreviewGardenDonate(GardenWood, 7)
	if e != nil {
		t.Fatal(e)
	}
	other, _ := s.PreviewGardenDonate(GardenWood, 7)
	qq := q.Quote()
	if qq.Before.Lines[0].Donated != 0 || qq.After.Lines[0].Donated != 7 || qq.After.Lines[0].Owned != 13 || qq.After.Lines[0].Max != 13 || qq.Economy.WoodAfter != 13 {
		t.Fatal(qq)
	}
	qq.After.Lines[0].Donated = 99
	qq.Economy.Transaction.WoodDelta = -99
	gardenTestUnchanged(t, s, b)
	q.Cancel()
	if _, e = s.CommitGardenDonate(q); GardenReason(e) != GardenStale {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
	// Location changes after preview invalidate the ticket permanently.
	s.Player = TownExit().Center()
	b = gardenTestBytes(t, s)
	if _, e = s.CommitGardenDonate(other); GardenReason(e) != GardenWrongLocation {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
	s.Player = At(4, 43).Center()
	if _, e = s.CommitGardenDonate(other); GardenReason(e) != GardenStale {
		t.Fatal(e)
	}
	q, _ = s.PreviewGardenDonate(GardenWood, 7)
	other, _ = s.PreviewGardenDonate(GardenWood, 7)
	copyTicket := *q
	seq := s.Economy.TransactionSeq
	r, e := s.CommitGardenDonate(q)
	if e != nil || r.Event.Sequence != seq+1 || r.Event.Transaction.SourceID != "project:community_garden:donate:wood" || r.Event.Transaction.EventKind != EventTransaction || r.Quantity != 7 || r.PhaseAfter != GardenFunding || s.Wood != 13 || s.CommunityGarden.Donated.Wood != 7 {
		t.Fatal(r, e)
	}
	b = gardenTestBytes(t, s)
	for _, ticket := range []*GardenDonateTicket{other, &copyTicket, q} {
		if _, e = s.CommitGardenDonate(ticket); GardenReason(e) != GardenStale {
			t.Fatal(e)
		}
		gardenTestUnchanged(t, s, b)
	}
	if _, e = s.PreviewGardenDonate(GardenWood, 14); GardenReason(e) != GardenOverNeed {
		t.Fatal(e)
	}
	if s.ShipQty(ProduceItem(CropWheat)) != 6 {
		t.Fatal("shipping altered")
	}
	// Snapshot price follows saved cost, not current prototype defaults.
	s.CommunityGarden.Cost.Wood = 21
	if s.CommunityGardenView().Lines[0].Required != 21 {
		t.Fatal("cost snapshot lost")
	}
}

func TestCommunityGardenDawnAndClaimsNormalDense(t *testing.T) {
	fx.Activate(t)
	for _, dense := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "dense"}[dense], func(t *testing.T) {
			s := gardenTestState(t)
			s.Advance(Day - 1)
			if s.Minutes%Day != 359 {
				t.Fatal(s.Minutes)
			}
			// Dense path selected only at >=64 fields and >=60 minutes. Existing
			// legal plots remain unchanged; synthetic extra bare cells only select loop.
			if dense {
				for i := 0; len(s.Fields) < 64 && i < Size; i++ {
					p := From(i)
					if Land(p) == Grass && s.Index(p) < 0 {
						if _, ok := s.Fields[i]; !ok {
							s.Fields[i] = Plot{Bare: true}
						}
					}
				}
			}
			gardenTestFund(t, s)
			ready := s.CommunityGarden.ReadyMinute
			if ready != s.Minutes+1 || s.CommunityGarden.Phase != GardenConstruction {
				t.Fatal(s.CommunityGarden)
			}
			seq := s.Economy.TransactionSeq
			before := gardenTestBytes(t, s)
			for range 3 {
				s.CommunityGardenView()
			}
			gardenTestUnchanged(t, s, before)
			gardenTestLeave(t, s)
			if dense {
				s.Advance(2*Day + 60)
			} else {
				s.Advance(1)
			}
			if s.CommunityGarden.Phase != GardenCompleted || s.CommunityGarden.CompletedMinute != ready || s.CommunityGarden.NextClaimDawnDay != careDay(ready) || s.Economy.TransactionSeq != seq || !s.CommunityGardenView().InaugurationPending {
				t.Fatal(s.CommunityGarden)
			}
			if s.MarkGardenInaugurationSeen() {
				t.Fatal("marked outside town")
			}
			gardenTestTown(t, s)
			if !s.MarkGardenInaugurationSeen() || s.MarkGardenInaugurationSeen() || s.Economy.TransactionSeq != seq {
				t.Fatal("ceremony replay")
			}
			seed := SeedItem(CropWheat)
			s.Economy.Bag = map[FarmItem]int{StoneItem: BagSlots * StackLimit}
			b := gardenTestBytes(t, s)
			if v := s.CommunityGardenView(); !v.ClaimReady || v.CanCarry || v.ClaimDisabled != GardenBagFull {
				t.Fatal(v)
			}
			if _, e := s.PreviewGardenClaim(); GardenReason(e) != GardenBagFull {
				t.Fatal(e)
			}
			gardenTestUnchanged(t, s, b)
			s.Economy.Bag[StoneItem] = (BagSlots - 1) * StackLimit
			q, e := s.PreviewGardenClaim()
			if e != nil {
				t.Fatal(e)
			}
			copyQ := *q
			quote := q.Quote()
			quote.Economy.Transaction.Outputs[0].Quantity = 99
			d := careDay(s.Minutes)
			r, e := s.CommitGardenClaim(q)
			if e != nil || r.Reward != gardenReward() || r.Event.Transaction.EventKind != EventTransaction || r.Event.Transaction.SourceID != "project:community_garden:claim" || s.BagQty(seed) != 3 || s.CommunityGarden.NextClaimDawnDay != d+3 || s.Economy.TransactionSeq != seq+1 {
				t.Fatal(r, e)
			}
			b = gardenTestBytes(t, s)
			if _, e = s.CommitGardenClaim(&copyQ); GardenReason(e) != GardenStale {
				t.Fatal(e)
			}
			if _, e = s.PreviewGardenClaim(); GardenReason(e) != GardenCooldown {
				t.Fatal(e)
			}
			gardenTestUnchanged(t, s, b)
			s.Advance(360 + (d+3)*Day - s.Minutes - 1)
			if s.CommunityGardenView().ClaimReady {
				t.Fatal("eligible early")
			}
			s.Advance(1)
			if !s.CommunityGardenView().ClaimReady {
				t.Fatal("not eligible on dawn")
			}
			s.Advance(9 * Day)
			q, e = s.PreviewGardenClaim()
			if e != nil {
				t.Fatal(e)
			}
			r, e = s.CommitGardenClaim(q)
			if e != nil || s.BagQty(seed) != 6 || r.Quantity != 3 || s.Economy.TransactionSeq != seq+2 {
				t.Fatal("accumulated or duplicate reward", r, e)
			}
		})
	}
	// Exactly at 06:00 the next completion is tomorrow, not today.
	s := gardenTestState(t)
	gardenTestFund(t, s)
	if s.CommunityGarden.ReadyMinute != s.Minutes+Day {
		t.Fatal(s.CommunityGarden)
	}
}

func TestCommunityGardenInvalidSnapshotsAndLoadReconcile(t *testing.T) {
	fx.Activate(t)
	s := gardenTestState(t)
	gardenTestFund(t, s)
	valid := cloneGarden(s.CommunityGarden)
	for name, mut := range map[string]func(*GardenProgress){"id": func(p *GardenProgress) { p.ID = "unknown" }, "version": func(p *GardenProgress) { p.SchemaVersion = 2 }, "phase": func(p *GardenProgress) { p.Phase = "unknown" }, "negative": func(p *GardenProgress) { p.Donated.Wheat = -1 }, "over": func(p *GardenProgress) { p.Donated.Wood++ }, "wrong_ready": func(p *GardenProgress) { p.ReadyMinute++ }, "early_marker": func(p *GardenProgress) { p.InaugurationSeen = true }, "early_claim": func(p *GardenProgress) { x := 0; p.LastClaimDawnDay = &x }} {
		t.Run(name, func(t *testing.T) {
			p := cloneGarden(valid)
			mut(p)
			s.CommunityGarden = p
			if s.ValidateLoaded() == nil {
				t.Fatal("accepted malformed snapshot")
			}
		})
	}
	s.CommunityGarden = cloneGarden(valid)
	s.Advance(Day)
	completed := cloneGarden(s.CommunityGarden)
	s.CommunityGarden = cloneGarden(valid)
	seq := s.Economy.TransactionSeq
	if s.Validate() == nil {
		t.Fatal("overdue construction accepted as current write")
	}
	if e := s.ValidateLoaded(); e != nil || !reflect.DeepEqual(s.CommunityGarden, completed) || s.Economy.TransactionSeq != seq || s.CommunityGarden.InaugurationSeen {
		t.Fatal(e, s.CommunityGarden)
	}
	// Full world validation must precede reconciliation.
	s.CommunityGarden = cloneGarden(valid)
	s.Level = 99
	if e := s.ValidateLoaded(); e == nil || s.CommunityGarden.Phase != GardenConstruction {
		t.Fatal("reconciled invalid farm", e)
	}
}

func TestCommunityGardenClaimFreshCapacityAndStaleTransactions(t *testing.T) {
	fx.Activate(t)
	s := gardenTestState(t)
	gardenTestFund(t, s)
	s.Advance(Day)
	seed := SeedItem(CropWheat)
	// A full nominal bag with two free spaces in the existing seed stack
	// cannot accept a three-seed reward. The failed action leaves eligibility.
	s.Economy.Bag = map[FarmItem]int{seed: BagSlots*StackLimit - 2}
	b := gardenTestBytes(t, s)
	if _, e := s.PreviewGardenClaim(); GardenReason(e) != GardenBagFull {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
	s.Economy.Bag[seed]--
	q, e := s.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	other, e := s.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	q.Cancel()
	b = gardenTestBytes(t, s)
	if _, e = s.CommitGardenClaim(q); GardenReason(e) != GardenStale {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
	// A separate B0 transaction fills that last headroom after quote. The
	// older claim must not consume a day, mutate state or grant partial seeds.
	tx, e := s.PreviewEconomyTransaction(EconomyTransaction{Outputs: []ItemAmount{{Item: seed, Quantity: 1}}, EventKind: EventTransaction, SourceID: "test:separate"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitEconomyTransaction(tx); e != nil {
		t.Fatal(e)
	}
	b = gardenTestBytes(t, s)
	if _, e = s.CommitGardenClaim(other); GardenReason(e) != GardenStale {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
	s.Economy.Bag[seed]--
	q, e = s.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	other, e = s.PreviewGardenClaim()
	if e != nil {
		t.Fatal(e)
	}
	seq := s.Economy.TransactionSeq
	r, e := s.CommitGardenClaim(q)
	if e != nil || r.Event.Sequence != seq+1 || s.BagQty(seed) != BagSlots*StackLimit {
		t.Fatal(r, e)
	}
	b = gardenTestBytes(t, s)
	if _, e = s.CommitGardenClaim(other); GardenReason(e) != GardenStale {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
}

func TestCommunityGardenDawnOverflowAndInvalidFutureClaim(t *testing.T) {
	fx.Activate(t)
	s := gardenTestState(t)
	for _, k := range []GardenMaterial{GardenWood, GardenStone, GardenWheat} {
		q, e := s.PreviewGardenDonate(k, gardenCost().get(k))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.CommitGardenDonate(q); e != nil {
			t.Fatal(e)
		}
	}
	// Last funding cannot compute a future dawn outside int range. No debit.
	const maxInt = int(^uint(0) >> 1)
	s.Minutes = maxInt
	b := gardenTestBytes(t, s)
	if _, e := s.PreviewGardenDonate(GardenCoins, 120); GardenReason(e) != GardenInvalidState {
		t.Fatal(e)
	}
	gardenTestUnchanged(t, s, b)
	// Completed snapshot must reject a claim in the future, incorrectly
	// recorded cooldown, completed timestamp mismatch and invalid cost.
	s.Minutes = 360
	q, e := s.PreviewGardenDonate(GardenCoins, 120)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitGardenDonate(q); e != nil {
		t.Fatal(e)
	}
	s.Advance(Day)
	orig := cloneGarden(s.CommunityGarden)
	for name, mut := range map[string]func(*GardenProgress){"future": func(p *GardenProgress) {
		x := careDay(s.Minutes) + 1
		p.LastClaimDawnDay = &x
		p.NextClaimDawnDay = x + 3
	}, "cooldown": func(p *GardenProgress) { p.NextClaimDawnDay++ }, "completion": func(p *GardenProgress) { p.CompletedMinute++ }, "cap": func(p *GardenProgress) { p.Cost.Wood = ledgerLimit + 1 }} {
		t.Run(name, func(t *testing.T) {
			s.CommunityGarden = cloneGarden(orig)
			mut(s.CommunityGarden)
			if s.ValidateLoaded() == nil {
				t.Fatal("accepted corrupt completion")
			}
		})
	}
}

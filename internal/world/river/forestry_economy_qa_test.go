package river

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"testing"

	c "cozyfarm.local/golang/content/river"
)

// These independent QA cases exercise the production quote/ticket path,
// including exact-delta assertions rather than direct stock grants.
func treeEconomyReject(t *testing.T, s *State, req TreeActionRequest) {
	t.Helper()
	before := townBytes(t, s)
	q, e := s.QuoteTreeAction(req)
	if !errors.Is(e, ErrTreeUnavailable) || q.Ready || q.Reason == "" {
		t.Fatalf("invalid quote %+v: %+v %v", req, q, e)
	}
	if ticket, e := s.BeginTreeAction(req); ticket != nil || !errors.Is(e, ErrTreeUnavailable) {
		t.Fatalf("invalid ticket %+v: %v", ticket, e)
	}
	if !bytes.Equal(before, townBytes(t, s)) {
		t.Fatalf("rejected action changed durable state: %+v", req)
	}
}
func treeEconomyRejectTicket(t *testing.T, s *State, ticket *TreeTicket) {
	t.Helper()
	before := townBytes(t, s)
	for range 2 {
		if _, e := s.CommitTreeAction(ticket); !errors.Is(e, ErrTreeStale) || !bytes.Equal(before, townBytes(t, s)) {
			t.Fatalf("stale/replay changed durable state: %v", e)
		}
	}
}

func TestForestryEconomyAllSpeciesPriceAndCap9999(t *testing.T) {
	for _, tc := range []struct {
		id                 string
		kind               Kind
		price, days, yield int
	}{{"tree.oak", Oak, 3, 3, 2}, {"tree.birch", Birch, 5, 4, 3}, {"tree.spruce", Spruce, 7, 5, 4}} {
		t.Run(tc.id, func(t *testing.T) {
			s := New()
			req := TreeActionRequest{Action: TreeBuy, Species: tc.id, Quantity: 1}
			treeEconomyReject(t, s, req)
			forestryVisit(t, s)
			if s.NearbyVenue() != "seed-house" || s.NearbyTownService() != "seed_shop" || s.NearbyResident() != "lien" {
				t.Fatalf("wrong counter witness venue=%s service=%s resident=%s", s.NearbyVenue(), s.NearbyTownService(), s.NearbyResident())
			}
			s.Coins = tc.price - 1
			treeEconomyReject(t, s, req)
			s.Coins = MaxTreeStock * tc.price
			for _, n := range []int{math.MinInt, -1, 0, MaxTreeStock + 1, math.MaxInt} {
				invalid := req
				invalid.Quantity = n
				treeEconomyReject(t, s, invalid)
			}
			bad := req
			bad.Species = "tree.unregistered"
			treeEconomyReject(t, s, bad)
			req.Quantity = MaxTreeStock - 1
			before := townBytes(t, s)
			oldStock, oldWood, oldHarvest := s.Stock, s.Wood, s.Harvest
			bag := map[FarmItem]int{}
			for i, n := range s.Economy.Bag {
				bag[i] = n
			}
			seq := s.Economy.TransactionSeq
			q, e := s.QuoteTreeAction(req)
			if e != nil || !q.Ready || q.Species.Kind != tc.kind || q.Species.GrowDays != tc.days || q.Species.WoodYield != tc.yield || q.UnitPrice != tc.price || q.Total != (MaxTreeStock-1)*tc.price || q.StockBefore != 0 || q.StockAfter != MaxTreeStock-1 || q.CoinsAfter != tc.price || q.CoinsBefore != MaxTreeStock*tc.price || q.Venue != "seed-house" {
				t.Fatalf("price/catalog quote mismatch %+v %v", q, e)
			}
			ticket, e := s.BeginTreeAction(req)
			if e != nil {
				t.Fatal(e)
			}
			alias := *ticket
			s.CancelTreeAction(&alias)
			treeEconomyRejectTicket(t, s, ticket)
			if !bytes.Equal(before, townBytes(t, s)) || s.Forestry != nil || s.Version != 2 || s.Economy.TransactionSeq != seq {
				t.Fatal("preview/cancel allocated durable tree state")
			}
			ticket, e = s.BeginTreeAction(req)
			if e != nil {
				t.Fatal(e)
			}
			alias = *ticket
			if _, e = s.CommitTreeAction(ticket); e != nil {
				t.Fatal(e)
			}
			treeEconomyRejectTicket(t, s, &alias)
			if s.Version != ForestrySaveVersion || s.Coins != tc.price || s.TreeStock(tc.id) != MaxTreeStock-1 || s.Forestry.NextTreeID != 0 || s.Stock != oldStock || !reflect.DeepEqual(bag, s.Economy.Bag) || s.Wood != oldWood || s.Harvest != oldHarvest || s.Economy.TransactionSeq != seq+1 {
				t.Fatal("purchase crossed ledgers or mischarged exact price")
			}
			invalid := req
			invalid.Quantity = 2
			treeEconomyReject(t, s, invalid)
			req.Quantity = 1
			forestryAction(t, s, req)
			if s.TreeStock(tc.id) != MaxTreeStock || s.Coins != 0 || s.Economy.TransactionSeq != seq+2 {
				t.Fatal("exact stock cap/wallet")
			}
			s.Coins = tc.price
			treeEconomyReject(t, s, req) // cap alone, not insufficient funds
			if e := s.Validate(); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestForestryEconomyVenueZoneAndWrongMerchant(t *testing.T) {
	s := New()
	req := TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 1}
	treeEconomyReject(t, s, req)
	forestryVisit(t, s)
	lienPos := s.Player
	for _, n := range c.Active().Town.Residents {
		if n.ID == "hai" {
			s.Player = townCell(n.Cell).Center()
			if s.NearbyResident() != "hai" {
				t.Fatal("wrong merchant witness")
			}
			treeEconomyReject(t, s, req)
		}
	}
	s.Player = TownExit().Center()
	if !s.InTown() {
		t.Fatal("not town")
	}
	treeEconomyReject(t, s, req)
	s.Player = lienPos
	zone := s.TownVisit.Zone
	s.TownVisit.Zone = "qa-other-zone"
	treeEconomyReject(t, s, req)
	s.TownVisit.Zone = zone
	forestryAction(t, s, req)
	forestryLeave(t, s)
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() {
		t.Fatal("interior entry")
	}
	treeEconomyReject(t, s, req)
	treeEconomyReject(t, s, TreeActionRequest{Action: TreePlace, Species: req.Species, ToCell: At(80, 120)})
	if !s.LeaveInterior() {
		t.Fatal("interior exit")
	}
}

func TestForestryEconomyPurchaseStaleness(t *testing.T) {
	for _, name := range []string{"wallet", "stock", "day", "sequence", "venue", "zone", "new-session", "depart-and-return"} {
		t.Run(name, func(t *testing.T) {
			s := New()
			forestryVisit(t, s)
			req := TreeActionRequest{Action: TreeBuy, Species: "tree.spruce", Quantity: 1}
			forestryAction(t, s, req)
			ticket, e := s.BeginTreeAction(req)
			if e != nil {
				t.Fatal(e)
			}
			switch name {
			case "wallet":
				s.Coins++
			case "stock":
				s.Forestry.Stock[req.Species]++ // isolate stock-witness drift even without a transaction sequence change
			case "day":
				s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
			case "sequence":
				s.Economy.TransactionSeq++
			case "venue":
				s.Player = TownExit().Center()
			case "zone":
				s.TownVisit.Zone = "qa-other-zone"
			case "new-session":
				copy := *s
				s = &copy
			case "depart-and-return":
				forestryLeave(t, s)
				forestryVisit(t, s)
			}
			treeEconomyRejectTicket(t, s, ticket)
		})
	}
}

func TestForestryEconomyPlantMoveReturnExactStockAndTarget(t *testing.T) {
	s := cleanPastureFixture(t)
	forestryVisit(t, s)
	forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 3})
	forestryLeave(t, s)
	req := TreeActionRequest{Action: TreePlace, Species: "tree.oak"}
	req.ToCell = forestrySpot(t, s, req)
	t0, e := s.BeginTreeAction(req)
	if e != nil {
		t.Fatal(e)
	}
	alias := *t0
	t0.Cancel()
	treeEconomyRejectTicket(t, s, &alias)
	oldCoins, oldStock, oldFields := s.Coins, s.Stock, len(s.Fields)
	a := forestryAction(t, s, req).Tree
	if a.ID != 1 || a.Cell != req.ToCell || s.TreeStock(req.Species) != 2 || s.Index(a.Cell) < 0 {
		t.Fatal("placement didn't commit once")
	}
	// Same target is now occupied; wrong ID and wrong species cannot move/return it.
	treeEconomyReject(t, s, req)
	move := TreeActionRequest{Action: TreeMove, TreeID: a.ID, FromCell: a.Cell}
	move.ToCell = forestrySpot(t, s, move)
	bad := move
	bad.TreeID++
	treeEconomyReject(t, s, bad)
	bad = move
	bad.Species = "tree.birch"
	treeEconomyReject(t, s, bad)
	bad = move
	bad.ToCell = s.Objects[0].Foot
	treeEconomyReject(t, s, bad)
	pending, e := s.BeginTreeAction(move)
	if e != nil {
		t.Fatal(e)
	}
	moved := forestryAction(t, s, move).Tree
	treeEconomyRejectTicket(t, s, pending)
	if moved.ID != a.ID || moved.Cell != move.ToCell || moved.PlantedMinute != a.PlantedMinute || moved.MidDawn != a.MidDawn || moved.MatureDawn != a.MatureDawn || s.Index(a.Cell) >= 0 || s.TreeStock(req.Species) != 2 {
		t.Fatal("relocation lost stable identity/age/grid/stock")
	}
	staleReturn := TreeActionRequest{Action: TreeReturn, TreeID: a.ID, FromCell: a.Cell}
	treeEconomyReject(t, s, staleReturn)
	goodReturn := staleReturn
	goodReturn.FromCell = moved.Cell
	forestryAction(t, s, goodReturn)
	if s.TreeStock(req.Species) != 3 || s.Index(moved.Cell) >= 0 || s.Forestry.NextTreeID != 1 || s.Coins != oldCoins || s.Stock != oldStock || len(s.Fields) != oldFields {
		t.Fatal("same-day return didn't conserve stock/grid/ledger")
	}
	treeEconomyReject(t, s, goodReturn)
	next := forestryAction(t, s, req).Tree
	if next.ID != 2 {
		t.Fatal("reused retired identity")
	}
	afterDawnReturn := TreeActionRequest{Action: TreeReturn, TreeID: next.ID, FromCell: next.Cell}
	ticket, e := s.BeginTreeAction(afterDawnReturn)
	if e != nil {
		t.Fatal(e)
	}
	s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
	treeEconomyRejectTicket(t, s, ticket)
	treeEconomyReject(t, s, afterDawnReturn)
	if s.TreeStock(req.Species) != 2 || s.Routes() != "" || s.Validate() != nil {
		t.Fatal("stale return changed farm")
	}
}

func TestForestryEconomyMatureHarvestAllSpecies(t *testing.T) {
	for _, tc := range []struct {
		id          string
		days, yield int
	}{{"tree.oak", 3, 2}, {"tree.birch", 4, 3}, {"tree.spruce", 5, 4}} {
		t.Run(tc.id, func(t *testing.T) {
			s := cleanPastureFixture(t)
			forestryVisit(t, s)
			forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: tc.id, Quantity: 1})
			forestryLeave(t, s)
			req := TreeActionRequest{Action: TreePlace, Species: tc.id}
			req.ToCell = forestrySpot(t, s, req)
			v := forestryAction(t, s, req).Tree
			if v.Stage != TreeYoung || v.WoodYield != 0 || v.MatureDawn-careDay(v.PlantedMinute) != tc.days {
				t.Fatal(v)
			}
			s.Advance(v.MatureDawn*Day + 359 - s.Minutes)
			if p, _ := s.TreeView(v.ID); p.Stage == TreeMature || p.WoodYield != 0 {
				t.Fatal("matured too early", p)
			}
			s.Advance(1)
			if p, _ := s.TreeView(v.ID); p.Stage != TreeMature || p.WoodYield != tc.yield || p.HitsRemaining != 3 {
				t.Fatal("mature threshold/yield", p)
			}
			treasury, wood := s.Coins, s.Wood
			beforeID := s.NextWoodID
			forestryNear(t, s, v.Cell)
			for hit := 1; hit <= 3; hit++ {
				if s.Use(Clear, v.Cell, At(-1, 0), 0) != 1 {
					t.Fatal("axe refused", hit)
				}
				if hit < 3 && (len(s.WoodDrops) != 0 || s.Wood != wood) {
					t.Fatal("early output")
				}
			}
			if len(s.WoodDrops) != tc.yield || s.NextWoodID != beforeID+uint64(tc.yield) || s.Wood != wood || s.Coins != treasury || s.TreeStock(tc.id) != 0 || s.Index(v.Cell) >= 0 {
				t.Fatal("mature yield duplicated or skipped physical drops")
			}
			s.Player = v.Cell.Center()
			picked := 0
			for range 120 {
				picked += s.StepWoodDrops()
			}
			if picked != tc.yield || len(s.WoodDrops) != 0 || s.Wood != wood+tc.yield || s.StepWoodDrops() != 0 || s.Use(Clear, v.Cell, At(-1, 0), 0) != 0 {
				t.Fatalf("pickup/replay mismatch picked=%d want=%d", picked, tc.yield)
			}
			if e := s.Validate(); e != nil {
				t.Fatal(e)
			}
		})
	}
}

// Crossing a zone must retire the UI/route authorization even if the player
// returns to the same farm on the same day with unchanged balances and stock.
func TestForestryEconomyFarmTicketExpiresAcrossTravel(t *testing.T) {
	for _, action := range []TreeAction{TreePlace, TreeMove, TreeReturn} {
		t.Run(map[TreeAction]string{TreePlace: "place", TreeMove: "move", TreeReturn: "return"}[action], func(t *testing.T) {
			s := cleanPastureFixture(t)
			forestryVisit(t, s)
			forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 2})
			forestryLeave(t, s)
			place := TreeActionRequest{Action: TreePlace, Species: "tree.oak"}
			place.ToCell = forestrySpot(t, s, place)
			req := place
			if action != TreePlace {
				v := forestryAction(t, s, place).Tree
				req = TreeActionRequest{Action: action, TreeID: v.ID, FromCell: v.Cell}
				if action == TreeMove {
					req.ToCell = forestrySpot(t, s, req)
				}
			}
			ticket, e := s.BeginTreeAction(req)
			if e != nil {
				t.Fatal(e)
			}
			forestryVisit(t, s)
			forestryLeave(t, s)
			treeEconomyRejectTicket(t, s, ticket)
		})
	}
}

func TestForestryEconomyFullStockRejectsSameDayReturn(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Coins = MaxTreeStock*3 + 3
	forestryVisit(t, s)
	purchase := TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: MaxTreeStock}
	forestryAction(t, s, purchase)
	forestryLeave(t, s)
	place := TreeActionRequest{Action: TreePlace, Species: purchase.Species}
	place.ToCell = forestrySpot(t, s, place)
	v := forestryAction(t, s, place).Tree
	if s.TreeStock(purchase.Species) != MaxTreeStock-1 {
		t.Fatal("place stock")
	}
	forestryVisit(t, s)
	purchase.Quantity = 1
	forestryAction(t, s, purchase)
	forestryLeave(t, s)
	if s.TreeStock(purchase.Species) != MaxTreeStock || s.Coins != 0 {
		t.Fatal("refill exact cap")
	}
	treeEconomyReject(t, s, TreeActionRequest{Action: TreeReturn, TreeID: v.ID, FromCell: v.Cell})
	now, ok := s.TreeView(v.ID)
	if !ok || now.Cell != v.Cell || now.CanReturn || s.TreeStock(purchase.Species) != MaxTreeStock {
		t.Fatal("full-stock return destroyed tree or exceeded cap")
	}
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
}

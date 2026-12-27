package river

import (
	"bytes"
	"errors"
	"math"
	"testing"

	c "cozyfarm.local/golang/content/river"
	fx "cozyfarm.local/golang/internal/testfixture/interior"
)

func forestryAction(t testing.TB, s *State, req TreeActionRequest) TreeActionResult {
	t.Helper()
	tk, err := s.BeginTreeAction(req)
	if err != nil {
		q, _ := s.QuoteTreeAction(req)
		t.Fatalf("begin %+v: %v %s", req, err, q.Reason)
	}
	out, err := s.CommitTreeAction(tk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitTreeAction(tk); !errors.Is(err, ErrTreeStale) {
		t.Fatal("replay", err)
	}
	return out
}

func forestryVisit(t testing.TB, s *State) {
	t.Helper()
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town trip")
	}
	for _, f := range c.Active().Town.Fixtures {
		if f.Service == "seed_shop" {
			s.Player = townCell(*f.Approach).Center()
			if s.NearbyTownService() != "seed_shop" {
				t.Fatal("counter")
			}
			return
		}
	}
	t.Fatal("missing seed shop")
}
func forestryLeave(t testing.TB, s *State) {
	t.Helper()
	s.Player = TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("leave town")
	}
}
func forestrySpot(t testing.TB, s *State, req TreeActionRequest) Cell {
	t.Helper()
	for row := 70; row <= 93; row++ {
		for col := 108; col <= 136; col++ {
			req.ToCell = At(row, col)
			if _, err := s.QuoteTreeAction(req); err == nil {
				return req.ToCell
			}
		}
	}
	t.Fatal("no legal tree site")
	return Cell{}
}
func forestryNear(t testing.TB, s *State, at Cell) {
	t.Helper()
	i := s.Index(at)
	for _, d := range []Cell{At(1, 0), At(0, 1), At(-1, 0), At(0, -1)} {
		s.Player = at.Add(d.Row, d.Col).Center()
		if s.canReachPlantedTree(i) {
			return
		}
	}
	t.Fatal("no valid contact")
}

func TestForestryTypedLifecycleAndNaturalIsolation(t *testing.T) {
	s := cleanPastureFixture(t)
	catalog := TreeCatalog()
	if len(catalog) != 3 || catalog[0].ID != "tree.oak" || catalog[1].UnitPrice != 5 || catalog[2].GrowDays != 5 {
		t.Fatal(catalog)
	}
	catalog[0].ID = "changed"
	if !IsPlantableTreeSpecies("tree.oak") || IsPlantableTreeSpecies("tree.fruit") {
		t.Fatal("catalog mutable or natural type plantable")
	}
	req := TreeActionRequest{Action: TreeBuy, Species: "tree.birch", Quantity: 2}
	before := townBytes(t, s)
	if _, err := s.BeginTreeAction(req); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("remote buy")
	}
	forestryVisit(t, s)
	before = townBytes(t, s)
	tk, err := s.BeginTreeAction(req)
	if err != nil {
		t.Fatal(err)
	}
	tk.Cancel()
	if _, err = s.CommitTreeAction(tk); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("cancel migration")
	}
	forestryAction(t, s, req)
	if s.Version != 8 || s.TreeStock(req.Species) != 2 || s.Coins != 90 || s.Stock[Birch] != 0 {
		t.Fatal("typed purchase")
	}
	forestryLeave(t, s)
	place := TreeActionRequest{Action: TreePlace, Species: req.Species}
	place.ToCell = forestrySpot(t, s, place)
	out := forestryAction(t, s, place)
	v := out.Tree
	if v.ID != 1 || v.Stage != TreeYoung || v.MatureDawn-v.MidDawn != 2 || s.TreeStock(req.Species) != 1 {
		t.Fatal(v)
	}
	if s.Place(Object{Kind: Birch, Foot: At(80, 110), TypeID: req.Species}, -1, true) == "" || s.Remove(s.Index(v.Cell)) {
		t.Fatal("generic planted bypass")
	}
	move := TreeActionRequest{Action: TreeMove, TreeID: v.ID, FromCell: v.Cell}
	move.ToCell = forestrySpot(t, s, move)
	moved := forestryAction(t, s, move).Tree
	if moved.ID != v.ID || moved.MidDawn != v.MidDawn || moved.MatureDawn != v.MatureDawn || s.TreeStock(req.Species) != 1 {
		t.Fatal("move modified typed stock or age")
	}
	ret := TreeActionRequest{Action: TreeReturn, TreeID: v.ID, FromCell: moved.Cell}
	forestryAction(t, s, ret)
	if s.TreeStock(req.Species) != 2 || s.Version != 8 || s.Forestry.NextTreeID != 1 {
		t.Fatal("return history")
	}
	if _, err = s.BeginTreeAction(ret); err == nil {
		t.Fatal("duplicate return")
	}
	place.ToCell = forestrySpot(t, s, place)
	v = forestryAction(t, s, place).Tree
	if v.ID != 2 {
		t.Fatal("reused id")
	}
	forestryNear(t, s, v.Cell)
	wood := s.Wood
	if s.Use(Clear, v.Cell, At(-1, 0), 0) != 1 || s.Index(v.Cell) >= 0 || len(s.WoodDrops) != 0 || s.Wood != wood {
		t.Fatal("immature axe gave reward or retained tree")
	}
	place.ToCell = forestrySpot(t, s, place)
	v = forestryAction(t, s, place).Tree
	s.Advance(v.MidDawn*Day + 360 - s.Minutes - 1)
	if got, _ := s.TreeView(v.ID); got.Stage != TreeYoung {
		t.Fatal("early mid")
	}
	s.Advance(1)
	if got, _ := s.TreeView(v.ID); got.Stage != TreeMid || got.CanReturn {
		t.Fatal("mid boundary/return")
	}
	s.Advance(v.MatureDawn*Day + 360 - s.Minutes)
	if got, _ := s.TreeView(v.ID); got.Stage != TreeMature || got.WoodYield != 3 || got.HitsRemaining != 3 {
		t.Fatal(got)
	}
	forestryNear(t, s, v.Cell)
	for hit := 1; hit <= 3; hit++ {
		if s.Use(Clear, v.Cell, At(-1, 0), 0) != 1 {
			t.Fatal("valid mature hit", hit)
		}
		if hit < 3 && len(s.WoodDrops) != 0 {
			t.Fatal("early yield")
		}
	}
	if s.Index(v.Cell) >= 0 || len(s.WoodDrops) != 3 || s.Wood != wood {
		t.Fatal("mature dropped wrong amount")
	}
	if s.Use(Clear, v.Cell, At(-1, 0), 0) != 0 || len(s.WoodDrops) != 3 {
		t.Fatal("double harvest")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestForestryPlacementRejectsAndStaleTickets(t *testing.T) {
	s := cleanPastureFixture(t)
	forestryVisit(t, s)
	buy := TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 2}
	forestryAction(t, s, buy)
	stale, err := s.BeginTreeAction(buy)
	if err != nil {
		t.Fatal(err)
	}
	forestryLeave(t, s)
	before := townBytes(t, s)
	if _, err = s.CommitTreeAction(stale); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("remote stale buy")
	}
	req := TreeActionRequest{Action: TreePlace, Species: buy.Species}
	for _, p := range []Cell{s.Objects[0].Foot, FarmTownGate(), At(-1, -1), At(59, 94)} {
		req.ToCell = p
		if _, err = s.BeginTreeAction(req); err == nil || !bytes.Equal(before, townBytes(t, s)) {
			t.Fatal("invalid site", p)
		}
	}
	req.ToCell = forestrySpot(t, s, req)
	pending, err := s.BeginTreeAction(req)
	if err != nil {
		t.Fatal(err)
	}
	s.Forestry.NextTreeID = math.MaxUint64
	before = townBytes(t, s)
	if _, err = s.CommitTreeAction(pending); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("id exhaustion spent stock")
	}
	if _, err = s.BeginTreeAction(req); err == nil {
		t.Fatal("exhausted allocation accepted")
	}
}

func TestForestryPenAndSweptAxeGuard(t *testing.T) {
	s, pen, _ := customPastureFixture(t)
	forestryVisit(t, s)
	forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.spruce", Quantity: 1})
	forestryLeave(t, s)
	v, ok := s.PenStatusAt(pen)
	if !ok || len(v.Usable) == 0 {
		t.Fatal("missing custom pasture")
	}
	req := TreeActionRequest{Action: TreePlace, Species: "tree.spruce", ToCell: v.Usable[0]}
	before := townBytes(t, s)
	if _, err := s.BeginTreeAction(req); err == nil || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("blocked pasture placement")
	}
	req.ToCell = forestrySpot(t, s, req)
	tree := forestryAction(t, s, req).Tree
	// Actual reach is bounded to 28px and tests a precise swept sole; moving
	// outside must not create a valid axe hit or a consolation wood drop.
	s.Player = At(10, 10).Center()
	before = townBytes(t, s)
	if s.Use(Clear, tree.Cell, At(-1, 0), 0) != 0 || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("remote planted hit")
	}
	forestryNear(t, s, tree.Cell)
	if s.Use(Clear, tree.Cell, At(-1, 0), 0) != 1 || s.Index(tree.Cell) >= 0 || len(s.WoodDrops) != 0 {
		t.Fatal("local immature hit")
	}
}

func TestForestryActualFenceBlocksReach(t *testing.T) {
	s := cleanPastureFixture(t)
	forestryVisit(t, s)
	forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 1})
	forestryLeave(t, s)
	req := TreeActionRequest{Action: TreePlace, Species: "tree.oak", ToCell: At(80, 120)}
	tree := forestryAction(t, s, req).Tree
	i := s.Index(tree.Cell)
	// Player is 24px east of the root. Both endpoints of her reach
	// are legal apart from the target itself; a fence post in between
	// must block an otherwise viable hit.
	s.Player = tree.Cell.Center()
	s.Player.X += 24
	if !s.canReachPlantedTree(i) {
		t.Fatal("clear reach witness")
	}
	rail := tree.Cell.Add(0, 1)
	s.Stock[Fence]++
	if why := s.Place(Object{Kind: Fence, Foot: rail}, -1, true); why != "" {
		t.Fatal("fence witness", why)
	}
	if !s.Fits(s.Player) || s.canReachPlantedTree(i) {
		t.Fatal("fence did not block legal endpoints")
	}
	before := townBytes(t, s)
	if s.Use(Clear, tree.Cell, At(0, -1), 0) != 0 || !bytes.Equal(before, townBytes(t, s)) {
		t.Fatal("through-fence hit")
	}
	if !s.Remove(s.Index(rail)) {
		t.Fatal("remove witness fence")
	}
	if !s.canReachPlantedTree(i) || s.Use(Clear, tree.Cell, At(0, -1), 0) != 1 {
		t.Fatal("unblocked axe failed")
	}
}

func TestForestryBuyTicketExpiresOnTownDepartureButNotLocalMovement(t *testing.T) {
	s := New()
	forestryVisit(t, s)
	req := TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 1}
	old, err := s.BeginTreeAction(req)
	if err != nil {
		t.Fatal(err)
	}
	forestryLeave(t, s)
	forestryVisit(t, s)
	before := townBytes(t, s)
	if _, err = s.CommitTreeAction(old); !errors.Is(err, ErrTreeStale) || !bytes.Equal(before, townBytes(t, s)) || s.Forestry != nil || s.Version != 2 || s.TreeStock(req.Species) != 0 {
		t.Fatal("old visit bought stock", err)
	}
	if _, err = s.CommitTreeAction(old); !errors.Is(err, ErrTreeStale) {
		t.Fatal("stale replay", err)
	}
	fresh, err := s.BeginTreeAction(req)
	if err != nil {
		t.Fatal(err)
	}
	s.Player.X++
	if s.NearbyTownService() != "seed_shop" {
		t.Fatal("local reach fixture")
	}
	s.Advance(1)
	if _, err = s.CommitTreeAction(fresh); err != nil || s.TreeStock(req.Species) != 1 || s.Coins != 97 || s.Version != 8 {
		t.Fatal("fresh same-visit interaction failed", err)
	}
}

func TestForestryFarmTicketsExpireOnTownAndInteriorRoundTrips(t *testing.T) {
	fx.Activate(t)
	s := cleanPastureFixture(t)
	forestryVisit(t, s)
	forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: 3})
	forestryLeave(t, s)
	p := TreeActionRequest{Action: TreePlace, Species: "tree.oak"}
	p.ToCell = forestrySpot(t, s, p)
	v := forestryAction(t, s, p).Tree
	place := p
	place.ToCell = forestrySpot(t, s, place)
	move := TreeActionRequest{Action: TreeMove, TreeID: v.ID, FromCell: v.Cell}
	move.ToCell = forestrySpot(t, s, move)
	ret := TreeActionRequest{Action: TreeReturn, TreeID: v.ID, FromCell: v.Cell}
	for _, zone := range []string{"town", "interior"} {
		var tickets []*TreeTicket
		for _, req := range []TreeActionRequest{place, move, ret} {
			tk, err := s.BeginTreeAction(req)
			if err != nil {
				t.Fatal(zone, req, err)
			}
			tickets = append(tickets, tk)
		}
		if zone == "town" {
			forestryVisit(t, s)
			forestryLeave(t, s)
		} else {
			s.Player = s.Objects[0].Door().Center()
			if !s.EnterInterior() || !s.LeaveInterior() {
				t.Fatal("interior roundtrip")
			}
		}
		before := townBytes(t, s)
		for _, tk := range tickets {
			if _, err := s.CommitTreeAction(tk); !errors.Is(err, ErrTreeStale) || !bytes.Equal(before, townBytes(t, s)) {
				t.Fatal(zone, tk.Quote(), err)
			}
		}
	}
	// A failed transition is not a new session, and local movement leaves
	// the same-zone placement ticket valid.
	tk, err := s.BeginTreeAction(place)
	if err != nil {
		t.Fatal(err)
	}
	s.Player = s.Objects[0].Door().Add(1, 0).Center()
	if s.TryTravel() || s.EnterInterior() {
		t.Fatal("unexpected successful travel")
	}
	if _, err = s.CommitTreeAction(tk); err != nil || s.TreeStock("tree.oak") != 1 {
		t.Fatal("failed travel invalidated placement", err)
	}
}

func TestForestryFullStockPlaceReturnsExactPostCommitView(t *testing.T) {
	s := cleanPastureFixture(t)
	forestryVisit(t, s)
	s.Coins = MaxTreeStock * 3
	forestryAction(t, s, TreeActionRequest{Action: TreeBuy, Species: "tree.oak", Quantity: MaxTreeStock})
	forestryLeave(t, s)
	req := TreeActionRequest{Action: TreePlace, Species: "tree.oak"}
	req.ToCell = forestrySpot(t, s, req)
	coins := s.Coins
	out := forestryAction(t, s, req)
	actual, ok := s.TreeView(out.Tree.ID)
	if !ok || out.Tree != actual || !actual.CanReturn || s.TreeStock(req.Species) != MaxTreeStock-1 {
		t.Fatal("stale post-commit projection", out.Tree, actual)
	}
	high := s.Forestry.NextTreeID
	forestryAction(t, s, TreeActionRequest{Action: TreeReturn, TreeID: actual.ID, FromCell: actual.Cell})
	if s.TreeStock(req.Species) != MaxTreeStock || s.Forestry.NextTreeID != high || s.Coins != coins {
		t.Fatal("return changed stock ID or wallet")
	}
}

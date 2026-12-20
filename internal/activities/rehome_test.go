package activities

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	w "cozyfarm.local/golang/internal/world"
	"testing"
)

func rehomeFarm(b int) f.State {
	g := f.New()
	g.Level = 4
	g.Player = w.PenPos(b)
	g.AddAnimal(b)
	return g
}
func TestRehomeR21AllSpeciesStatusAndReach(t *testing.T) {
	for b := f.Chicken; b <= f.Bee; b++ {
		g := rehomeFarm(b)
		origin := g
		for _, tc := range []struct {
			a    f.Animal
			want RehomeStatus
		}{
			{f.Animal{Kind: b, Progress: 1}, RehomeReadyProduct},
			{f.Animal{Kind: b, Progress: .9991}, RehomePaidFeed},
			{f.Animal{Kind: b, Progress: .999}, RehomePartialProduct},
			{f.Animal{Kind: b, Feed: 1}, RehomePaidFeed},
			{f.Animal{Kind: b, Progress: .25}, RehomePartialProduct},
			{f.Animal{Kind: b, Feed: -1}, RehomePartialProduct},
			{f.Animal{Kind: b}, RehomeEligible},
		} {
			g = origin
			g.Animals[0] = tc.a
			before := g
			h, s := RehomePreview(&g, b, 0)
			if s != tc.want || h.Armed() != (tc.want == RehomeEligible) || before != g {
				t.Fatal(b, tc, s)
			}
		}
		g.Player.X += 90
		if RehomeDecision(&g, b, 0) != RehomeEligible {
			t.Fatal("inclusive reach", b)
		}
		g.Player.X += .01
		if RehomeDecision(&g, b, 0) != RehomeRemote {
			t.Fatal("remote", b)
		}
		g = origin
		g.Area = f.Town
		if RehomeDecision(&g, b, 0) != RehomeRemote {
			t.Fatal("wrong area", b)
		}
		if RehomeDecision(&g, b, -1) != RehomeInvalid || RehomeDecision(&g, b, 20) != RehomeInvalid || RehomeDecision(&g, b, 1) != RehomeInvalid {
			t.Fatal("invalid slots")
		}
	}
}
func TestRehomeConsumedTokenBindsExactRosterIdentity(t *testing.T) {
	initial := rehomeFarm(f.Chicken)
	for _, test := range []struct {
		mut    func(*f.State)
		status RehomeStatus
	}{
		{func(g *f.State) { g.RosterRevision++ }, RehomeStale},
		{func(g *f.State) { g.AddAnimal(f.Chicken) }, RehomeStale},
		{func(g *f.State) { g.Animals[0].Kind = f.Duck }, RehomeStale},
		{func(g *f.State) { g.Animals[0].Progress = 1 }, RehomeReadyProduct},
		{func(g *f.State) { g.Animals[0].Feed = 1 }, RehomePaidFeed},
		{func(g *f.State) { g.Player.X += 100 }, RehomeRemote},
	} {
		g := initial
		review, _ := RehomePreview(&g, f.Chicken, 0)
		test.mut(&g)
		before := g
		if s := RehomeConfirm(&g, &review); s != test.status || review.Armed() || g != before {
			t.Fatal(s, test.status)
		}
		if RehomeConfirm(&g, &review) != RehomeInvalid {
			t.Fatal("reused rejected consent")
		}
	}
	g := initial
	h, _ := RehomePreview(&g, f.Chicken, 0)
	before := g
	if RehomeConfirm(&g, &h) != RehomeDone || g.Animals[0].Kind != 0 || g.RosterRevision != before.RosterRevision+1 {
		t.Fatal("did not rehome")
	}
	before.Animals[0] = f.Animal{}
	before.RosterRevision++
	if g != before || RehomeConfirm(&g, &h) != RehomeInvalid {
		t.Fatal("collateral loss or receipt replay")
	}
}
func TestRehomeRecoversFullFarmBeeUnlock(t *testing.T) {
	g := f.New()
	g.Level = 3
	g.Player = w.PenPos(f.Chicken)
	for b := f.Chicken; b <= f.Sheep; b++ {
		for i := 0; i < 5; i++ {
			if !g.AddAnimal(b) {
				t.Fatal("cannot prepare full farm")
			}
		}
	}
	g.Level = 4
	if g.AddAnimal(f.Bee) {
		t.Fatal("Go over cap")
	}
	h, s := RehomePreview(&g, f.Chicken, 0)
	if s != RehomeEligible || RehomeConfirm(&g, &h) != RehomeDone {
		t.Fatal("could not reopen")
	}
	g.Coins = 405
	g.Area = f.Town
	g.Player = w.Stalls[trade.Livestock]
	var offer trade.Offer
	for _, o := range trade.Rows(&g, trade.Livestock, false) {
		if o.Item == f.Bee {
			offer = o
		}
	}
	_, bought := trade.Apply(&g, offer)
	if !bought || g.Coins != 0 || g.Animals[0].Kind != f.Bee {
		t.Fatal("failed source endgame recovery")
	}
	g.Area = f.Farm
	g.Player = w.PenPos(f.Chicken)
	if NextRehomeSpecies(&g, f.Chicken, -1) != f.Bee || NextIdle(&g, f.Chicken, 0, RehomeRoster(&g, f.Chicken)) != 1 {
		t.Fatal("roster navigation")
	}
}

func TestRosterRevisionAlsoInvalidatesPartialCollection(t *testing.T) {
	g := penGame()
	q := CollectQuote(&g, f.Chicken)
	if q.Status != Ready {
		t.Fatal(q)
	}
	g.RosterRevision++
	before := g
	if CollectApply(&g, q) || g != before {
		t.Fatal("same-looking reloaded animals used an old fit quote")
	}
}

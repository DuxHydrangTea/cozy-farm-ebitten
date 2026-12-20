package save

import (
	"testing"

	"cozyfarm.local/golang/internal/quests"
)

// Odin-generated V7 includes a previously accepted 2-Egg contract with a frozen
// 60-coin quote and a custom field cell. Carry it through real Go delivery and disk reopen.
func TestImportedOrderCanBeCompletedExactlyOnceAcrossGoReopen(t *testing.T) {
	in := loaded(t, 7)
	if in.Quests[0][0].Status != quests.Active {
		t.Fatal("bad oracle")
	}
	game, e := in.Farm()
	if e != nil {
		t.Fatal(e)
	}
	if game.Quests[0][0] != quests.Record(in.Quests[0][0]) {
		t.Fatal("load regenerated persisted offer")
	}
	coins, eggs := game.Coins, game.Inv[9]
	if !game.Quests.Deliver(0, 0, game.Day, &game.Coins, &game.Inv) {
		t.Fatal("valid imported delivery not ready")
	}
	after, e := FromFarm(game, &in)
	if e != nil {
		t.Fatal(e)
	}
	st, _ := OpenStore(t.TempDir())
	if e = st.SaveNew(after); e != nil {
		t.Fatal(e)
	}
	again, e := st.Load()
	if e != nil {
		t.Fatal(e)
	}
	play, e := again.Farm()
	if e != nil {
		t.Fatal(e)
	}
	if play.Coins != coins+60 || play.Inv[9] != eggs-2 || play.Quests[0][0].Status != quests.Complete || play.Quests[0][0].ClosedDay != play.Day || play.Quests.Deliver(0, 0, play.Day, &play.Coins, &play.Inv) {
		t.Fatal("delivery duplicated or lost")
	}
	if again.Stash != in.Stash || again.FieldCells != in.FieldCells || again.Animals != in.Animals || again.Plots != in.Plots || again.MarketSupplyDay != in.MarketSupplyDay || again.Quests[1] != in.Quests[1] {
		t.Fatal("unrelated fields changed")
	}
	if play.Day == 1000000 {
		t.Fatal("bad fixture")
	}
	play.Day++
	play.Quests.Refresh(play.Day, play.Level)
	if play.Quests[0][0].Status != quests.Offered || play.Quests[0][0].OfferDay != play.Day {
		t.Fatal("receipt failed to renew")
	}
}

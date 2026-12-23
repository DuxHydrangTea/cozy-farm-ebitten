package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

// Recovery replays travel to the same counter as a real player rather than
// directly inserting a seed or dispatching a farm-side purchase.
func (g *riverGame) qaTownSeedTrip(c r.Crop, n int) error {
	if g.farmPanel.open {
		g.farmActivate(fClose)
	}
	if g.mapOpen {
		g.closeRiverMap()
	}
	g.pointer = false
	if err := g.townQAWalk(r.FarmTownGate()); err != nil {
		return err
	}
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || !g.s.InTown() {
		return fmt.Errorf("QA trip could not enter town: %v", err)
	}
	_, counter, err := townQACounter("seed_shop")
	if err != nil {
		return err
	}
	if err = g.townQAWalk(counter); err != nil {
		return err
	}
	if err = g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || !g.townTrade.open {
		return fmt.Errorf("QA shop closed: %v", err)
	}
	if !g.townTradeChoose(r.SeedItem(c)) {
		return fmt.Errorf("QA missing seed: %v", c)
	}
	g.townTradeQty(n)
	if !g.townTradeReview() || !g.townTradeConfirm() {
		return fmt.Errorf("QA shop could not buy %d %s", n, c.Name())
	}
	g.townTradeBack()
	if err = g.townQAWalk(r.TownExit()); err != nil {
		return err
	}
	if err = g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || g.s.InTown() {
		return fmt.Errorf("QA trip did not return to farm: %v", err)
	}
	return nil
}

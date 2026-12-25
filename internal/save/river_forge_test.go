package save

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverForgeObservedSaveOldDefaultAtomicAndNoReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Coins, s.Wood, s.Level, s.Can = 150, 15, 4, 32
	s.Objects[1].Stored = 43
	s.Economy.Bag[r.OreItem] = 4
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(`"toolUpgrades"`)) {
		t.Fatalf("zero-tier old save should omit optional field: %v", err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.ToolUpgrades != (r.ToolProgress{}) {
		t.Fatalf("legacy defaults %v", err)
	}
	if _, err = s.PreviewForgeUpgrade(r.UpgradeAxe); !errors.Is(err, r.ErrToolUpgradeUnavailable) {
		t.Fatal(err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("travel to forge")
	}
	s.Player = r.At(34, 40).Center()
	if !s.Fits(s.Player) || !s.AtForge() {
		t.Fatal("forge approach unreachable")
	}
	lost, err := s.PreviewForgeUpgrade(r.UpgradeAxe)
	if err != nil {
		t.Fatal(err)
	}
	s.Player = r.TownExit().Center()
	if event, err := s.CommitForgeUpgrade(lost); !errors.Is(err, r.ErrToolUpgradeUnavailable) || event.Sequence != 0 {
		s.Player = r.At(34, 40).Center()
		t.Fatal("out-of-reach purchase succeeded", err)
	}
	s.Player = r.At(34, 40).Center()
	ticket, err := s.PreviewForgeUpgrade(r.UpgradeAxe)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := s.CommitForgeUpgrade(ticket)
	if err != nil || ev.Sequence != 1 || ev.Transaction.EventKind != r.EventUpgrade || len(s.WoodDrops) != 0 {
		t.Fatal(ev, err)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Coins != 30 || s.Wood != 5 || s.BagQty(r.OreItem) != 0 || s.ToolUpgrades.Axe != 1 || s.Level != 4 || s.Can != 32 || s.Objects[1].Stored != 43 ||
		s.Economy.TransactionSeq != 1 || !s.AtForge() {
		t.Fatal("real round trip lost cosmetic-independent progress or debits")
	}
	if _, err = s.CommitForgeUpgrade(ticket); !errors.Is(err, r.ErrToolUpgradeStale) {
		t.Fatal("old ticket survived reload", err)
	}
	if _, err = s.PreviewForgeUpgrade(r.UpgradeAxe); !errors.Is(err, r.ErrToolUpgradeMaxed) {
		t.Fatal("tier sold again", err)
	}
	s.ToolUpgrades.Axe = 2
	if err = SaveRiverObserved(path, s, &rev); err == nil {
		t.Fatal("invalid tier saved")
	}
	s, _, err = OpenRiverObserved(path)
	if err != nil || s.ToolUpgrades.Axe != 1 || s.Economy.TransactionSeq != 1 {
		t.Fatal("corrupt write changed valid state", err)
	}
}

// Start with the ordinary starter economy. No injected goods, wallet,
// tool tiers, or growth multiplier. Travel, feed, collect, mining, trade,
// and upgrade use the live domain commands; the test positions the feet
// at valid interaction cells to keep this deterministic (not manual play).
func TestRiverForgeEarnedStarterJourney(t *testing.T) {
	for _, route := range []struct {
		name string
		tool r.UpgradeToolID
		both bool
	}{
		{"axe", r.UpgradeAxe, false}, {"hoe", r.UpgradeHoe, false}, {"both", r.UpgradeAxe, true},
	} {
		tool := route.tool
		t.Run(route.name, func(t *testing.T) {
			s := r.New()
			path := filepath.Join(t.TempDir(), "earned.json")
			if s.Coins != 100 || s.Wood != 12 || s.BagQty(r.OreItem) != 0 || s.DebugGrowth != 0 {
				t.Fatal("not a fresh game")
			}
			level, water, shed := s.Level, s.Can, s.Objects[1].Stored
			stand := func(p r.Cell) {
				t.Helper()
				if !s.Walkable(p) {
					t.Fatal("blocked interaction", p)
				}
				s.Player = p.Center()
			}
			barn, coop := s.Index(r.At(65, 80)), s.Index(r.At(65, 105))
			for _, i := range []int{barn, coop} {
				stand(s.Objects[i].Door())
				if s.FeedPen(i) == 0 {
					t.Fatal("no starter feed", i)
				}
			}
			s.Advance(2 * r.Day)
			for _, i := range []int{barn, coop} {
				stand(s.Objects[i].Door())
				if !s.CollectPen(i) {
					t.Fatal("no earned animal product", i)
				}
			}
			if s.BagQty(r.EggItem) != 4 || s.BagQty(r.MilkItem) != 2 {
				t.Fatal("unexpected production", s.BagQty(r.EggItem), s.BagQty(r.MilkItem))
			}
			mineForgeOre(t, s)
			if s.Coins != 100 || s.BagQty(r.OreItem) != 4 {
				t.Fatal("unexpected mining reward")
			}
			stand(r.FarmTownGate())
			if !s.TryTravel() {
				t.Fatal("enter town")
			}
			sellForgeProduce(t, s)
			if s.Coins != 136 || s.BagQty(r.EggItem) != 0 || s.BagQty(r.MilkItem) != 0 {
				t.Fatal("expected earned 36", s.Coins)
			}
			stand(r.At(34, 40))
			if !s.AtForge() {
				t.Fatal("forge unreachable")
			}
			seq := s.Economy.TransactionSeq
			ticket, err := s.PreviewForgeUpgrade(tool)
			if err != nil {
				t.Fatal(err)
			}
			ev, err := s.CommitForgeUpgrade(ticket)
			if err != nil || ev.Sequence != seq+1 || s.Coins != 16 || s.Wood != 2 || s.BagQty(r.OreItem) != 0 {
				t.Fatal(ev, err, s.Coins, s.Wood)
			}
			if _, err = s.CommitForgeUpgrade(ticket); err == nil {
				t.Fatal("duplicate debit")
			}
			if err = SaveRiver(path, s); err != nil {
				t.Fatal(err)
			}
			s, err = OpenRiver(path)
			if err != nil || !s.AtForge() || s.Level != level || s.Can != water || s.Objects[1].Stored != shed || s.Economy.TransactionSeq != seq+1 {
				t.Fatal("save/reopen lost state", err)
			}
			if _, err = s.PreviewForgeUpgrade(tool); !errors.Is(err, r.ErrToolUpgradeMaxed) {
				t.Fatal("tier sold again", err)
			}
			stand(r.TownExit())
			if !s.TryTravel() {
				t.Fatal("farm return")
			}
			if tool == r.UpgradeAxe {
				chopForgeOak(t, s, r.At(49, 81))
				if s.Wood != 4 {
					t.Fatal("first tree yield", s.Wood)
				}
			} else {
				useForgeHoe(t, s)
			}
			if err = SaveRiver(path, s); err != nil {
				t.Fatal(err)
			}
			s, err = OpenRiver(path)
			if err != nil || s.InTown() || s.Coins != 16 || s.BagQty(r.OreItem) != 0 || s.Economy.TransactionSeq != seq+1 || len(s.ResourceNodeDeltas) != 2 || s.Level != level || s.Can != water || s.Objects[1].Stored != shed {
				t.Fatal("farm round trip lost state", err)
			}
			if route.both {
				earnSecondForgeUpgrade(t, s, path)
			}
		})
	}
}

func standForge(t *testing.T, s *r.State, p r.Cell) {
	t.Helper()
	if !s.Walkable(p) {
		t.Fatal("blocked interaction", p)
	}
	s.Player = p.Center()
}
func mineForgeOre(t *testing.T, s *r.State) {
	t.Helper()
	for _, p := range []r.Cell{r.At(59, 103), r.At(64, 98)} {
		standForge(t, s, p.Add(1, 0))
		for hit := 0; hit < 3; hit++ {
			node, ok := s.SurfaceResourceAt(p)
			if !ok {
				t.Fatal("missing ore", p)
			}
			result, event := s.StrikeSurface(node)
			if hit < 2 && (result != r.ResourceHitDamaged || event.Sequence != 0) || hit == 2 && (result != r.ResourceHitDepleted || event.Sequence == 0) {
				t.Fatal("mine", p, hit, result, event)
			}
		}
	}
}
func sellForgeProduce(t *testing.T, s *r.State) {
	t.Helper()
	residentSaveCounter(t, s, "produce_market")
	for _, item := range []r.FarmItem{r.EggItem, r.MilkItem} {
		ticket := s.BeginTownTrade(r.TownSell, item, s.BagQty(item))
		if ticket == nil || !s.CommitTownTrade(ticket) || s.CommitTownTrade(ticket) {
			t.Fatal("sale failed or replayed", item)
		}
	}
}
func chopForgeOak(t *testing.T, s *r.State, p r.Cell) {
	t.Helper()
	i := s.Index(p)
	if i < 0 {
		t.Fatal("missing oak", p)
	}
	o := s.Objects[i]
	if s.ToolUpgrades.Axe != 1 || s.TreeStrikesRemaining(o) != 2 {
		t.Fatal("not upgraded large tree", p, o.TypeID)
	}
	standForge(t, s, o.Door())
	wood := s.Wood
	if s.Use(r.Clear, p, r.At(-1, 0), 0) != 1 || s.Index(p) < 0 {
		t.Fatal("first upgraded hit", p)
	}
	if s.Use(r.Clear, p, r.At(-1, 0), 0) != 1 || s.Index(p) >= 0 || len(s.WoodDrops) != 2 || s.Wood != wood {
		t.Fatal("second upgraded hit", p)
	}
	for range 120 {
		s.StepWoodDrops()
	}
	// Approach the real landing(s) using movement rather than grant wood.
	for n := 0; n < 2 && len(s.WoodDrops) > 0; n++ {
		v := s.WoodDrops[0].Landing
		s.Move(v.X-s.Player.X, v.Y-s.Player.Y)
		for range 120 {
			s.StepWoodDrops()
		}
	}
	if s.Wood != wood+2 || len(s.WoodDrops) != 0 {
		t.Fatal("earned wood not picked up", p, s.Wood, len(s.WoodDrops))
	}
}
func useForgeHoe(t *testing.T, s *r.State) {
	t.Helper()
	for row := 56; row < 64; row++ {
		for col := 87; col < 106; col++ {
			p, dir := r.At(row, col), r.At(-1, 0)
			if !s.Walkable(p.Add(1, 0)) {
				continue
			}
			standForge(t, s, p.Add(1, 0))
			targets := s.EquippedHoeTargets(p, dir)
			if len(targets) != 2 || targets[0].Status != r.Ready || targets[1].Status != r.Ready {
				continue
			}
			if s.ToolUpgrades.Hoe != 1 || s.ToolUpgrades.UseHoe(s, p, dir) != 2 {
				t.Fatal("two-tile hoe failed")
			}
			for _, q := range targets {
				if f, ok := s.Fields[q.ID()]; !ok || f.Bare || f.Planted {
					t.Fatal("not tilled", q)
				}
			}
			return
		}
	}
	t.Fatal("no clear hoe pair")
}

func earnSecondForgeUpgrade(t *testing.T, s *r.State, path string) {
	t.Helper()
	if s.Coins != 16 || s.Wood != 4 || s.BagQty(r.OreItem) != 0 || s.ToolUpgrades != (r.ToolProgress{Axe: 1}) || s.Minutes != 2*r.Day+360 {
		t.Fatal("first upgrade state")
	}
	level, water, shed := s.Level, s.Can, s.Objects[1].Stored
	firstSeq := s.Economy.TransactionSeq
	// Three further 2-hit oaks bring the actual material ledger to ten.
	for _, p := range []r.Cell{r.At(46, 86), r.At(45, 97), r.At(47, 105)} {
		chopForgeOak(t, s, p)
	}
	if s.Wood != 10 {
		t.Fatal("second upgrade wood", s.Wood)
	}
	// Use the existing daily free fodder (no funds injected); sell six days
	// of regular eggs and milk. Collect daily so pen capacity is respected.
	// Check 05:59/06:00 on the second dawn for both depleted ore nodes.
	for d := 1; d <= 6; d++ {
		if !s.CutFodder() || s.CutFodder() {
			t.Fatal("daily fodder quota", d)
		}
		for _, p := range []r.Cell{r.At(65, 80), r.At(65, 105)} {
			i := s.Index(p)
			standForge(t, s, s.Objects[i].Door())
			s.FeedPen(i)
			if s.Objects[i].Feed < len(s.Objects[i].Herd) {
				t.Fatal("unfed pen", d, p)
			}
		}
		s.Advance(r.Day - 1)
		if d == 2 {
			for _, p := range []r.Cell{r.At(59, 103), r.At(64, 98)} {
				if _, ok := s.SurfaceResourceAt(p); ok {
					t.Fatal("early ore respawn", p)
				}
			}
		}
		s.Advance(1)
		if d == 2 {
			for _, p := range []r.Cell{r.At(59, 103), r.At(64, 98)} {
				if n, ok := s.SurfaceResourceAt(p); !ok || n.Remaining != 3 {
					t.Fatal("due ore did not restore", p, n)
				}
			}
			mineForgeOre(t, s)
			if s.BagQty(r.OreItem) != 4 {
				t.Fatal("second ore reward")
			}
		}
		for _, p := range []r.Cell{r.At(65, 80), r.At(65, 105)} {
			i := s.Index(p)
			standForge(t, s, s.Objects[i].Door())
			if !s.CollectPen(i) {
				t.Fatal("daily collection", d, p)
			}
		}
	}
	if s.Minutes != 8*r.Day+360 || s.Coins != 16 || s.BagQty(r.EggItem) != 12 || s.BagQty(r.MilkItem) != 6 || s.BagQty(r.OreItem) != 4 || s.Economy.TransactionSeq != firstSeq+2 {
		t.Fatal("earned second materials", s.Minutes, s.Coins, s.BagQty(r.EggItem), s.BagQty(r.MilkItem), s.BagQty(r.OreItem))
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	var err error
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	standForge(t, s, r.FarmTownGate())
	if !s.TryTravel() {
		t.Fatal("second town entry")
	}
	sellForgeProduce(t, s)
	if s.Coins != 124 || s.Wood != 10 {
		t.Fatal("earned funds", s.Coins, s.Wood)
	}
	standForge(t, s, r.At(34, 40))
	seq := s.Economy.TransactionSeq
	ticket, err := s.PreviewForgeUpgrade(r.UpgradeHoe)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := s.CommitForgeUpgrade(ticket)
	if err != nil || ev.Sequence != seq+1 || s.Coins != 4 || s.Wood != 0 || s.BagQty(r.OreItem) != 0 || s.ToolUpgrades != (r.ToolProgress{Axe: 1, Hoe: 1}) {
		t.Fatal("second receipt", ev, err, s.Coins, s.Wood, s.ToolUpgrades)
	}
	if _, err = s.CommitForgeUpgrade(ticket); err == nil {
		t.Fatal("second upgrade replay")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || !s.AtForge() {
		t.Fatal("second forge reload", err)
	}
	for _, tool := range []r.UpgradeToolID{r.UpgradeAxe, r.UpgradeHoe} {
		if _, err = s.PreviewForgeUpgrade(tool); !errors.Is(err, r.ErrToolUpgradeMaxed) {
			t.Fatal("tier became payable", tool, err)
		}
	}
	standForge(t, s, r.TownExit())
	if !s.TryTravel() {
		t.Fatal("second farm return")
	}
	useForgeHoe(t, s)
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.InTown() || s.ToolUpgrades != (r.ToolProgress{Axe: 1, Hoe: 1}) || s.Economy.TransactionSeq != seq+1 || s.Coins != 4 || s.Wood != 0 || s.BagQty(r.OreItem) != 0 || s.Level != level || s.Can != water || s.Objects[1].Stored != shed || s.Minutes != 8*r.Day+360 {
		t.Fatal("both tiers final saved state", err)
	}
	t.Logf("both upgrades earned: day 3 06:00 axe (16 coins, 2 wood post-debit), day 9 06:00 hoe (4 coins, 0 wood), two rounds of actual ore and four chopped oaks; no injected goods or funds")
}

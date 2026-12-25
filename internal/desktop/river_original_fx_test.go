package desktop

import (
	"errors"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestOriginalFXFrameSchedule(t *testing.T) {
	for _, name := range []string{"hoe_crumbs", "forge_sparks", "discovery_twinkle"} {
		for i := 0; i <= 30; i++ {
			idx, ok := originalFXFrame(name, i, false)
			if ok != (i < 30) || ok && idx != i/6 {
				t.Fatal(name, i, idx, ok)
			}
			idx, ok = originalFXFrame(name, i, true)
			if ok != (i < 30) || ok && idx != -1 {
				t.Fatal("reduced", name, i, idx, ok)
			}
		}
	}
	for i := 0; i < 90; i++ {
		idx, ok := originalFXFrame("cooking_steam", i, false)
		if !ok || idx != (i/9)%5 {
			t.Fatal(i, idx, ok)
		}
		idx, ok = originalFXFrame("cooking_steam", i, true)
		if !ok || idx != -1 {
			t.Fatal("reduced", i, idx, ok)
		}
	}
	for i := 0; i < riverContactTicks; i++ {
		idx, ok := originalFXFrame("hoe_crumbs", i*30/riverContactTicks, false)
		if !ok || idx != i*5/riverContactTicks {
			t.Fatal(i, idx, ok)
		}
	}
}
func TestOriginalFXSteamOnlyLiveKitchen(t *testing.T) {
	g := farmCheckGame()
	g.ui = &Game{}
	if err := g.prepareRiverFarmQAScene("kitchen-working"); err != nil {
		t.Fatal(err)
	}
	if !g.originalSteamActive() {
		t.Fatal("no actual working steam")
	}
	minute, frame, seq := g.s.Minutes, g.frame, g.s.Economy.TransactionSeq
	for i := 1; i <= 90; i++ {
		before := g.beginOriginalFX(true)
		g.endOriginalFX(before, true)
		if g.originalFX.steamAge != i%45 {
			t.Fatal("steam loop", i, g.originalFX.steamAge)
		}
	}
	if g.s.Minutes != minute || g.frame != frame || g.s.Economy.TransactionSeq != seq {
		t.Fatal("visual tick mutated gameplay")
	}
	g.ui.reduced = true
	before := g.beginOriginalFX(true)
	g.endOriginalFX(before, true)
	if !g.originalSteamActive() || g.originalFX.steamAge != 0 {
		t.Fatal("reduced steam marker missing")
	}
	g.kitchenActivate(kitchenStart)
	if g.kitchenPanel.ticket == nil || g.originalSteamActive() {
		t.Fatal("steam on preview")
	}
	g.kitchenActivate(kitchenCancel)
	if !g.originalSteamActive() {
		t.Fatal("still-working real job lost")
	}
	g.affinityPanel.owner = g.s
	if g.originalSteamActive() {
		t.Fatal("steam under affinity")
	}
	g.affinityPanel.owner = nil
	g.saveExit.open = true
	if g.originalSteamActive() {
		t.Fatal("steam on save overlay")
	}
	g.saveExit.open = false
	job := g.s.KitchenJobs()[0]
	g.s.Advance(job.ReadyMinute - g.s.Minutes)
	if g.originalSteamActive() {
		t.Fatal("steam on ready job")
	}
	g.closeKitchen()
	if g.originalSteamActive() {
		t.Fatal("steam outside kitchen")
	}
}
func TestOriginalFXDiscoveryRealCommitNoReplay(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("kitchen-ready"); err != nil {
		t.Fatal(err)
	}
	step := func(id int) { b := g.beginOriginalFX(true); g.kitchenActivate(id); g.endOriginalFX(b, true) }
	step(kitchenCollect)
	if g.originalFX.discoveryLife != 0 || g.kitchenPanel.ticket == nil {
		t.Fatal("preview triggered discovery")
	}
	step(kitchenCancel)
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("cancel triggered discovery")
	}
	step(kitchenCollect)
	step(kitchenConfirm)
	if g.originalFX.discoveryLife != 30 || g.s.BagQty(r.OmeletteItem) != 5 || g.s.Economy.TransactionSeq != 2 {
		t.Fatal("actual first collect did not trigger")
	}
	for i := 29; i >= 0; i-- {
		b := g.beginOriginalFX(true)
		g.endOriginalFX(b, true)
		if g.originalFX.discoveryLife != i {
			t.Fatal("one-shot duration", i)
		}
	}
	step(kitchenStart)
	step(kitchenConfirm)
	job := g.s.KitchenJobs()[0]
	g.s.Advance(job.ReadyMinute - g.s.Minutes)
	step(kitchenCollect)
	step(kitchenConfirm)
	if g.originalFX.discoveryLife != 0 || g.s.BagQty(r.OmeletteItem) != 10 || g.s.Economy.TransactionSeq != 4 {
		t.Fatal("duplicate discovery spark or failed actual collect")
	}
	p := filepath.Join(t.TempDir(), "river.json")
	if err := save.SaveRiver(p, g.s); err != nil {
		t.Fatal(err)
	}
	loaded, err := save.OpenRiver(p)
	if err != nil {
		t.Fatal(err)
	}
	before := g.beginOriginalFX(true)
	g.s = loaded
	g.endOriginalFX(before, true)
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("reload triggered discovery")
	}
	g.closeKitchen()
	before = g.beginOriginalFX(true)
	if !g.openKitchen() {
		t.Fatal("loaded reopen")
	}
	g.endOriginalFX(before, true)
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("open triggered discovery")
	}
	g.closeKitchen()
	before = g.beginOriginalFX(true)
	if err = g.collectionQAOpen(); err != nil {
		t.Fatal(err)
	}
	g.endOriginalFX(before, true)
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("book open replayed discovery")
	}
}
func TestOriginalFXForgeExactReceipt(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("forge-review"); err != nil {
		t.Fatal(err)
	}
	if g.forge.receipts[0].spark {
		t.Fatal("preview spark")
	}
	g.forgeActivate()
	g.forgeReview()
	g.forgeMove(1)
	g.s.Economy.Bag[r.OreItem]--
	if g.forgeActivate() || g.forge.receipts[0].spark {
		t.Fatal("stale spark")
	}
	g.forgeReview()
	g.forgeMove(1)
	if !g.forgeActivate() || !g.forge.receipts[0].spark || g.s.Economy.TransactionSeq != 1 {
		t.Fatal("actual purchase spark absent")
	}
	g.s.Economy.Bag[r.OreItem]++
	g.forgeMove(1)
	g.forgeReview()
	if g.forge.ticket == nil {
		t.Fatal("second review fixture failed")
	}
	if g.forge.receipts[0].spark || !g.forge.receipts[0].visible() {
		t.Fatal("intervening preview must settle spark only")
	}
	g.forgeBack()
	if g.forge.receipts[0].spark {
		t.Fatal("canceled preview replay")
	}
}
func TestOriginalFXDiscoveryObservedRollback(t *testing.T) {
	g := farmCheckGame()
	g.ui = &Game{}
	g.collectionNatureReady = true
	if err := g.collectionQAEnterTown(r.At(19, 28)); err != nil {
		t.Fatal(err)
	}
	g.collectionQAClock(637)
	if err := g.collectionQAOpen(); err != nil {
		t.Fatal(err)
	}
	if err := g.collectionQAClick("group:nature"); err != nil {
		t.Fatal(err)
	}
	g.path = "synthetic-observed-failure"
	g.journalUI.fixture = false
	const obs = "observe:central-cluster-b"
	g.collectionActivate(obs, nil)
	if g.journalUI.preview.action != obs {
		t.Fatal("preview missing")
	}
	b := g.beginOriginalFX(true)
	g.collectionCommit(func(string, *r.State) error { return errors.New("test write refusal") })
	g.endOriginalFX(b, true)
	if g.originalFX.discoveryLife != 0 || g.s.Collection != nil {
		t.Fatal("rolled back discovery sparked")
	}
	g.collectionActivate(obs, nil)
	b = g.beginOriginalFX(true)
	g.collectionCommit(func(_ string, s *r.State) error { return s.Validate() })
	g.endOriginalFX(b, true)
	if g.originalFX.discoveryLife != 30 || g.s.Collection == nil || g.s.Collection.Cursor != 1 {
		t.Fatal("persisted observation failed to sparkle")
	}
	// Post-#20 affinity overlay supersedes discovery even if a cue was live.
	g.affinityPanel.owner = g.s
	b = g.beginOriginalFX(true)
	g.endOriginalFX(b, true)
	g.affinityPanel.owner = nil
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("affinity overlay did not consume cue")
	}
	g.closeCollectionPanel(false)
	b = g.beginOriginalFX(true)
	g.endOriginalFX(b, true)
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("closing the panel did not settle cue")
	}
}
func TestOriginalFXHoeInterruptedOrOwnerSwapped(t *testing.T) {
	g := farmCheckGame()
	g.originalFX.owner = g.s
	if err := g.prepareSoilContactQA("feel-hoe-hit"); err != nil {
		t.Fatal(err)
	}
	if len(g.effects) != 1 {
		t.Fatal("actual contact missing")
	}
	g.s = r.New()
	b := g.beginOriginalFX(true)
	g.endOriginalFX(b, true)
	if len(g.effects) != 0 {
		t.Fatal("owner swap preserved old hoe cue")
	}
	g.swing = nil
	if err := g.prepareSoilContactQA("feel-hoe-hit"); err != nil {
		t.Fatal(err)
	}
	b = g.beginOriginalFX(true)
	g.help = true
	g.endOriginalFX(b, true)
	g.help = false
	if len(g.effects) != 0 {
		t.Fatal("modal reopening replayed old contact")
	}
}

func TestOriginalFXAffinityGiftIsNotDiscovery(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("affinity-preview"); err != nil {
		t.Fatal(err)
	}
	g.originalFX = riverOriginalFX{owner: g.s, discoveryLife: 30, discoveryScope: "town"}
	before := g.beginOriginalFX(true)
	if g.originalFX.discoveryLife != 0 || g.originalFXScope() != "" {
		t.Fatal("old town cue leaked into gift review")
	}
	points := g.s.ResidentAffinity("lien", g.affinityTick()).Score
	seq := g.s.Economy.TransactionSeq
	qty := g.s.BagQty(r.ProduceItem(r.CropCarrot))
	if err := g.affinityQAClick(affConfirm); err != nil {
		t.Fatal(err)
	}
	g.endOriginalFX(before, true)
	if g.s.ResidentAffinity("lien", g.affinityTick()).Score <= points || g.s.BagQty(r.ProduceItem(r.CropCarrot)) != qty-1 || g.s.Economy.TransactionSeq != seq+1 || g.s.Version != 4 {
		t.Fatal("real v4 gift failed")
	}
	if g.originalFX.discoveryLife != 0 || g.originalFXSnapshot(true).cursor != before.cursor || g.originalFXSnapshot(true).count != before.count {
		t.Fatal("affinity mistaken for collection")
	}
	g.closeAffinity(false)
	p := filepath.Join(t.TempDir(), "gift-v4.json")
	if err := save.SaveRiver(p, g.s); err != nil {
		t.Fatal(err)
	}
	loaded, err := save.OpenRiver(p)
	if err != nil {
		t.Fatal(err)
	}
	before = g.beginOriginalFX(true)
	g.s = loaded
	g.endOriginalFX(before, true)
	if g.originalFX.discoveryLife != 0 || g.s.ResidentAffinity("lien", g.affinityTick()).Score <= points || g.s.Version != 4 {
		t.Fatal("gift reload replay or changed score")
	}
}

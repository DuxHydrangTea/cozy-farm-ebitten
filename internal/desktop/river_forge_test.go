package desktop

import (
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestForgeNativeQAScenes(t *testing.T) {
	for _, scene := range []string{"forge-shop", "forge-review", "forge-bought", "forge-hoe-preview", "forge-hoe-impact", "forge-axe-hit"} {
		t.Run(scene, func(t *testing.T) {
			makeScene := func() *riverGame {
				g := &riverGame{s: r.New(), moving: -1}
				if err := g.prepareRiverFarmQAScene(scene); err != nil {
					t.Fatal(err)
				}
				if err := g.s.Validate(); err != nil {
					t.Fatal(err)
				}
				return g
			}
			g, b := makeScene(), makeScene()
			if !reflect.DeepEqual(g.s, b.s) || g.aim != b.aim || !reflect.DeepEqual(g.effects, b.effects) {
				t.Fatal("unstable synthetic state")
			}
			wantBuy := scene != "forge-shop" && scene != "forge-review"
			if (g.s.Economy.TransactionSeq == 1) != wantBuy || (g.forge.ticket != nil) != (scene == "forge-review") || g.path != "" {
				t.Fatal("incorrect QA preparation")
			}
		})
	}
	if ok, err := (&riverGame{path: "not-a-debug-save"}).prepareForgeQA("forge-bought"); !ok || err == nil {
		t.Fatal("save-enabled scene wasn't refused")
	}
}

func TestForgePointerIdentityControllerFocusCancelAndStale(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("forge-shop"); err != nil {
		t.Fatal(err)
	}
	s := g.s
	click := func(id int, down, up bool) bool { b := forgeBoxes[id]; return g.forgePointer(b.x+1, b.y+1, down, up) }
	click(forgeReview, true, false)
	g.forgeMove(1)
	click(forgeReview, false, true)
	if g.forge.ticket != nil {
		t.Fatal("navigation allowed old review release")
	}
	g.forgeActivate()
	if g.forge.ticket == nil || g.forge.ticket.Offer().Tool != r.UpgradeHoe || g.forge.confirm {
		t.Fatal("wrong ticket or unsafe default focus")
	}
	g.forgeActivate()
	if g.forge.ticket != nil || s.Economy.TransactionSeq != 0 || s.Wood != 25 {
		t.Fatal("default confirm focus should cancel for Enter/A")
	}
	click(forgeReview, true, true)
	click(forgeConfirm, true, false)
	g.forgeBack()
	g.forgeReview()
	if click(forgeConfirm, false, true) || s.Economy.TransactionSeq != 0 {
		t.Fatal("stale mouse release bought upgrade")
	}
	s.Economy.Bag[r.OreItem]--
	click(forgeConfirm, true, true)
	if s.Economy.TransactionSeq != 0 || s.ToolUpgrades != (r.ToolProgress{}) || s.Wood != 25 {
		t.Fatal("stale funds changed ledgers")
	}
	click(forgeReview, true, true)
	if !click(forgeConfirm, true, true) || click(forgeConfirm, false, true) || s.Economy.TransactionSeq != 1 || s.ToolUpgrades.Hoe != 1 || s.Wood != 15 || s.BagQty(r.OreItem) != 3 {
		t.Fatal("fresh mouse confirmation should buy exactly once")
	}
}

func TestForgeHoePreviewAndImpactAgainstRealOreCropAndHotbar(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	s := g.s
	s.ToolUpgrades.Hoe = 1
	dir := r.At(-1, 0)
	ore := r.At(64, 98)
	if n, ok := s.SurfaceResourceAt(ore); !ok || n.Item != r.OreItem {
		t.Fatal("expected #2 ore node")
	}
	s.Player = ore.Add(1, 0).Center()
	g.tool, g.dir = r.Hoe, dir
	g.aim = ore
	targets := g.toolTargets(0)
	if len(targets) != 2 || targets[0].Status != r.Invalid || targets[1].Status != r.Invalid || g.useRiverTool(0) != 0 {
		t.Fatalf("till through ore: %v", targets)
	}
	if !g.stageForgeHoePair() {
		t.Fatal("no clear strip")
	}
	a, b := g.aim, g.aim.Add(g.dir.Row, g.dir.Col)
	s.Fields[b.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .5, Moist: 36}
	before := s.Fields[b.ID()]
	targets = g.toolTargets(0)
	if len(targets) != 2 || targets[0].Status != r.Ready || targets[1].Status != r.Invalid {
		t.Fatalf("mixed crop preview: %v", targets)
	}
	if err := g.forgeQASwing(actors.Till); err != nil {
		t.Fatal(err)
	}
	if p, ok := s.Fields[a.ID()]; !ok || p.Bare || s.Fields[b.ID()] != before {
		t.Fatal("mixed crop impact didn't match preview")
	}
	for range 6 * poseTicks {
		_ = g.stepRiver(riverInput{}, 0, 0, false)
	}
	if !g.stageForgeHoePair() {
		t.Fatal("no second clear strip")
	}
	p := g.aim
	_ = g.stepRiver(riverInput{use: true, down: true}, 0, 0, false)
	_ = g.stepRiver(riverInput{}, 0, 0, false)
	if g.swing == nil {
		t.Fatal("no queued strike")
	}
	_ = g.stepRiver(riverInput{number: 5, use: true, down: true}, 0, 0, false)
	for range 8 {
		_ = g.stepRiver(riverInput{}, 0, 0, false)
	}
	if _, ok := s.Fields[p.ID()]; ok || g.swing != nil || g.held != 0 {
		t.Fatal("hotbar change failed to cancel locked strike")
	}
}

func TestForgeHoeImpactDoesNotAddNewlyClearedTile(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	s := g.s
	s.ToolUpgrades.Hoe = 1
	if !g.stageForgeHoePair() {
		t.Fatal("no pair")
	}
	first, second := g.aim, g.aim.Add(g.dir.Row, g.dir.Col)
	s.Fields[second.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .4}
	_ = g.stepRiver(riverInput{use: true, down: true}, 0, 0, false)
	_ = g.stepRiver(riverInput{}, 0, 0, false)
	if g.swing == nil || g.swing.upgrade.ready != 1 {
		t.Fatal("ready set wasn't locked on release")
	}
	delete(s.Fields, second.ID())
	for range poseTicks {
		_ = g.stepRiver(riverInput{}, 0, 0, false)
	}
	if _, ok := s.Fields[first.ID()]; !ok {
		t.Fatal("first tile didn't till")
	}
	if _, ok := s.Fields[second.ID()]; ok {
		t.Fatal("impact acquired a target unavailable when queued")
	}
}

func TestForgeSaveOverlayCancelsPendingPurchase(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("forge-shop"); err != nil {
		t.Fatal(err)
	}
	g.forgeReview()
	old := g.forge.ticket
	if old == nil {
		t.Fatal("missing quote")
	}
	b := forgeBoxes[forgeConfirm]
	g.forgePointer(b.x+1, b.y+1, true, false)
	g.saveExit = riverSaveExit{open: true}
	if g.stepRiverSaveExit(riverSaveExitInput{cancel: true}) || g.forge.ticket != nil || g.forge.pressed != 0 {
		t.Fatal("Stay did not invalidate forge review")
	}
	if g.forgePointer(b.x+1, b.y+1, false, true) || g.s.Economy.TransactionSeq != 0 {
		t.Fatal("old mouse release charged purchase")
	}
	if _, err := g.s.CommitForgeUpgrade(old); err == nil {
		t.Fatal("cancelled domain ticket survived")
	}
	g.forgeReview()
	if !g.forgePurchase() || g.s.Economy.TransactionSeq != 1 {
		t.Fatal("fresh purchase failed")
	}
}

// The new two-tile aim is still subordinate to the equipped fishing rod.
// A durable pending catch must survive entering the forge with rod selected;
// the forge owns input, cannot overlap the catch panel, and never grants fish.
func TestForgeFishingReticleAndModalIsolation(t *testing.T) {
	g := farmCheckGame()
	g.s.ToolUpgrades.Hoe = 1
	if !g.stageForgeHoePair() {
		t.Fatal("missing hoe pair")
	}
	want := g.toolTargets(0)
	if len(want) != 2 || !reflect.DeepEqual(want, g.riverToolReticleTargets()) {
		t.Fatal("upgraded reticle missing")
	}
	g.fishing.selected = true
	if len(g.riverToolReticleTargets()) != 0 {
		t.Fatal("rod exposed upgraded hoe reticle")
	}
	g.fishing.selected = false
	if !reflect.DeepEqual(want, g.riverToolReticleTargets()) {
		t.Fatal("stowing rod lost upgraded reticle")
	}
	g = farmCheckGame()
	if err := g.prepareRiverFarmQAScene("fishing-pending"); err != nil {
		t.Fatal(err)
	}
	pending := g.fishQAView().Pending
	if pending == nil {
		t.Fatal("missing real pending catch")
	}
	// Stow the modal without claiming and enter town through its usual portal.
	g.fishingDisarm(true)
	if !g.s.InTown() {
		g.s.Player = r.FarmTownGate().Center()
		if !g.travelTown() {
			t.Fatal("town entry")
		}
	}
	g.s.Player = r.At(34, 40).Center()
	g.s.Coins, g.s.Wood = 250, 25
	g.s.Economy.Bag[r.OreItem] = 8
	g.fishing.selected = true
	g.fishing.panel = fishPanelCatch
	if g.openForge() {
		t.Fatal("catch panel overlapped forge")
	}
	g.fishingDisarm(true)
	g.fishing.selected = true
	if !g.openForge() || !g.fishingOtherModal() || g.fishing.selected || g.fishingModal() {
		t.Fatal("forge does not own input")
	}
	before := fishingStateBytes(t, g.s)
	g.forgeReview()
	if g.forge.ticket == nil {
		t.Fatal("no forge quote")
	}
	if err := g.updateTown(&riverSaveFrame{handled: true}); err != nil {
		t.Fatal(err)
	}
	if g.forge.ticket != nil || !reflect.DeepEqual(before, fishingStateBytes(t, g.s)) || !reflect.DeepEqual(pending, g.fishQAView().Pending) {
		t.Fatal("save consumed catch or forge quote")
	}
	g.forgeReview()
	if !g.forgePurchase() || !reflect.DeepEqual(pending, g.fishQAView().Pending) {
		t.Fatal("forge commit consumed pending catch")
	}
}

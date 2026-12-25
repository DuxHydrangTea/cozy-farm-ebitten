package desktop

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func collectionTestGame(t *testing.T, partial bool) *riverGame {
	t.Helper()
	s := r.New()
	if partial {
		s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 3
		if !s.ProcessFarmBatch(1, 3) || s.Collection == nil {
			t.Fatal("real flour acquisition failed")
		}
	}
	g := &riverGame{s: s, ui: &Game{}, moving: -1, path: "disposable-test-only", collectionNatureReady: true}
	g.journalUI = riverCollectionPanel{owner: s, group: "processed", focus: "claim:processed:25", neutral: true}
	return g
}
func collectionStep(g *riverGame, in riverCollectionInput, write riverSaveWriter) {
	in.focused = true
	g.stepCollectionInput(in, write)
}
func collectionPreview25(t *testing.T, g *riverGame, write riverSaveWriter) {
	t.Helper()
	g.journalUI.focus = "claim:processed:25"
	g.journalUI.neutral = true
	collectionStep(g, riverCollectionInput{confirmTap: true, confirmDown: true}, write)
	if g.journalUI.preview.action != "claim:processed:25" || g.journalUI.focus != "back" {
		t.Fatal("preview should default back")
	}
}
func collectionConfirmFresh(t *testing.T, g *riverGame, write riverSaveWriter) {
	t.Helper()
	collectionStep(g, riverCollectionInput{}, write)
	collectionStep(g, riverCollectionInput{dx: 1}, write)
	if g.journalUI.focus != "accept" {
		t.Fatal("confirm unreachable")
	}
	collectionStep(g, riverCollectionInput{confirmTap: true, confirmDown: true}, write)
}
func TestCollectionDesktopFreshConfirmObservedWriter(t *testing.T) {
	g := collectionTestGame(t, true)
	before, seq := g.s.Coins, g.s.Economy.TransactionSeq
	n := 0
	write := func(_ string, s *r.State) error {
		n++
		if s != g.s || s.Coins != before+10 || !s.Collection.Milestones["processed:25"].Claimed {
			t.Fatal("writer saw partial stage", s.Coins)
		}
		return s.Validate()
	}
	collectionPreview25(t, g, write)
	for range 5 {
		collectionStep(g, riverCollectionInput{confirmDown: true}, write)
	}
	if n != 0 || g.s.Coins != before {
		t.Fatal("held confirm awarded")
	}
	collectionConfirmFresh(t, g, write)
	if n != 1 || g.s.Coins != before+10 || g.s.Economy.TransactionSeq != seq+1 || !g.s.Collection.Milestones["processed:25"].Claimed {
		t.Fatal("reward outcome", n, g.s.Coins)
	}
	for range 3 {
		collectionStep(g, riverCollectionInput{confirmDown: true}, write)
	}
	if n != 1 {
		t.Fatal("repeated held gesture", n)
	}
	if _, ok := collectionFind(g.collectionControls(g.collectionProject()), "claim:processed:25"); ok {
		t.Fatal("claimed still actionable")
	}
}
func TestCollectionDesktopObservedRefusedRetryAndConflict(t *testing.T) {
	g := collectionTestGame(t, true)
	before, _ := json.Marshal(g.s)
	n := 0
	write := func(_ string, s *r.State) error { n++; return errors.New("test writer refusal") }
	collectionPreview25(t, g, write)
	collectionConfirmFresh(t, g, write)
	after, _ := json.Marshal(g.s)
	if n != 1 || string(before) != string(after) || g.journalUI.message == "" {
		t.Fatal("refused write mutated state", n, string(before) == string(after))
	}
	conflict := func(_ string, s *r.State) error { n++; return save.ErrRiverSaveConflict }
	collectionPreview25(t, g, conflict)
	collectionConfirmFresh(t, g, conflict)
	after, _ = json.Marshal(g.s)
	if n != 2 || !g.saveConflict || string(before) != string(after) {
		t.Fatal("conflict not protected")
	}
	if _, ok := collectionFind(g.collectionControls(g.collectionProject()), "claim:processed:25"); ok {
		t.Fatal("conflict still enables reward")
	}
}
func TestCollectionDesktopInvalidatedGestureNoWriter(t *testing.T) {
	for _, kind := range []string{"focus-loss", "resize", "escape", "wrong-target", "manual-save", "wallet-change", "other-modal", "owner-change"} {
		t.Run(kind, func(t *testing.T) {
			g := collectionTestGame(t, true)
			before := g.s.Coins
			n := 0
			write := func(_ string, _ *r.State) error { n++; return nil }
			collectionPreview25(t, g, write)
			collectionStep(g, riverCollectionInput{viewport: [2]int{1280, 720}}, write)
			x, y := collectionAcceptBox.x+10, collectionAcceptBox.y+10
			collectionStep(g, riverCollectionInput{viewport: [2]int{1280, 720}, x: x, y: y, press: true, down: true}, write)
			switch kind {
			case "focus-loss":
				g.stepCollectionInput(riverCollectionInput{focused: false, down: true}, write)
			case "resize":
				collectionStep(g, riverCollectionInput{viewport: [2]int{960, 600}, down: true}, write)
			case "escape":
				collectionStep(g, riverCollectionInput{back: true}, write)
			case "wrong-target":
				collectionStep(g, riverCollectionInput{x: collectionBackBox.x + 5, y: collectionBackBox.y + 5, down: true}, write)
			case "manual-save":
				g.collectionInterrupt()
			case "wallet-change":
				g.s.Coins++
				before++
			case "other-modal":
				g.marketPanel.mode = r.MarketStallMode
			case "owner-change":
				g.s = r.New()
				before = g.s.Coins
			}
			collectionStep(g, riverCollectionInput{x: x, y: y, release: true}, write)
			if n != 0 || g.s.Coins != before {
				t.Fatal("stale release paid", kind, n)
			}
		})
	}
}
func TestCollectionDesktopLayoutAndFilterNavigation(t *testing.T) {
	g := collectionTestGame(t, false)
	g.s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 1
	g.journalUI.group = "crops"
	g.journalUI.focus = "group:crops"
	v := g.collectionProject()
	if len(v.groups) != 5 || v.total != 41 || v.discovered != 0 || v.pages != 4 || len(v.rows) != 8 {
		t.Fatal("catalog layout", v.total, v.pages)
	}
	for _, size := range [][2]int{{1280, 720}, {960, 600}} {
		for _, group := range v.groups {
			g.journalUI.group = group.ID
			g.journalUI.page = 0
			g.journalUI.filter = collectionAll
			g.journalUI.focus = "group:" + group.ID
			g.collectionSync()
			controls := g.collectionControls(g.collectionProject())
			g.Layout(size[0], size[1])
			for i, c := range controls {
				b := c.b
				if b.x < 65 || b.y < 44 || b.x+b.w > 1215 || b.y+b.h > 676 {
					t.Fatalf("control outside panel %v: %+v", size, c)
				}
				for _, other := range controls[:i] {
					a := other.b
					if b.x < a.x+a.w && a.x < b.x+b.w && b.y < a.y+a.h && a.y < b.y+b.h {
						t.Fatalf("overlap %v: %s / %s", size, c.id, other.id)
					}
				}
			}
			// Every enabled visible control reachable using only D-pad/arrows.
			visited := map[string]bool{g.journalUI.focus: true}
			q := []string{g.journalUI.focus}
			for i := 0; i < len(q); i++ {
				for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					n := collectionNeighbour(controls, q[i], d[0], d[1])
					if !visited[n] {
						visited[n] = true
						q = append(q, n)
					}
				}
			}
			for _, c := range controls {
				if c.enabled && !visited[c.id] {
					t.Fatalf("focus inaccessible %v %s group %s", size, c.id, group.ID)
				}
			}
		}
	}
	g.journalUI.group = "crops"
	g.journalUI.filter = collectionKnown
	g.journalUI.page = 3
	g.collectionSync()
	if v = g.collectionProject(); len(v.rows) != 0 || v.pages != 1 {
		t.Fatal("legacy bag fabricated known item")
	}
	g.journalUI.filter = collectionUnknown
	g.journalUI.page = 0
	g.collectionSync()
	v = g.collectionProject()
	found := false
	for _, entry := range v.group.Entries {
		if entry.ID == "crop.wheat" {
			found = true
			if !entry.CurrentlyOwned || entry.Discovered || entry.DisplayKey != "" || entry.Name != "" || entry.Quantity != 0 {
				t.Fatal("owned unknown leaks history", entry)
			}
		}
	}
	if !found {
		t.Fatal("wheat omitted")
	}
	g.collectionNatureReady = false
	v = g.collectionProject()
	if len(v.groups) != 4 || v.total != 37 {
		t.Fatal("missing art shrank nature denominator partially", v.total)
	}
}
func TestCollectionDesktopNativeGateSyntheticFiles(t *testing.T) {
	rootDir := t.TempDir()
	flowers := filepath.Join(rootDir, "Outdoor decoration", "Flowers.png")
	butter := filepath.Join(rootDir, "Animals", "Butterfly", "Butterfly.png")
	for _, p := range []string{flowers, butter} {
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p string, im *image.NRGBA) {
		t.Helper()
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, im); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
	flower := image.NewNRGBA(image.Rect(0, 0, 96, 112))
	flower.SetNRGBA(64, 64, color.NRGBA{R: 255, A: 255})
	flower.SetNRGBA(0, 96, color.NRGBA{G: 255, A: 255})
	flower.SetNRGBA(48, 64, color.NRGBA{B: 255, A: 255})
	fly := image.NewNRGBA(image.Rect(0, 0, 16, 24))
	fly.SetNRGBA(0, 16, color.NRGBA{R: 255, A: 255})
	fly.SetNRGBA(8, 16, color.NRGBA{G: 255, A: 255})
	write(flowers, flower)
	write(butter, fly)
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	town := rc.Active().Town
	if !collectionNativeAssetsReady(root, &town) {
		t.Fatal("synthetic valid crop shape gate")
	}
	// This is generated test data, NOT production art validation.
	fly.SetNRGBA(8, 16, color.NRGBA{R: 255, A: 255})
	write(butter, fly)
	if collectionNativeAssetsReady(root, &town) {
		t.Fatal("identical butterfly frames counted")
	}
	fly.SetNRGBA(8, 16, color.NRGBA{G: 255, A: 255})
	write(butter, fly)
	flower.SetNRGBA(48, 64, color.NRGBA{})
	write(flowers, flower)
	if collectionNativeAssetsReady(root, &town) {
		t.Fatal("transparent flower counted")
	}
	flower.SetNRGBA(48, 64, color.NRGBA{B: 255, A: 255})
	write(flowers, flower)
	town.Fixtures = append([]rc.TownFixture(nil), town.Fixtures...)
	for i := range town.Fixtures {
		if town.Fixtures[i].ID == "central-cluster-a" {
			town.Fixtures[i].Cell[0]++
			break
		}
	}
	if collectionNativeAssetsReady(root, &town) {
		t.Fatal("moved unapproved fixture counted")
	}
}
func TestCollectionDesktopQAScenes(t *testing.T) {
	baseScenes := []string{"collection-empty", "collection-owned", "collection-partial", "collection-confirm", "collection-claimed", "collection-wallet-full", "collection-nature-blue", "collection-nature-pink", "collection-nature-pair", "collection-nature-0659", "collection-nature-0700", "collection-nature-1759", "collection-nature-1800", "collection-nature-rain", "collection-nature-repeat", "collection-nature-too-far", "collection-nature-blocked-sweep"}
	scenes := append([]string(nil), baseScenes...)
	for _, scene := range baseScenes {
		scenes = append(scenes, scene+"-reduced")
	}
	for _, scene := range scenes {
		t.Run(scene, func(t *testing.T) {
			g := &riverGame{s: r.New(), ui: &Game{}, dir: r.At(0, 1), moving: -1, kind: r.Fence, tool: r.Sow, collectionNatureReady: true}
			// A synthetic ready flag only tests route/action semantics headless; native
			// selectors still require actual verified PNGs during loadRiver.
			ok, err := g.prepareCollectionQA(scene)
			if !ok || err != nil {
				t.Fatal(ok, err)
			}
			if !g.collectionModal() {
				t.Fatal("journal closed")
			}
			if g.path != "" {
				t.Fatal("QA opened live path")
			}
			if g.ui.reduced != strings.HasSuffix(scene, "-reduced") {
				t.Fatal("reduced option not preserved")
			}
			if strings.Contains(scene, "wallet-full") && g.s.Coins != math.MaxInt {
				t.Fatal("wallet overflow")
			}
			if strings.Contains(scene, "-nature-") && !g.s.InTown() {
				t.Fatal("nature scene didn't travel")
			}
			if strings.HasSuffix(strings.TrimSuffix(scene, "-reduced"), "-pair") {
				if p := g.collectionProject(); p.group.Discovered != 2 || len(p.obs) != 2 || !p.obs[0].AlreadyObserved || !p.obs[1].AlreadyObserved {
					t.Fatal("pair projection", p.obs)
				}
			}
		})
	}
}
func TestCollectionDesktopPauseAndBagEntry(t *testing.T) {
	g := collectionTestGame(t, false)
	g.journalUI = riverCollectionPanel{}
	g.path = ""
	g.openRiverBag()
	if !slicesContainsInt(g.invActions(), invCollection) {
		t.Fatal("farm menu entry missing")
	}
	g.invAction(invCollection)
	if !g.collectionModal() || g.inv.open || !g.fishingOtherModal() {
		t.Fatal("bag router/preemption")
	}
	before, frame, position := g.s.Minutes, g.frame, g.s.Player
	for range 5 {
		if err := g.Update(); err != nil {
			t.Fatal(err)
		}
	}
	if g.s.Minutes != before || g.frame != frame || !reflect.DeepEqual(g.s.Player, position) {
		t.Fatal("journal input advanced world")
	}
	g.collectionCancel()
	if !g.inv.open || g.inv.focus != invCollection {
		t.Fatal("back didn't restore bag")
	}
	g.closeRiverInventory("")
}
func slicesContainsInt(a []int, n int) bool {
	for _, x := range a {
		if x == n {
			return true
		}
	}
	return false
}

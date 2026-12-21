package farm

import (
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestM13BatchPlantPreviewRelocatesOnlyOnWork(t *testing.T) {
	g := New()
	g.Level = 2
	id := world.FieldID(39, 33)
	target := world.FieldSlots + id
	g.Inv[WheatSeed] = 4
	before := g
	p := g.PreviewFieldBatch(target, WheatSeed)
	want := [5]int{world.FieldID(39, 32), world.FieldID(38, 33), id, world.FieldID(40, 33), world.FieldID(39, 34)}
	if p.Count != 5 || p.Cells != want || p.Ready || p.Action != FieldBatchPlant || g != before {
		t.Fatalf("read-only blocked preview: %+v", p)
	}
	g.FieldWork(target, WheatSeed, true)
	if g != before {
		t.Fatal("blocked bulk action moved slots or spent seeds")
	}
	g.Inv[WheatSeed]++
	p = g.PreviewFieldBatch(target, WheatSeed)
	if !p.Ready || p.Cells != want {
		t.Fatalf("exact stock/count acceptance: %+v", p)
	}
	g.FieldWork(target, WheatSeed, true)
	planted := 0
	for i, crop := range g.Plots {
		if crop.Crop == CropWheat {
			planted++
			id := world.FieldSlotID(&g.FieldCells, i)
			matched := false
			for _, n := range p.Cells {
				matched = matched || n == id
			}
			if !matched {
				t.Fatalf("planted cell outside visible plan %d", id)
			}
		}
	}
	if planted != 5 || g.Inv[WheatSeed] != 0 || !world.ValidLayout(&g.FieldCells) {
		t.Fatal("batch preview and applied planting disagree")
	}
}

func TestM13BatchHarvestSpectrumAndAtomicCapacity(t *testing.T) {
	g := New()
	g.Plots[0] = Plot{Crop: CropWheat, Growth: 1, Fertilized: true}
	g.Plots[1] = Plot{Crop: CropBerry, Growth: 1, Fertilized: true}
	g.Inv[WheatSeed], g.Inv[Berry] = InventoryLimit, InventoryLimit
	before := g
	if p := g.PreviewFieldBatch(0, WheatSeed); p != (FieldBatch{}) {
		t.Fatalf("seed filters to a single matching crop: %+v", p)
	}
	p := g.PreviewFieldBatch(0, Hands)
	if p.Ready || p.Action != FieldBatchHarvest || p.Count != 2 || g != before {
		t.Fatalf("whole-bag preflight: %+v", p)
	}
	g.FieldWork(0, Hands, true)
	if g != before {
		t.Fatal("blocked multi-produce harvest changed an unrelated item")
	}
	g.Inv[Berry]--
	if p = g.PreviewFieldBatch(0, Hands); !p.Ready || p.Count != 2 {
		t.Fatalf("optional wheat seed has no room, but harvest fits: %+v", p)
	}
	g.FieldWork(0, Hands, true)
	if g.Inv[Wheat] != 1 || g.Inv[Berry] != InventoryLimit || g.Inv[WheatSeed] != InventoryLimit ||
		g.Plots[0].Crop != CropNone || g.Plots[1] != (Plot{Crop: CropBerry, Growth: .35}) {
		t.Fatal("exact batch result should preserve fertilizer regrowth and optional bonus rules")
	}
}

func TestM13BatchFertilizeSkipsRipeAndAlreadyFedGround(t *testing.T) {
	g := New()
	g.Plots[0] = Plot{Crop: CropWheat, Growth: .5, Fertilized: true}
	g.Plots[1] = Plot{Crop: CropBerry, Growth: .5}
	g.Plots[2] = Plot{Crop: CropWheat, Growth: .7}
	g.Plots[3] = Plot{Crop: CropWheat, Growth: 1}
	g.Inv[Fertilizer] = 1
	old := g
	p := g.PreviewFieldBatch(1, Fertilizer)
	if p.Action != FieldBatchFertilize || p.Count != 2 || p.Ready || p.Cells[0] != world.FieldDefault(1) ||
		p.Cells[1] != world.FieldDefault(2) || g != old {
		t.Fatalf("fertilizer correctly selects two eligible cells only: %+v", p)
	}
	g.FieldWork(1, Fertilizer, true)
	if g != old {
		t.Fatal("shortage must not fertilize only one")
	}
	g.Inv[Fertilizer]++
	if p = g.PreviewFieldBatch(1, Fertilizer); !p.Ready {
		t.Fatal("exactly sufficient fertilizer is ready")
	}
	g.FieldWork(1, Fertilizer, true)
	if !g.Plots[1].Fertilized || !g.Plots[2].Fertilized || g.Plots[3].Fertilized || g.Inv[Fertilizer] != 0 {
		t.Fatal("wrong plots fertilized")
	}
}

func TestM13BatchPreviewSourceNoOpCases(t *testing.T) {
	g := New()
	for _, tc := range []struct{ target, item int }{{-1, WheatSeed}, {6, WheatSeed}, {9999, WheatSeed}, {1, Hands}, {1, MelonSeed}} {
		if p := g.PreviewFieldBatch(tc.target, tc.item); p != (FieldBatch{}) {
			t.Fatalf("no-op, locked or out of season %+v: %+v", tc, p)
		}
	}
	g.Coins, g.Inv[WheatSeed] = 0, 0
	if !g.EmergencySeed() || g.PreviewFieldBatch(0, WheatSeed) != (FieldBatch{}) {
		t.Fatal("single emergency seed is not a fictitious batch")
	}
	g.Area, g.Inv[WheatSeed] = Town, 6
	if p := g.PreviewFieldBatch(0, WheatSeed); p.Count != 0 {
		t.Fatal("no batch preview off farm")
	}
}

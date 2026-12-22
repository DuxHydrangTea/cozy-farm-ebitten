package river_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world/river"
)

func TestRiversideCropLoop(t *testing.T) {
	s := river.New()
	p, d := river.At(59, 94), river.At(1, 0)
	known := map[river.Crop]bool{}
	names := map[string]bool{}
	crops := river.Crops()
	if len(crops) != 28 || crops[0] != river.CropWheat {
		t.Fatalf("expected 28 art-backed crop IDs, wheat first: %v", crops)
	}
	for _, c := range crops {
		t.Run(c.Name(), func(t *testing.T) {
			if !c.Valid() || c.Name() == "" || known[c] || names[c.Name()] || c.HarvestCoins() <= 0 {
				t.Fatalf("invalid or duplicate crop: %d %q", c, c.Name())
			}
			known[c], names[c.Name()] = true, true
			s.Economy.Bag[river.SeedItem(c)] = 1

			s.SelectedCrop = c
			s.Fields[p.ID()] = river.Plot{}
			if s.Use(river.Sow, p, d, 0) != 1 || s.Fields[p.ID()].Crop != c || !s.Fields[p.ID()].Planted {
				t.Fatalf("plant did not record %d: %+v", c, s.Fields[p.ID()])
			}
			s.SelectedCrop = river.CropTomato
			if s.Use(river.Sow, p, d, 0) != 0 || s.Fields[p.ID()].Crop != c {
				t.Fatal("sowing over planted crop changed its type")
			}
			beforeCoins, beforeHarvest := s.Coins, s.Harvest
			if s.Use(river.Reap, p, d, 0) != 0 || s.Coins != beforeCoins || s.Harvest != beforeHarvest {
				t.Fatal("harvested a seed")
			}
			maxDays := 32 // worst-case no rain/water at the shared 25% growth rate
			for i := 0; i < maxDays && s.Fields[p.ID()].Growth < 1; i++ {
				s.Advance(river.Day)
			}
			if s.Fields[p.ID()].Growth != 1 || s.Use(river.Reap, p, d, 0) != 1 {
				t.Fatalf("could not harvest fully grown crop: %+v", s.Fields[p.ID()])
			}
			if s.Coins != beforeCoins || s.BagQty(river.ProduceItem(c)) != 1 || s.Harvest != beforeHarvest+1 || s.Use(river.Reap, p, d, 0) != 0 {
				t.Fatal("incorrect payout, count, or allowed duplicate harvest")
			}
			f := s.Fields[p.ID()]
			if c.Orchard() {
				if !f.Planted || f.Crop != c || f.Growth != .8 {
					t.Fatalf("orchard didn't reset to mature, fruitless tree: %+v", f)
				}
				if s.Use(river.Clear, p, d, 0) != 1 {
					t.Fatal("could not clear planted orchard tree")
				}
			} else if f.Planted || f.Crop != river.CropWheat || f.Growth != 0 {
				t.Fatalf("annual crop cleared incorrectly: %+v", f)
			}
		})
	}
}

func TestRiversideCropCycleAndGrowthBalance(t *testing.T) {
	s := river.New()
	crops := river.Crops()
	if got := s.CycleCrop(-1); got != crops[len(crops)-1] {
		t.Fatalf("previous from wheat = %s", got.Name())
	}
	for _, want := range crops {
		if got := s.CycleCrop(1); got != want {
			t.Fatalf("next = %s, want %s", got.Name(), want.Name())
		}
	}
	s.SelectedCrop = river.Crop(255)
	if got := s.CycleCrop(0); got != river.CropWheat {
		t.Fatal("invalid selection did not reset")
	}
	d := river.At(1, 0)
	p := river.At(59, 94)
	s.SelectedCrop = river.Crop(255)
	if s.Use(river.Sow, p, d, 0) != 0 || s.Fields[p.ID()].Planted {
		t.Fatal("invalid crop could be planted")
	}
	for i, c := range []river.Crop{river.CropWheat, river.CropCarrot, river.CropApple} {
		s.Fields[p.Add(0, i).ID()] = river.Plot{Planted: true, Moist: 100, Crop: c}
	}
	s.Advance(river.Day)
	wheat, carrot, tree := s.Fields[p.ID()].Growth, s.Fields[p.Add(0, 1).ID()].Growth, s.Fields[p.Add(0, 2).ID()].Growth
	if math.Abs(wheat-1.0/3) > 1e-8 || !(carrot > wheat && wheat > tree) || river.CropWheat.HarvestCoins() != 6 {
		t.Fatalf("unexpected progression: wheat=%f carrot=%f tree=%f", wheat, carrot, tree)
	}
}

func TestRiversideCropSaveCompatibility(t *testing.T) {
	s := river.New()
	wheat, tree := river.At(59, 94), river.At(59, 95)
	s.Fields[wheat.ID()] = river.Plot{Planted: true, Growth: .6, Moist: 87}
	legacy, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(legacy, []byte("\"crop\"")) {
		t.Fatal("legacy/wheat plots should preserve original JSON encoding")
	}
	path := filepath.Join(t.TempDir(), "synthetic-river.json")
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := save.OpenRiver(path)
	if err != nil || loaded.Fields[wheat.ID()] != s.Fields[wheat.ID()] || loaded.Fields[wheat.ID()].Crop != river.CropWheat || loaded.Version != 1 {
		t.Fatalf("older save did not keep planted wheat: %v", err)
	}
	loaded.SelectedCrop = river.CropPear
	loaded.Fields[tree.ID()] = river.Plot{Planted: true, Growth: .82, Moist: 71, Crop: river.CropPear}
	if err := save.SaveRiver(path, loaded); err != nil {
		t.Fatal(err)
	}
	next, err := save.OpenRiver(path)
	if err != nil || next.Fields[tree.ID()] != loaded.Fields[tree.ID()] || next.Fields[wheat.ID()] != loaded.Fields[wheat.ID()] || next.SelectedCrop != river.CropWheat || next.Version != 1 {
		t.Fatalf("roundtrip lost crop state or saved session selection: %v", err)
	}
	for _, bad := range []river.Plot{
		{Planted: true, Crop: river.Crop(255)},
		{Crop: river.CropPumpkin},
		{Bare: true, Planted: true, Crop: river.CropWheat},
	} {
		next.Fields[tree.ID()] = bad
		if err := save.SaveRiver(path, next); err == nil {
			t.Fatalf("saved invalid crop plot: %+v", bad)
		}
	}
	onDisk, err := save.OpenRiver(path)
	if err != nil || onDisk.Fields[tree.ID()] != loaded.Fields[tree.ID()] {
		t.Fatalf("invalid save changed existing healthy file: %v", err)
	}
	invalid := bytes.Replace(legacy, []byte(fmt.Sprintf("\"%d\":{", wheat.ID())), []byte(fmt.Sprintf("\"%d\":{\"crop\":255,", wheat.ID())), 1)
	if bytes.Equal(invalid, legacy) {
		t.Fatal("fixture patch did not inject malformed crop")
	}
	if err := os.WriteFile(path, invalid, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := save.OpenRiver(path); err == nil {
		t.Fatal("loader accepted unknown persisted crop ID")
	}
}

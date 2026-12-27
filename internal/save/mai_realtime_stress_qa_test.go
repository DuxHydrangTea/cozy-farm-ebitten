package save

import (
	r "cozyfarm.local/golang/internal/world/river"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

func TestMaiRealtimeStressFixture(t *testing.T) {
	out := os.Getenv("MAI_REALTIME_STRESS_PATH")
	if out == "" {
		t.Skip("isolated opt-in synthetic fixture only")
	}
	s := r.New()
	// These resources and watering refills are synthetic sandbox shortcuts;
	// every pen/animal/field/seed/hive/silo mutation goes through the domain.
	s.Coins, s.Wood = 1000000, 10000
	removed := 0
	for i := len(s.Objects) - 1; i >= 0; i-- {
		if !s.Objects[i].Kind.Interactive() && s.Remove(i) {
			removed++
		}
	}
	countPens := func() int {
		n := 0
		for _, o := range s.Objects {
			if o.Kind.Pen() {
				n++
			}
		}
		return n
	}
	place := func(k r.Kind, p r.Cell) bool {
		if s.Stock[k] == 0 && s.Acquire(k, false) != "Đã thêm vào kho xây dựng" {
			t.Fatalf("acquire %v", k)
		}
		return s.Place(r.Object{Kind: k, Foot: p}, -1, true) == ""
	}
	// Legal regular south-facing separated pens. Grid offsets avoid crowding.
	for _, stride := range []int{11, 10, 9, 8} {
		if countPens() >= 75 {
			break
		}
		for y := 12; y <= 119 && countPens() < 75; y += 10 {
			for x := 8; x <= 191 && countPens() < 75; x += stride {
				k := r.Coop
				if countPens()%3 == 0 {
					k = r.Barn
				}
				p := r.At(y, x)
				if r.Land(p) != r.Grass {
					continue
				}
				if !place(k, p) {
					continue
				}
				i := s.Index(p)
				st, ok := s.PenStatusAt(i)
				if !ok || st.Capacity != 4 || !st.PenLayoutValid() {
					t.Fatalf("new pen at %v invalid %+v", p, st)
				}
			}
		}
	}
	if n := countPens(); n != 75 {
		t.Fatalf("got %d pens, want 75", n)
	}
	animalCount, hens, cows := 0, 0, 0
	for i, o := range s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		s.Player = o.Door().Center()
		for len(s.Objects[i].Herd) < 4 {
			if !s.BuyAnimal(i) {
				t.Fatalf("buy animal pen %v", o.Foot)
			}
		}
		animalCount += len(s.Objects[i].Herd)
		if o.Kind == r.Coop {
			hens += len(s.Objects[i].Herd)
		} else {
			cows += len(s.Objects[i].Herd)
		}
	}
	if animalCount != 300 {
		t.Fatalf("got %d animals", animalCount)
	}
	// Two working silos and ten hives via normal quotes/commits.
	silos := 0
	for y := 6; y < 123 && silos < 2; y += 3 {
		for x := 8; x < 191 && silos < 2; x += 4 {
			if r.Land(r.At(y, x)) == r.Grass && place(r.Silo, r.At(y, x)) {
				silos++
			}
		}
	}
	if silos != 2 {
		t.Fatalf("silos %d", silos)
	}
	hiveBuy := func() {
		q, e := s.BeginHiveAction(r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.CommitHiveAction(q); e != nil {
			t.Fatal(e)
		}
	}
	hives := 0
	for y := 6; y < 123 && hives < 10; y += 3 {
		for x := 8; x < 191 && hives < 10; x += 3 {
			p := r.At(y, x)
			if r.Land(p) != r.Grass || s.Index(p) >= 0 {
				continue
			}
			if s.HiveStock() == 0 {
				hiveBuy()
			}
			q, e := s.BeginHiveAction(r.HiveActionRequest{Action: r.HivePlace, ToCell: p})
			if e != nil {
				continue
			}
			if _, e = s.CommitHiveAction(q); e != nil {
				t.Fatal(e)
			}
			hives++
		}
	}
	if hives != 10 {
		t.Fatalf("hives %d", hives)
	}
	// Seed and irrigate staggered batches, advancing through actual simulation.
	// Every plant is selected and sown from a finite purchased seed inventory.
	eligible := []r.Cell{}
	for id := 0; id < r.Size; id++ {
		p := r.From(id)
		if s.CanCultivate(p) {
			eligible = append(eligible, p)
		}
	}
	t.Logf("cleared=%d pens=%d candidatePlots=%d animals=%d (hen=%d cow=%d)", removed, countPens(), len(eligible), animalCount, hens, cows)
	if len(eligible) < 10000 {
		t.Fatalf("only %d legal plots", len(eligible))
	}
	// Count the existing starter tilled plots in the target if legal: keep
	// any inherited extra empty soil explicitly visible in the final summary.
	planted := 0
	crops := []r.Crop{r.CropWheat, r.CropTomato, r.CropCarrot, r.CropCorn, r.CropPumpkin, r.CropApple, r.CropCherry, r.CropPeach, r.CropPear, r.CropStrawberry}
	for _, p := range eligible {
		if planted >= 10000 {
			break
		}
		if _, ok := s.Fields[p.ID()]; !ok {
			if s.Use(r.Hoe, p, r.At(-1, 0), 0) != 1 {
				continue
			}
		}
		// Different crops grouped in blocks, selected by actual Sow API.
		c := crops[(planted/100)%len(crops)]
		s.SelectedCrop = c
		if s.BagQty(r.SeedItem(c)) == 0 && !s.BuySeeds(c, 99) {
			t.Fatalf("seed buy %v", c)
		}
		if s.Use(r.Sow, p, r.At(-1, 0), 0) != 1 {
			continue
		}
		if planted%3 != 0 {
			s.Can = s.Capacity()
			if s.Use(r.Pour, p, r.At(-1, 0), 0) != 1 {
				t.Fatalf("water %v", p)
			}
		}
		planted++
		// Debug growth acceleration is scoped to this fixture creation only;
		// resulting moisture/growth remain normal persisted values.
		if planted == 2500 {
			s.DebugGrowth = 120
			s.Advance(180)
			s.DebugGrowth = 0
		} else if planted == 5500 {
			s.DebugGrowth = 60
			s.Advance(25)
			s.DebugGrowth = 0
		}
	}
	if planted != 10000 {
		t.Fatalf("planted %d", planted)
	}
	// Give every second pen a normal trough allotment. Others are unfed
	// witnesses. Populate an auto silo via normal action, not raw data.
	s.BuyFeed(600)
	nPen := 0
	for i, o := range s.Objects {
		if o.Kind.Pen() {
			if nPen%2 == 0 {
				s.Player = o.Door().Center()
				s.FeedPen(i)
			}
			nPen++
		}
	}
	for i, o := range s.Objects {
		if o.Kind != r.Silo {
			continue
		}
		s.Player = o.Door().Center()
		if s.BagQty(r.RationItem) < 120 && !s.BuyFeed(120) {
			t.Fatal("silo ration buy")
		}
		q, e := s.BeginSiloAction(i, r.SiloDeposit, 120)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.CommitSiloAction(q); e != nil {
			t.Fatal(e)
		}
		if !s.Silo.Auto {
			q, e = s.BeginSiloAction(i, r.SiloToggleAuto, 0)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = s.CommitSiloAction(q); e != nil {
				t.Fatal(e)
			}
		}
	}
	s.DebugGrowth = 0
	s.Player = r.StarterPosition().Center()
	if msg := s.Routes(); msg != "" {
		t.Fatal(msg)
	}
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
	if e := SaveRiver(out, s); e != nil {
		t.Fatal(e)
	}
	loaded, e := OpenRiver(out)
	if e != nil {
		t.Fatal(e)
	}
	if msg := loaded.Routes(); msg != "" {
		t.Fatal(msg)
	}
	if e = loaded.Validate(); e != nil {
		t.Fatal(e)
	}
	var n, ready, mid, fresh, wet, dry, penN, ac, hiveN, fed int
	var cropTypes = map[r.Crop]int{}
	for _, f := range loaded.Fields {
		if !f.Planted {
			continue
		}
		n++
		cropTypes[f.Crop]++
		if f.Growth >= 1 {
			ready++
		} else if f.Growth > 0 {
			mid++
		} else {
			fresh++
		}
		if f.Moist >= 60 {
			wet++
		} else if f.Moist < 1 {
			dry++
		}
	}
	for i, o := range loaded.Objects {
		if o.Kind.Pen() {
			penN++
			ac += len(o.Herd)
			if o.Feed > 0 {
				fed++
			}
			p, ok := loaded.PenStatusAt(i)
			if !ok || !p.PenLayoutValid() || p.Capacity != 4 || len(o.Herd) != 4 {
				t.Fatalf("loaded pen %v %+v", o.Foot, p)
			}
		}
		if o.Kind == r.Hive && o.Hive != nil {
			hiveN++
		}
	}
	if n != 10000 || ac != 300 || penN != 75 || hiveN != 10 || loaded.Version != 9 || ready == 0 || mid == 0 || fresh == 0 || wet == 0 || dry == 0 || fed == 0 || fed == penN {
		t.Fatalf("stress rejected: n=%d ac=%d pens=%d hive=%d version=%d ripe=%d mid=%d fresh=%d wet=%d dry=%d fed=%d", n, ac, penN, hiveN, loaded.Version, ready, mid, fresh, wet, dry, fed)
	}
	b, e := os.ReadFile(out)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("STRESS_PASS version=%d cultivated=%d planted=%d ripe=%d intermediate=%d fresh=%d wet=%d dry=%d species=%v animals=%d hen=%d cow=%d validPens=%d fedPens=%d hives=%d silo=%d auto=%v minute=%d sha256=%x bytes=%d", loaded.Version, len(loaded.Fields), n, ready, mid, fresh, wet, dry, cropTypes, ac, hens, cows, penN, fed, hiveN, loaded.Silo.Rations, loaded.Silo.Auto, loaded.Minutes, sha256.Sum256(b), len(b))
	fmt.Printf("fixture written and validated via SaveRiver/OpenRiver: %s\n", out)
}

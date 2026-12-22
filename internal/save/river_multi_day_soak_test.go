package save

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverSoakThirtyTwoFarmDays(t *testing.T) {
	const days = 32
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	wheat, tomato, carrot, apple := r.ProduceItem(r.CropWheat), r.ProduceItem(r.CropTomato), r.ProduceItem(r.CropCarrot), r.ProduceItem(r.CropApple)
	bag := map[r.FarmItem]int{r.SeedItem(r.CropWheat): 12, r.RationItem: 9}
	queue := map[r.FarmItem]int{}
	price := map[r.FarmItem]int{wheat: 6, tomato: 7, carrot: 5, apple: 12, r.EggItem: 5, r.MilkItem: 8, r.FlourItem: 8, r.CheeseItem: 11}
	seedPrice := map[r.Crop]int{r.CropWheat: 2, r.CropTomato: 3, r.CropCarrot: 2, r.CropApple: 4}
	sellable := []r.FarmItem{wheat, tomato, carrot, apple, r.EggItem, r.MilkItem, r.FlourItem, r.CheeseItem}
	reserve := map[r.FarmItem]int{wheat: 4, tomato: 1, carrot: 1, apple: 1, r.EggItem: 2, r.MilkItem: 1, r.FlourItem: 1, r.CheeseItem: 1}
	type order struct {
		reward   int
		quantity map[r.FarmItem]int
	}
	orders := []order{{22, map[r.FarmItem]int{wheat: 3}}, {22, map[r.FarmItem]int{r.EggItem: 2, r.MilkItem: 1}}, {23, map[r.FarmItem]int{r.FlourItem: 1, r.CheeseItem: 1}}}
	cash, in, out := 100, 0, 0
	collect, crops, orchard, sow, water, extracted, processed := 0, 0, 0, 0, 0, 0, 0
	delivered, lastOrder, shipped, withdrawn, paid, empty, stale, reopens := 0, -1, 0, 0, 0, 0, 0, 0
	produced, full, hungry := 0, 0, 0
	day := 0
	pay := func(n int) { cash -= n; out += n }
	earn := func(n int) { cash += n; in += n }
	check := func(when string) {
		t.Helper()
		if cash != 100+in-out || s.Coins != cash || cash < 0 || s.DebugGrowth != 0 {
			t.Fatalf("day %d %s: coins=%d want=%d IN=%d OUT=%d debug=%d", day, when, s.Coins, cash, in, out, s.DebugGrowth)
		}
		slots := 0
		for id := r.FarmItem(0); id < r.FarmItemCount; id++ {
			n := bag[id]
			if n < 0 || s.BagQty(id) != n || s.ShipQty(id) != queue[id] {
				t.Fatalf("day %d %s item %v: bag %d want %d; queue %d want %d", day, when, id, s.BagQty(id), n, s.ShipQty(id), queue[id])
			}
			slots += (n + r.StackLimit - 1) / r.StackLimit
		}
		if slots > r.BagSlots || s.ValidateEconomy() != nil || !s.Fits(s.Player) {
			t.Fatalf("day %d %s: invalid bag, economy or position", day, when)
		}
	}
	reopen := func() {
		t.Helper()
		if err := SaveRiverObserved(path, s, &rev); err != nil {
			t.Fatalf("day %d: save %v", day, err)
		}
		prev := s
		var next RiverRevision
		s, next, err = OpenRiverObserved(path)
		if err != nil || next != rev {
			t.Fatalf("day %d: reopen/token %v", day, err)
		}
		if s.Minutes != prev.Minutes || s.Seed != prev.Seed || s.Phase != prev.Phase || s.Remaining != prev.Remaining ||
			s.Player != prev.Player || s.Stock != prev.Stock || s.Wood != prev.Wood || s.Can != prev.Can ||
			!reflect.DeepEqual(s.Fields, prev.Fields) || !reflect.DeepEqual(s.Objects, prev.Objects) || !reflect.DeepEqual(s.Economy, prev.Economy) {
			t.Fatalf("day %d: world or progress changed on reopen", day)
		}
		reopens++
		check("reopen")
	}
	find := func(kind r.Kind) int {
		t.Helper()
		for i, o := range s.Objects {
			if o.Kind == kind {
				return i
			}
		}
		t.Fatalf("missing kind %v", kind)
		return -1
	}
	atDoor := func(i int) {
		t.Helper()
		o := s.Objects[i]
		p := o.Door().Center()
		if !s.Fits(p) {
			t.Fatalf("day %d: blocked station door %v", day, o.Kind)
		}
		s.Player = p
		if s.Nearby(o.Foot) != i {
			t.Fatalf("day %d: station not reachable %v", day, o.Kind)
		}
	}
	// For this world/persistence soak, position the synthetic player only on
	// tested walkable approach tiles; desktop movement has its own native replay.
	use := func(tool r.Tool, cell r.Cell) {
		t.Helper()
		for _, dir := range []r.Cell{r.At(0, 1), r.At(1, 0), r.At(0, -1), r.At(-1, 0)} {
			p := cell.Add(-dir.Row, -dir.Col).Center()
			if !s.Fits(p) {
				continue
			}
			s.Player = p
			if s.Use(tool, cell, dir, 0) != 1 {
				t.Fatalf("day %d: tool %v failed at valid crop %v", day, tool, cell)
			}
			return
		}
		t.Fatalf("day %d: no valid crop approach %v", day, cell)
	}
	plots := []struct {
		cell r.Cell
		crop r.Crop
	}{
		{r.At(59, 94), r.CropWheat}, {r.At(59, 95), r.CropWheat}, {r.At(59, 96), r.CropWheat}, {r.At(59, 97), r.CropWheat},
		{r.At(60, 94), r.CropWheat}, {r.At(60, 95), r.CropWheat}, {r.At(60, 96), r.CropTomato}, {r.At(60, 97), r.CropCarrot}, {r.At(61, 94), r.CropApple},
	}
	well, coop, barn := find(r.Well), find(r.Coop), find(r.Barn)
	s.Acquire(r.Glass, false)
	pay(80)
	if s.Stock[r.Glass] != 1 {
		t.Fatal("legal purchase did not add Glass stock")
	}
	glass := -1
	for row := 54; row <= 59 && glass < 0; row++ {
		for col := 77; col <= 87 && glass < 0; col++ {
			spot := r.Object{Kind: r.Glass, Foot: r.At(row, col)}
			if s.Fits(spot.Door().Center()) && s.Place(spot, -1, false) == "" && s.Place(spot, -1, true) == "" {
				glass = s.Index(spot.Foot)
			}
		}
	}
	if glass < 0 || s.Stock[r.Glass] != 0 {
		t.Fatal("no legal Glass placement")
	}
	atDoor(glass)
	check("build greenhouse")
	var oldReceipt *r.ShipmentReceipt
	var oldLines []r.ShipmentLine
	waterPlots := func() {
		for _, p := range plots {
			f := s.Fields[p.cell.ID()]
			if f.Planted && f.Growth < 1 && f.Moist < 91 {
				if s.Can == 0 {
					atDoor(well)
					s.Interact(s.Objects[well].Foot)
					if s.Can != s.Capacity() {
						t.Fatal("refill failed")
					}
				}
				use(r.Pour, p.cell)
				water++
			}
		}
	}
	for day = 0; day < days; day++ {
		if s.Minutes != day*r.Day+360 || s.Economy.LastPaidDay != day {
			t.Fatalf("day %d not at expected dawn: %d", day, s.Minutes)
		}
		atDoor(well)
		s.Interact(s.Objects[well].Foot)
		if s.Can != s.Capacity() {
			t.Fatal("refill failed")
		}
		if day == 8 {
			atDoor(glass)
			if s.Objects[glass].Stored != 3 {
				t.Fatal("six-hour legacy batch did not finish")
			}
			s.Interact(s.Objects[glass].Foot)
			earn(12)
			if s.Objects[glass].Stored != 0 {
				t.Fatal("legacy collect")
			}
		}
		for _, p := range plots {
			f := s.Fields[p.cell.ID()]
			if f.Planted && f.Growth >= 1 {
				use(r.Reap, p.cell)
				bag[r.ProduceItem(p.crop)]++
				crops++
				if p.crop == r.CropApple {
					orchard++
					if q := s.Fields[p.cell.ID()]; !q.Planted || q.Crop != p.crop || q.Timing().Phase != r.CropCycleFruit || q.Timing().Fraction != 0 {
						t.Fatal("perennial did not reset fruit phase only")
					}
				}
			}
			if !s.Fields[p.cell.ID()].Planted {
				seed := r.SeedItem(p.crop)
				if bag[seed] == 0 {
					if !s.BuySeeds(p.crop, 1) {
						t.Fatalf("day %d: buy seed %v", day, p.crop)
					}
					pay(seedPrice[p.crop])
					bag[seed]++
				}
				s.SelectedCrop = p.crop
				use(r.Sow, p.cell)
				bag[seed]--
				sow++
			}
		}
		for _, pen := range []int{coop, barn} {
			// Deliberately leave occupied pens alone sometimes to exercise full stalls.
			if pen == coop && day%11 >= 2 && day%11 <= 6 {
				continue
			}
			atDoor(pen)
			want := 0
			for _, animal := range s.Objects[pen].Herd {
				want += animal.Goods
			}
			p := s.CollectPenYield(pen)
			if p.Taken() != want || p.Left() != 0 {
				t.Fatalf("day %d bad collection plan %+v want %d", day, p, want)
			}
			bag[p.Item] += want
			collect += want
		}
		if day == 12 {
			atDoor(coop)
			if !s.BuyAnimal(coop) {
				t.Fatal("second-wave pen purchase failed")
			}
			pay(36)
		}
		if day%6 == 3 {
			if !s.BuyFeed(3) {
				t.Fatal("feed purchase failed")
			}
			pay(9)
			bag[r.RationItem] += 3
		}
		if !s.CutFodder() || s.CutFodder() {
			t.Fatalf("day %d daily forage limit broken", day)
		}
		bag[r.RationItem] += 3
		if day%8 < 5 {
			for _, pen := range []int{coop, barn} {
				atDoor(pen)
				o := s.Objects[pen]
				want := min(len(o.Herd)*3-o.Feed, bag[r.RationItem])
				if got := s.FeedPen(pen); got != want {
					t.Fatalf("day %d feed %d want %d", day, got, want)
				}
				bag[r.RationItem] -= want
			}
		}
		if delivered%3 == 2 {
			if bag[r.FlourItem] == 0 && bag[wheat] > 0 {
				if !s.ProcessFarmBatch(1, 1) {
					t.Fatal("mill flour")
				}
				bag[wheat]--
				bag[r.FlourItem]++
				processed++
			}
			if bag[r.CheeseItem] == 0 && bag[r.MilkItem] > 0 {
				if !s.ProcessFarmBatch(2, 1) {
					t.Fatal("make cheese")
				}
				bag[r.MilkItem]--
				bag[r.CheeseItem]++
				processed++
			}
		}
		offer := s.LocalOrder()
		wantOrder := orders[delivered%len(orders)]
		can := day > lastOrder
		for id, n := range wantOrder.quantity {
			can = can && bag[id] >= n
		}
		if offer.Sequence != delivered || offer.Reward != wantOrder.reward || len(offer.Lines) != len(wantOrder.quantity) ||
			s.CanFulfillLocalOrder(offer.Sequence) != can {
			t.Fatalf("day %d: wrong order availability: %+v", day, offer)
		}
		for _, line := range offer.Lines {
			if wantOrder.quantity[line.Item] != line.Quantity {
				t.Fatal("wrong order line")
			}
		}
		if can {
			if !s.FulfillLocalOrder(offer.Sequence) {
				t.Fatal("order refused valid wallet/stock")
			}
			for id, n := range wantOrder.quantity {
				bag[id] -= n
			}
			earn(wantOrder.reward)
			delivered++
			lastOrder = day
			if s.FulfillLocalOrder(offer.Sequence) || s.FulfillLocalOrder(delivered) {
				t.Fatal("same-day order replay")
			}
		}
		if day%3 == 1 {
			atDoor(glass)
			for _, crop := range []r.Crop{r.CropWheat, r.CropTomato, r.CropCarrot, r.CropApple} {
				produce, seed := r.ProduceItem(crop), r.SeedItem(crop)
				if bag[produce] > reserve[produce] {
					if !s.ExtractGreenhouseSeed(glass, crop) {
						t.Fatal("greenhouse extraction failed")
					}
					bag[produce]--
					bag[seed] += 2
					extracted++
				}
			}
		}
		if day%7 != 6 {
			for _, item := range sellable {
				n := max(0, bag[item]-reserve[item])
				if n > 0 {
					if !s.Ship(item, n) {
						t.Fatalf("day %d queue refused %v qty%d", day, item, n)
					}
					bag[item] -= n
					queue[item] += n
					shipped += n
				}
			}
		}
		if day%5 == 0 {
			for _, item := range sellable {
				if queue[item] == 0 {
					continue
				}
				if s.MaxWithdrawShip(item) < 1 || !s.WithdrawShip(item, 1) {
					t.Fatal("withdraw one before dawn")
				}
				bag[item]++
				queue[item]--
				withdrawn++
				break
			}
		}
		waterPlots()
		s.Advance(12 * 60)
		check("dusk/no premature payment")
		waterPlots()
		if day == 7 {
			atDoor(glass)
			wood := s.Wood
			s.Interact(s.Objects[glass].Foot)
			if s.Objects[glass].Work != 6 || s.Wood != wood-2 {
				t.Fatal("legacy batch start")
			}
			reopen()
		}
		s.Advance(12*60 - 1)
		if s.Minutes%r.Day != 359 || s.Economy.LastPaidDay != day {
			t.Fatal("settled before dawn")
		}
		check("05:59")
		reopen()
		var shadow *r.State
		var shadowToken RiverRevision
		if day%7 == 3 {
			shadow, shadowToken, err = OpenRiverObserved(path)
			if err != nil || !shadow.BuySeeds(r.CropWheat, 1) {
				t.Fatalf("day %d shadow branch setup: %v", day, err)
			}
		}
		// Independently account for supply limits and rotating pen allocation.
		type penOracle struct {
			feed int
			herd []r.Animal
		}
		before := make(map[int]penOracle)
		for _, pen := range []int{coop, barn} {
			o := s.Objects[pen]
			h := append([]r.Animal(nil), o.Herd...)
			feed := o.Feed
			for j := range h {
				k := (day + 1 + j) % len(h)
				if h[k].Goods == 3 {
					full++
					continue
				}
				if feed == 0 {
					hungry++
					continue
				}
				h[k].Goods++
				feed--
				produced++
			}
			before[pen] = penOracle{feed, h}
		}
		var wantLines []r.ShipmentLine
		total := 0
		for _, item := range sellable {
			if n := queue[item]; n > 0 {
				total += n * price[item]
				wantLines = append(wantLines, r.ShipmentLine{Item: item, Quantity: n, UnitPrice: price[item]})
			}
		}
		slices.SortFunc(wantLines, func(a, b r.ShipmentLine) int { return int(a.Item - b.Item) })
		s.Advance(1)
		earn(total)
		clear(queue)
		if total > 0 {
			paid++
			oldReceipt = &r.ShipmentReceipt{PaidDay: day + 1, Total: total}
			oldLines = wantLines
		} else {
			empty++
		}
		got := s.Economy.LatestReceipt
		if s.Minutes%r.Day != 360 || s.Economy.LastPaidDay != day+1 || s.Economy.LastPayment != total ||
			(got == nil) != (oldReceipt == nil) || got != nil && (got.PaidDay != oldReceipt.PaidDay || got.Total != oldReceipt.Total || !slices.Equal(got.Lines, oldLines)) {
			t.Fatalf("day %d inaccurate/new receipt or totals: got %+v paid=%d want %+v", day, got, total, oldReceipt)
		}
		for pen, want := range before {
			o := s.Objects[pen]
			if o.Feed != want.feed || !slices.Equal(o.Herd, want.herd) {
				t.Fatalf("day %d pen applied differently than oracle: %+v want %+v", day, o, want)
			}
		}
		check("06:00")
		reopen()
		if shadow != nil {
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			old := shadowToken
			if err = SaveRiverObserved(path, shadow, &shadowToken); !errors.Is(err, ErrRiverSaveConflict) || shadowToken != old {
				t.Fatalf("day %d stale competition: %v", day, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("stale writer changed primary bytes")
			}
			stale++
		}
		// Advance a re-opened copy one further minute without writing, so the
		// next iteration keeps the authoritative farm on the exact 06:00 edge.
		probe, _, err := OpenRiverObserved(path)
		if err != nil {
			t.Fatal(err)
		}
		probe.Advance(1)
		if probe.Coins != cash || probe.Economy.LastPaidDay != day+1 || !reflect.DeepEqual(probe.Economy.LatestReceipt, s.Economy.LatestReceipt) {
			t.Fatal("minute after loaded dawn paid or changed receipt again")
		}
	}
	if crops < 35 || orchard < 3 || sow < 35 || water < 150 || collect < 30 || extracted < 4 ||
		processed < 2 || delivered < 6 || shipped < 35 || withdrawn < 2 || paid < 15 || empty < 4 || stale < 4 ||
		full == 0 || hungry == 0 || produced < 40 || reopens != 65 {
		t.Fatalf("soak coverage insufficient: crops=%d orchard=%d sow=%d water=%d collect=%d seeds=%d processed=%d orders=%d shipped=%d withdrawn=%d paid=%d empty=%d stale=%d full=%d hungry=%d produced=%d reopens=%d", crops, orchard, sow, water, collect, extracted, processed, delivered, shipped, withdrawn, paid, empty, stale, full, hungry, produced, reopens)
	}
	t.Logf("%d days at default growth, reopens=%d stale=%d, harvest=%d orchard=%d sow=%d water=%d, pen produced=%d collected=%d full=%d hungry=%d, extract=%d processed=%d orders=%d, shipped=%d withdrawn=%d paid=%d empty=%d, exact cash: 100 + %d - %d = %d", days, reopens, stale, crops, orchard, sow, water, produced, collect, full, hungry, extracted, processed, delivered, shipped, withdrawn, paid, empty, in, out, cash)
}

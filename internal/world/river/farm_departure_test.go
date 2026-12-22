package river

import "testing"

func TestRiverNextDawnDayMatchesPendingShipmentAtBoundaries(t *testing.T) {
	for _, v := range []struct {
		name           string
		now, wait, day int
	}{
		{"first dawn in a valid early profile", 359, 1, 0},
		{"first dawn has passed", 360, Day, 1},
		{"before midnight", Day - 1, 361, 1},
		{"at midnight", Day, 360, 1},
		{"one minute before next dawn", Day + 359, 1, 1},
		{"exactly at next dawn", Day + 360, Day, 2},
	} {
		t.Run(v.name, func(t *testing.T) {
			s := New()
			if v.now < 360 {
				s.Minutes = 0
				s.Economy = starterEconomy(s.Minutes)
				if err := s.Validate(); err != nil {
					t.Fatalf("valid early farm: %v", err)
				}
			}
			s.Advance(v.now - s.Minutes)
			day := s.NextDawnDay()
			if day != v.day || s.Minutes != v.now {
				t.Fatalf("quoted day index %d, want %d at %d", day, v.day, s.Minutes)
			}
			before := s.Coins
			s.Economy.Bag[EggItem] = 1
			if !s.Ship(EggItem, 1) {
				t.Fatal("queue fixture")
			}
			s.Advance(v.wait - 1)
			if s.Coins != before || s.ShipQty(EggItem) != 1 || s.Economy.LatestReceipt != nil {
				t.Fatal("shipment paid before the quoted dawn")
			}
			s.Advance(1)
			receipt := s.Economy.LatestReceipt
			if s.Coins != before+5 || s.ShipQty(EggItem) != 0 || receipt == nil || receipt.PaidDay != day {
				t.Fatal("actual settlement did not occur on the quoted date")
			}
			s.Advance(1)
			if s.Coins != before+5 {
				t.Fatal("repeated payment after dawn")
			}
		})
	}
}

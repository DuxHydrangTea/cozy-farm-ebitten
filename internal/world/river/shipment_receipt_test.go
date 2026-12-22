package river

import (
	"reflect"
	"testing"
)

func TestShipmentReceiptRecordsLastNonemptyDawnOnly(t *testing.T) {
	s := New()
	s.Economy.Bag[EggItem], s.Economy.Bag[MilkItem] = 3, 2
	if !s.Ship(MilkItem, 1) || !s.Ship(EggItem, 3) || !s.WithdrawShip(EggItem, 1) {
		t.Fatal("stage shipment")
	}
	s.Advance(Day - 1)
	if s.Coins != 100 || s.Economy.LatestReceipt != nil {
		t.Fatal("early settlement")
	}
	s.Advance(1)
	want := &ShipmentReceipt{PaidDay: 1, Total: 18, Lines: []ShipmentLine{
		{Item: EggItem, Quantity: 2, UnitPrice: 5},
		{Item: MilkItem, Quantity: 1, UnitPrice: 8},
	}}
	got := s.Economy.LatestReceipt
	if !reflect.DeepEqual(got, want) || s.Coins != 118 || s.Economy.LastPayment != 18 || s.ShipmentValue() != 0 {
		t.Fatalf("receipt=%+v coins=%d", got, s.Coins)
	}
	s.settleFarm()
	s.Advance(Day)
	if s.Coins != 118 || s.Economy.LastPayment != 0 || !reflect.DeepEqual(s.Economy.LatestReceipt, want) {
		t.Fatal("empty or duplicate settlement changed receipt or balance")
	}
	if !s.Ship(MilkItem, 1) {
		t.Fatal("stage later shipment")
	}
	s.Advance(Day)
	if s.Coins != 126 || s.Economy.LatestReceipt.PaidDay != 3 || s.Economy.LatestReceipt.Total != 8 || !reflect.DeepEqual(got, want) {
		t.Fatal("new receipt did not replace the old immutable snapshot")
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}

func TestShipmentReceiptValidationPreservesHistoricalPrices(t *testing.T) {
	good := ShipmentReceipt{PaidDay: 2, Total: 34, Lines: []ShipmentLine{
		{Item: EggItem, Quantity: 2, UnitPrice: 13},
		{Item: MilkItem, Quantity: 1, UnitPrice: 8},
	}}
	if !good.valid(3) {
		t.Fatal("historical price rejected")
	}
	cases := []struct {
		name   string
		change func(*ShipmentReceipt)
	}{
		{"day", func(r *ShipmentReceipt) { r.PaidDay = 4 }},
		{"total", func(r *ShipmentReceipt) { r.Total++ }},
		{"qty", func(r *ShipmentReceipt) { r.Lines[0].Quantity = 0 }},
		{"price", func(r *ShipmentReceipt) { r.Lines[0].UnitPrice = int(^uint(0) >> 1) }},
		{"order", func(r *ShipmentReceipt) { r.Lines[0], r.Lines[1] = r.Lines[1], r.Lines[0] }},
		{"duplicate", func(r *ShipmentReceipt) { r.Lines[1].Item = EggItem }},
		{"unsellable", func(r *ShipmentReceipt) { r.Lines[0].Item = RationItem }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := good
			bad.Lines = append([]ShipmentLine(nil), good.Lines...)
			tc.change(&bad)
			if bad.valid(3) {
				t.Fatalf("invalid receipt accepted: %+v", bad)
			}
		})
	}
	if (*ShipmentReceipt)(nil).valid(0) != true {
		t.Fatal("missing older field rejected")
	}
}

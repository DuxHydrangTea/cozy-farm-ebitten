package collection

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestUnitMigrationPreservesJournalIdentityAndClaims(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32), crop("crop.tomato", 33), crop("crop.carrot", 34), crop("crop.eggplant", 35))
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 2))
	first := s.Milestones["crops:25"]
	plan, err := c.PlanClaim(s, "crops:25")
	if err != nil {
		t.Fatal(err)
	}
	s = plan.Next
	// A removed historical entry must not be guessed from stale item IDs.
	s.Discoveries["old.unknown"] = Discovery{Category: "other", FirstDay: 1, Quantity: 3}
	original := s.clone()
	next, err := s.MigrateUnits(func(id string) uint64 {
		if id == "crop.wheat" {
			return 100
		}
		return 1
	})
	if err != nil || next.Schema != UnitSchemaVersion || !reflect.DeepEqual(s, original) {
		t.Fatal(next, err)
	}
	if next.Discoveries["crop.wheat"].Quantity != 200 || next.Discoveries["old.unknown"].Quantity != 3 || next.Cursor != s.Cursor || next.LastMinute != s.LastMinute || c.Progress(next, "crops") != c.Progress(s, "crops") {
		t.Fatal(next)
	}
	m := next.Milestones["crops:25"]
	if m.Reward.Coins != first.Reward.Coins*100 || !m.Claimed || m.EarnedDay != first.EarnedDay || m.EarnedCount != first.EarnedCount || m.TotalAtEarn != first.TotalAtEarn {
		t.Fatal(m)
	}
	if _, err = c.PlanClaim(next, "crops:25"); !errors.Is(err, ErrClaimed) {
		t.Fatal(err)
	}
	next2, out := mustApply(t, c, next, itemEvent(2, 0, Harvest, 33, 50))
	if next2.Schema != UnitSchemaVersion || next2.Discoveries["crop.tomato"].Quantity != 50 || !reflect.DeepEqual(out.NewMilestones, []string{"crops:50"}) || next2.Milestones["crops:50"].Reward.Coins != 2500 {
		t.Fatal(next2, out)
	}
	claim, err := c.PlanCoinClaim(next2, "crops:50", 10000, 20000)
	if err != nil || claim.CoinsAfter != 12500 {
		t.Fatal(claim, err)
	}
	// Already converted snapshots are copied, never multiplied again.
	repeat, err := next2.MigrateUnits(func(string) uint64 { return 100 })
	if err != nil || !reflect.DeepEqual(repeat, next2) {
		t.Fatal(repeat, err)
	}
	// Marker/reward combination is validated rather than accepted as arithmetic.
	forged := next2.clone()
	forged.Schema = SchemaVersion
	if forged.Validate() == nil {
		t.Fatal("scaled reward accepted in legacy schema")
	}
	forged = s.clone()
	forged.Schema = UnitSchemaVersion
	if forged.Validate() == nil {
		t.Fatal("legacy reward accepted in scaled schema")
	}
}

func TestUnitMigrationOverflowAndFreshJournal(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32))
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 1))
	d := s.Discoveries["crop.wheat"]
	d.Quantity = math.MaxUint64
	s.Discoveries["crop.wheat"] = d
	original := s.clone()
	next, err := s.MigrateUnits(func(string) uint64 { return 100 })
	if !errors.Is(err, ErrQuantity) || !reflect.DeepEqual(next, original) || !reflect.DeepEqual(s, original) {
		t.Fatal("overflow modified previous journal", err)
	}
	fresh, out := mustApply(t, c, State{Schema: UnitSchemaVersion}, itemEvent(1, 0, Harvest, 32, 100))
	if fresh.Schema != UnitSchemaVersion || fresh.Discoveries["crop.wheat"].Quantity != 100 || len(out.NewMilestones) != 3 || fresh.Milestones["crops:100"].Reward.Coins != 5000 {
		t.Fatal(fresh, out)
	}
	legacy, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 1))
	if legacy.Schema != SchemaVersion || legacy.Milestones["crops:100"].Reward.Coins != 50 {
		t.Fatal("classic/legacy policy changed")
	}
}

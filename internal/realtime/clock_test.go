package realtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func instant(t *testing.T, s string) time.Time {
	t.Helper()
	now, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return now
}

func cursorAt(t *testing.T, legacyMinute int, at time.Time, z FarmZone) (Cursor, Migration) {
	t.Helper()
	c, m, err := NewCursor(legacyMinute, at, z)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ValidateStateMinute(m.NewMinute); err != nil {
		t.Fatal(err)
	}
	return c, m
}

func TestMigrationExactlyAtFarmDawn(t *testing.T) {
	// Both observations fall near 06:00 ICT, independent of the original
	// saved time of day. Migration itself never runs dawn or pays an order.
	for _, at := range []string{"2026-12-28T05:59:59+07:00", "2026-12-28T06:00:01+07:00"} {
		t.Run(at, func(t *testing.T) {
			now := instant(t, at)
			legacy := 8*MinutesPerDay + 730
			c, m := cursorAt(t, legacy, now, Vietnam)
			if CareDay(m.NewMinute) != CareDay(legacy) || m.CareDayShift != 0 || m.NewMinute-legacy != m.MinuteShift {
				t.Fatalf("care-day reset: %+v", m)
			}
			local, err := c.AppliedLocalTime()
			if err != nil || local.Format(time.RFC3339) != at {
				t.Fatalf("local time %s %v", local, err)
			}
			p, err := c.Plan(now, 60)
			if err != nil || p.After != c || p.Minutes != 0 || p.ClockBackwards {
				t.Fatalf("retroactive migration: %+v %v", p, err)
			}
			oneSecondLater := now.Add(time.Second)
			p, err = c.Plan(oneSecondLater, 60)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if now.Second() == 59 {
				want = 1
			}
			if p.Minutes != want || p.After.AppliedUnix != oneSecondLater.Unix() {
				t.Fatalf("wrong boundary: %+v", p)
			}
			if int(CareDay(m.NewMinute+p.Minutes)-CareDay(m.NewMinute)) != want {
				t.Fatal("dawn count")
			}
		})
	}
}

func TestMigrationAllLocalMinutesAndCareDays(t *testing.T) {
	zone := Vietnam
	start := instant(t, "2026-12-28T00:00:00+07:00")
	// Every possible minute of a real day, on both sides of the logical dawn
	// and midnight, including old pre-first-dawn saves.
	for _, legacy := range []int{0, 359, 360, 719, 1439, 1440, 1799, 1800, 8720, 14580} {
		for minute := 0; minute < MinutesPerDay; minute++ {
			now := start.Add(time.Duration(minute)*time.Minute + 37*time.Second)
			c, migration, err := NewCursor(legacy, now, zone)
			if err != nil {
				t.Fatalf("old %d local %d: %v", legacy, minute, err)
			}
			if migration.NewMinute%MinutesPerDay != minute {
				t.Fatalf("old %d local %d: %+v", legacy, minute, migration)
			}
			shift := 0
			if legacy < DawnMinute && minute >= DawnMinute {
				shift = 1
			}
			if migration.CareDayShift != shift || CareDay(migration.NewMinute) != CareDay(legacy)+shift ||
				migration.MinuteShift != migration.NewMinute-legacy {
				t.Fatalf("old %d local %d: %+v", legacy, minute, migration)
			}
			if c.AppliedUnix != now.Unix() || c.AnchorUnix != now.Unix()-37 {
				t.Fatal("anchor precision")
			}
			if err := c.ValidateStateMinute(migration.NewMinute); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestClockReconcileOneToOneAndRemainder(t *testing.T) {
	start := instant(t, "2026-12-27T14:32:20+07:00")
	fake := NewFakeClock(start)
	cursor, m := cursorAt(t, 20000, fake.Now(), Vietnam)
	var elapsed int
	for _, tc := range []struct {
		duration time.Duration
		want     int
	}{
		{39 * time.Second, 0}, {time.Second, 1}, {30 * time.Second, 0},
		{30 * time.Second, 1}, {5 * time.Hour, 300}, {24 * time.Hour, 1440},
	} {
		fake.Advance(tc.duration)
		p, err := cursor.Plan(fake.Now(), 2*MinutesPerDay)
		if err != nil || p.Minutes != tc.want || p.RemainingMinutes != 0 || p.ClockBackwards {
			t.Fatalf("%s: %+v %v", tc.duration, p, err)
		}
		elapsed += p.Minutes
		cursor = p.After
		if err := cursor.ValidateStateMinute(m.NewMinute + elapsed); err != nil {
			t.Fatal(err)
		}
	}
	// Preserve subminute time across save JSON roundtrip.
	b, _ := json.Marshal(cursor)
	var loaded Cursor
	if err := json.Unmarshal(b, &loaded); err != nil || loaded != cursor {
		t.Fatalf("round-trip: %+v %v", loaded, err)
	}
}

func TestChunkedCatchUpMatchesSingleReconcile(t *testing.T) {
	start := instant(t, "2026-12-27T05:59:59+07:00")
	c, m := cursorAt(t, 50000, start, Vietnam)
	for _, hours := range []int{1, 5, 24, 7 * 24, 30 * 24} {
		t.Run(fmt.Sprint(hours), func(t *testing.T) {
			now := start.Add(time.Duration(hours)*time.Hour + 17*time.Second)
			full, err := c.Plan(now, MaxLogicalMinute)
			if err != nil {
				t.Fatal(err)
			}
			// Exact minute count includes the wall boundary crossed during
			// the first second, rather than truncating elapsed seconds.
			if full.Minutes != hours*60+1 {
				t.Fatalf("full plan %d, want %d", full.Minutes, hours*60+1)
			}
			for _, limit := range []int{1, 59, 60, 137, 1440} {
				working := c
				total := 0
				for {
					p, err := working.Plan(now, limit)
					if err != nil || p.Before != working || p.Minutes > limit {
						t.Fatalf("chunk %+v %v", p, err)
					}
					total += p.Minutes
					if err := p.After.ValidateStateMinute(m.NewMinute + total); err != nil {
						t.Fatal(err)
					}
					if p.RemainingMinutes != 0 && p.After.AppliedUnix%60 != 0 {
						t.Fatal("partial chunk cursor is not a minute boundary")
					}
					working = p.After
					if p.RemainingMinutes == 0 {
						break
					}
				}
				if total != full.Minutes || working != full.After {
					t.Fatalf("limit %d chunk total %d != full %d", limit, total, full.Minutes)
				}
			}
		})
	}
}

func TestBackwardsClockAndTimezoneDoNotReplay(t *testing.T) {
	at := instant(t, "2026-12-27T06:00:14+07:00")
	c, m := cursorAt(t, 12*MinutesPerDay+900, at, Vietnam)
	p, err := c.Plan(at.Add(59*time.Second), 60)
	if err != nil || p.Minutes != 1 {
		t.Fatalf("initial: %+v %v", p, err)
	}
	c = p.After
	for _, rollback := range []time.Time{at.Add(-24 * time.Hour), at, at.Add(30 * time.Second)} {
		r, err := c.Plan(rollback, 60)
		if err != nil || !r.ClockBackwards || r.Minutes != 0 || r.After != c || r.RemainingMinutes != 0 {
			t.Fatalf("rewind: %+v %v", r, err)
		}
	}
	// Same UTC instant reported with a different OS timezone is identical.
	reopen := at.Add(59 * time.Second).In(time.FixedZone("Other OS", -8*3600))
	r, err := c.Plan(reopen, 60)
	if err != nil || r.After != c || r.Minutes != 0 || r.ClockBackwards {
		t.Fatalf("OS zone changed: %+v %v", r, err)
	}
	r, err = c.Plan(at.Add(106*time.Second), 60)
	if err != nil || r.Minutes != 1 || r.After.ValidateStateMinute(m.NewMinute+2) != nil {
		t.Fatalf("elapsed twice: %+v %v", r, err)
	}
}

func TestFixedOffsetsAndDawnParity(t *testing.T) {
	at := instant(t, "2026-12-27T00:00:01Z")
	for _, z := range []FarmZone{Vietnam, {"UTC", 0}, {"UTC-03:30", -210}, {"UTC+05:45", 345}, {"UTC+14:00", 840}} {
		c, m := cursorAt(t, 5000, at, z)
		local, err := c.AppliedLocalTime()
		if err != nil || m.NewMinute%MinutesPerDay != local.Hour()*60+local.Minute() {
			t.Fatalf("zone %v, local %s, migration %+v %v", z, local, m, err)
		}
		for _, minutes := range []int{1, 60, 540, MinutesPerDay, MinutesPerDay * 7} {
			p, err := c.Plan(at.Add(time.Duration(minutes)*time.Minute), MaxLogicalMinute)
			if err != nil || p.Minutes != minutes {
				t.Fatalf("zone %v: %+v %v", z, p, err)
			}
			m2, _ := p.After.LogicalMinute()
			local2, _ := p.After.AppliedLocalTime()
			if m2%MinutesPerDay != local2.Hour()*60+local2.Minute() {
				t.Fatal("timezone drift")
			}
		}
	}
}

func TestRejectCorruptCursorAndOverflow(t *testing.T) {
	at := instant(t, "2026-12-27T06:00:14+07:00")
	c, m := cursorAt(t, 5000, at, Vietnam)
	for i, bad := range []Cursor{
		{}, {AnchorUnix: -60, AnchorMinute: c.AnchorMinute, AppliedUnix: c.AppliedUnix, Zone: Vietnam},
		{AnchorUnix: c.AnchorUnix + 1, AnchorMinute: c.AnchorMinute, AppliedUnix: c.AppliedUnix, Zone: Vietnam},
		{AnchorUnix: c.AnchorUnix, AnchorMinute: c.AnchorMinute + 1, AppliedUnix: c.AppliedUnix, Zone: Vietnam},
		{AnchorUnix: c.AnchorUnix, AnchorMinute: c.AnchorMinute, AppliedUnix: c.AnchorUnix - 1, Zone: Vietnam},
		{AnchorUnix: c.AnchorUnix, AnchorMinute: c.AnchorMinute, AppliedUnix: maxUnixSecond + 1, Zone: Vietnam},
		{AnchorUnix: c.AnchorUnix, AnchorMinute: c.AnchorMinute, AppliedUnix: c.AppliedUnix, Zone: FarmZone{"Asia/Ho_Chi_Minh", 0}},
		{AnchorUnix: c.AnchorUnix, AnchorMinute: c.AnchorMinute, AppliedUnix: c.AppliedUnix, Zone: FarmZone{"other", 841}},
	} {
		if err := bad.Validate(); !errors.Is(err, ErrInvalidClock) {
			t.Fatalf("bad cursor %d accepted: %v", i, err)
		}
		if p, err := bad.Plan(at, 1); err == nil || p.After != bad {
			t.Fatalf("bad cursor %d mutated", i)
		}
	}
	if err := c.ValidateStateMinute(m.NewMinute + 1); !errors.Is(err, ErrInvalidClock) {
		t.Fatal("mismatched state and cursor accepted")
	}
	for _, budget := range []int{0, -1} {
		if p, err := c.Plan(at, budget); !errors.Is(err, ErrInvalidClock) || p.After != c {
			t.Fatal("invalid budget")
		}
	}
	// Pick a logical minute within the last full UTC day and request enough
	// time to cross the portable 32-bit bound. Reject, never wrap/clamp.
	near := (MaxLogicalMinute/MinutesPerDay-1)*MinutesPerDay + DawnMinute
	top, _ := cursorAt(t, near, at, Vietnam)
	if p, err := top.Plan(at.Add(72*time.Hour), 60); !errors.Is(err, ErrInvalidClock) || p.After != top || p.Minutes != 0 {
		t.Fatalf("overflow wasn't rejected: %+v %v", p, err)
	}
}

// A toy transactional oracle proves the pure API supplies enough information
// for a storage adapter to reject stale plans. Actual IndexedDB/native CAS
// and V10 backup are integration-lane tests, not claims made here.
func TestCrashAndStalePlanOracle(t *testing.T) {
	at := instant(t, "2026-12-27T05:59:59+07:00")
	c, m := cursorAt(t, 5000, at, Vietnam)
	type snapshot struct {
		cursor                 Cursor
		minute, paid, revision int
	}
	primary := snapshot{c, m.NewMinute, 0, 1}
	now := at.Add(24 * time.Hour)
	planA, _ := primary.cursor.Plan(now, 1)
	planB, _ := primary.cursor.Plan(now, 1)
	commit := func(observed snapshot, plan Chunk, crash bool) bool {
		if observed.revision != primary.revision || plan.Before != primary.cursor {
			return false
		}
		next := observed
		next.minute += plan.Minutes
		next.paid += CareDay(next.minute) - CareDay(observed.minute)
		next.cursor = plan.After
		next.revision++
		if err := next.cursor.ValidateStateMinute(next.minute); err != nil {
			t.Fatal(err)
		}
		if crash {
			return false // staged candidate discarded; no cursor/state persisted.
		}
		primary = next
		return true
	}
	old := primary
	if commit(old, planA, true) || primary != old {
		t.Fatal("crash after candidate computation persisted partial state")
	}
	if !commit(old, planA, false) || primary.paid != 1 {
		t.Fatal("dawn wasn't paid exactly once")
	}
	if commit(old, planB, false) || primary.paid != 1 {
		t.Fatal("stale tab replayed dawn")
	}
	p, _ := primary.cursor.Plan(now, 60*24)
	if !commit(primary, p, false) || primary.paid != 1 {
		t.Fatalf("reconcile paid twice: %+v", primary)
	}
}

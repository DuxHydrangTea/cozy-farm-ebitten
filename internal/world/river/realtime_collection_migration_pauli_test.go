package river

import (
	"bytes"
	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/realtime"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func collectionRTReap(t *testing.T, s *State, c Crop) {
	t.Helper()
	p := At(59, 94)
	s.Fields[p.ID()] = Plot{Planted: true, Crop: c, Growth: 1, Moist: 100}
	if n := s.Use(Reap, p, At(0, 1), 0); n != 1 {
		t.Fatal("actual reap", c, n)
	}
}
func collectionRTFixture(t *testing.T) *State {
	t.Helper()
	s := New()
	s.Advance(10439 - s.Minutes)
	if s.Minutes != 10439 || careDay(s.Minutes) != 6 {
		t.Fatal("clock fixture")
	}
	s.Coins = 1000
	hiveDo(t, s, HiveActionRequest{Action: HiveBuy, Quantity: 1})
	// Seven actual harvests at legacy day 8 before 06:00 cross crops:25.
	for _, c := range []Crop{CropWheat, CropTomato, CropCarrot, CropEggplant, CropCorn, CropPumpkin, CropApple} {
		collectionRTReap(t, s, c)
	}
	if s.Version != 9 || s.Collection.Discoveries["crop.apple"].FirstDay != 8 || s.Collection.LastMinute != 10439 || s.Collection.Cursor != 7 || s.Collection.Milestones["crops:25"].EarnedDay != 8 {
		t.Fatal("fixture journal", s.Collection)
	}
	if ok, e := s.ClaimCollectionMilestone("crops:25", true, false, func(v *State) error { return v.Validate() }); !ok || e != nil {
		t.Fatal("actual claim", ok, e)
	}
	return s
}
func TestPauliRealtimeCollectionCrossMidnightHistoricalDay(t *testing.T) {
	old := collectionRTFixture(t)
	raw := rtBytes(t, old)
	for _, tc := range []struct {
		name   string
		now    time.Time
		anchor int
	}{
		{"06-00-01", rtUTC(23, 0, 1), 8},
		{"08-59-59", rtUTC(1, 59, 59), 8},
		{"16-59-59", rtUTC(9, 59, 59), 8},
		{"20-30-00", rtUTC(13, 30, 0), 8},
		{"23-59-59", rtUTC(16, 59, 59), 8},
		{"00-00-01", rtUTC(17, 0, 1), 0},
		{"05-59-59", rtUTC(22, 59, 59), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, e := old.StageRealtimeMigration(tc.now, realtime.Vietnam, DefaultRealtimeProductionRules())
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(raw, rtBytes(t, old)) || n.Version != 10 || n.Collection.HistoricalDisplayDay != tc.anchor || n.Collection.LastMinute > n.Minutes || careDay(n.Minutes) != 6 || n.Coins != old.Coins || n.Collection.Cursor != old.Collection.Cursor || !reflect.DeepEqual(n.Collection.Discoveries, old.Collection.Discoveries) || !reflect.DeepEqual(n.Collection.Milestones, old.Collection.Milestones) {
				t.Fatal("migration changed durable acquisition history", n.Collection)
			}
			// Re-open raw V10 snapshot and check exact retained chronology.
			b := rtBytes(t, n)
			var loaded State
			if e = json.Unmarshal(b, &loaded); e != nil {
				t.Fatal(e)
			}
			if e = loaded.ValidateLoaded(); e != nil {
				t.Fatal("reload", e)
			}
			if !reflect.DeepEqual(loaded.Collection, n.Collection) {
				t.Fatal("reload changed journal")
			}
			// A new discovery before actual midnight receives monotone label, but
			// preserves authoritative event minute and doesn't replay claimed milestone.
			collectionRTReap(t, &loaded, CropWhiteCarrot)
			if got := loaded.Collection.Discoveries["crop.white-carrot"]; got.FirstDay != 8 || got.Quantity != 1 || loaded.Collection.Cursor != 8 || loaded.Collection.LastMinute != loaded.Minutes || !reflect.DeepEqual(loaded.Collection.Milestones, old.Collection.Milestones) {
				t.Fatal("new chronological event", loaded.Collection)
			}
			if ok, e := loaded.ClaimCollectionMilestone("crops:25", true, false, func(*State) error { t.Fatal("duplicate claim writer"); return nil }); ok || !errors.Is(e, collection.ErrClaimed) {
				t.Fatal(ok, e)
			}
			// Move to the actual next 06:00 and ensure no synthetic discovery or
			// reward appears. Then a new event retires the anchor at true display day.
			until := Day + 360 - loaded.Minutes%Day
			if loaded.Minutes%Day < 360 {
				until = 360 - loaded.Minutes%Day
			}
			dawn := tc.now.Add(time.Duration(until) * time.Minute)
			out := rtStep(t, &loaded, dawn, 2*Day)
			if out.Collection.Cursor != 8 || !reflect.DeepEqual(out.Collection.Milestones, old.Collection.Milestones) {
				t.Fatal("dawn replay", out.Collection)
			}
			collectionRTReap(t, out, CropCabbage)
			if out.Collection.HistoricalDisplayDay != 0 || out.Collection.Discoveries["crop.cabbage"].FirstDay != out.Minutes/Day+1 || out.Collection.Cursor != 9 || !reflect.DeepEqual(out.Collection.Milestones, old.Collection.Milestones) {
				t.Fatal("dawn chronology", out.Collection)
			}
		})
	}
}
func TestPauliRealtimeCollectionAnchorFailsClosed(t *testing.T) {
	old := collectionRTFixture(t)
	old.Collection.HistoricalDisplayDay = 9
	if e := old.Validate(); e == nil {
		t.Fatal("legacy accepted V10 anchor")
	}
	old.Collection.HistoricalDisplayDay = 0
	v, e := old.StageRealtimeMigration(rtUTC(1, 59, 59), realtime.Vietnam, DefaultRealtimeProductionRules())
	if e != nil {
		t.Fatal(e)
	}
	if v.Collection.HistoricalDisplayDay != 8 {
		t.Fatal(v.Collection)
	}
	for _, bad := range []int{-1, 7, 9, 10000} {
		o := v.Collection.HistoricalDisplayDay
		v.Collection.HistoricalDisplayDay = bad
		if e := v.Validate(); e == nil {
			t.Fatalf("invalid V10 anchor %d accepted", bad)
		}
		v.Collection.HistoricalDisplayDay = o
	}
	// No anchor must fail for real ahead-of-calendar history.
	v.Collection.HistoricalDisplayDay = 0
	if e := v.Validate(); e == nil {
		t.Fatal("future historical day admitted without anchor")
	}
}

package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestPicnicButterflyIsNotAnObservationOrTransaction(t *testing.T) {
	s := lifeTown(t)
	s.Minutes = 720
	s.Player = At(16, 91).Center()
	if !s.Fits(s.Player) || s.NearbyVenue() == "picnic-butterfly" {
		t.Fatal("cosmetic blocked or became service")
	}
	written := false
	writer := func(*State) error { written = true; return nil }
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, minute := range []int{419, 420, 720, 1079, 1080} {
		s.Minutes = minute
		for _, o := range s.CollectionObservations(true) {
			if o.ID == "picnic-butterfly" {
				t.Fatal("cosmetic registered in journal", o)
			}
		}
		if ok, err := s.ObserveCollection("picnic-butterfly", true, true, writer); ok || !errors.Is(err, ErrCollectionUnavailable) {
			t.Fatal("cosmetic observable", ok, err)
		}
	}
	s.Minutes = 720
	after, err := json.Marshal(s)
	if err != nil || written || !bytes.Equal(before, after) {
		t.Fatal("cosmetic query or rejection changed state", err)
	}
	// Current baseline includes 28 crops, 2 animals, 9 processed, 3 fish,
	// and 4 nature entries. Decorative butterflies never expand that catalog.
	for _, ready := range []bool{false, true} {
		n := 0
		for _, grp := range s.CollectionGroups(ready) {
			n += grp.Total
		}
		want := 42
		if ready {
			want = 46
		}
		if n != want {
			t.Fatal("catalog changed", ready, n, want)
		}
	}
	s.Player = At(19, 10).Center()
	for _, minute := range []int{419, 420, 1079, 1080} {
		s.Minutes = minute
		found := false
		for _, o := range s.CollectionObservations(true) {
			if o.ID == "garden-butterfly" {
				found = true
			}
		}
		if found != (minute >= 420 && minute < 1080) {
			t.Fatal("yellow journal window", minute, found)
		}
	}
	s.Minutes = 720
	if ok, err := s.ObserveCollection("garden-butterfly", true, true, writer); !ok || err != nil || !written || s.Collection == nil || s.Collection.Cursor != 1 {
		t.Fatal("yellow positive control", ok, err)
	}
}

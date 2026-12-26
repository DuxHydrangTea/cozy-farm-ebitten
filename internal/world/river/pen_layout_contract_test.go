package river

import (
	"encoding/json"
	"testing"
)

func TestPenPublicContractDistinguishesHerdAndCapacity(t *testing.T) {
	for _, status := range []PenStatus{
		{Mode: PenStandard, Level: 1, Capacity: 4, HerdCount: 4, Reason: PenReady},
		{Mode: PenCustom, Level: 2, Capacity: 5, HerdCount: 8, Reason: PenReady},
		{Mode: PenCustom, Level: 3, Capacity: 0, HerdCount: 12, Reason: PenOpenBoundary},
	} {
		if status.Overcrowded() != (status.HerdCount > status.Capacity) {
			t.Fatalf("incorrect overcrowded status %+v", status)
		}
		if status.PenLayoutValid() != (status.Reason == PenReady) {
			t.Fatalf("incorrect valid status %+v", status)
		}
	}
}

func TestPenMetaDurableFields(t *testing.T) {
	meta := PenMeta{ID: 14, Schema: PenMetaSchema, Mode: PenCustom, Level: 3}
	b, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	var loaded PenMeta
	if err = json.Unmarshal(b, &loaded); err != nil || loaded != meta {
		t.Fatalf("roundtrip %s: %+v %v", b, loaded, err)
	}
}

func TestPenLevelCapacityDurableCeiling(t *testing.T) {
	for _, tc := range []struct {
		mode        PenMode
		level, want int
	}{
		{PenStandard, 1, 4}, {PenStandard, 2, 0}, {PenStandard, 3, 0},
		{PenCustom, 1, 4}, {PenCustom, 2, 8}, {PenCustom, 3, 12},
		{PenCustom, 0, 0}, {PenCustom, 4, 0}, {PenMode(99), 1, 0},
	} {
		if got := PenLevelCapacity(tc.mode, tc.level); got != tc.want {
			t.Fatalf("%+v -> %d", tc, got)
		}
	}
}

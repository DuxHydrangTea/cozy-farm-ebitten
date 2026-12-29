package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// Insert exact raw key/value pairs ahead of the canonical State object. The
// fixture deliberately represents pre-XP V12: no total_xp member.
func xpFixtureField(t *testing.T, f Farm, member string) Farm {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(f.Data, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "total_xp")
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if member == "" {
		f.Data = raw
	} else {
		f.Data = append([]byte("{"+member+","), raw[1:]...)
	}
	return f
}

func TestXP01SnapshotWireShape(t *testing.T) {
	base := xpFixtureField(t, fresh(t), "")
	// Run the shape validator directly too: even a later decoder that
	// silently treats null as zero or collapses duplicate names cannot pass.
	for _, bad := range []string{
		`"total_xp":null`, `"total_xp":-0`, `"total_xp":-1`,
		`"total_xp":"9"`, `"total_xp":true`, `"total_xp":9.0`,
		`"total_xp":9e0`, `"total_xp":9223372036854775808`,
		`"TOTAL_XP":9`, `"total_XP":0`,
		`"total_xp":1,"total_xp":9`,
		`"total_xp":1,"total\u005fxp":9`,
		`"total_xp":1,"TOTAL_XP":9`,
	} {
		t.Run(bad, func(t *testing.T) {
			f := xpFixtureField(t, base, bad)
			if validSnapshotXP(f.Data) {
				t.Fatal("accepted ambiguous/malformed XP field")
			}
			if _, err := Decode(f); !errors.Is(err, ErrSnapshot) {
				t.Fatal("domain accepted invalid XP", err)
			}
		})
	}
	for _, member := range []string{"", `"total_xp":0`, `"total_xp":245`, `"total_xp":1000000000000`} {
		t.Run(member, func(t *testing.T) {
			f := xpFixtureField(t, base, member)
			if !validSnapshotXP(f.Data) {
				t.Fatal("rejected canonical or legacy XP")
			}
			if _, err := Decode(f); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestXP01SnapshotRoundtripAndBound(t *testing.T) {
	base := xpFixtureField(t, fresh(t), "")
	legacy, err := Decode(base)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.TotalXP != 0 {
		t.Fatal("pre-XP V12 awarded retroactively")
	}
	for _, total := range []int64{0, 246, 1000000000000} {
		// Use typed source, not a synthetic award: storage must preserve
		// valid values without changing existing Level or schema/cursor.
		legacy.TotalXP = total
		f, err := encode(context.Background(), legacy)
		if err != nil || f.SchemaVersion != base.SchemaVersion || !f.LastSimulatedAt.Equal(base.LastSimulatedAt) {
			t.Fatal("additive snapshot roundtrip failed", err)
		}
		got, err := Decode(f)
		if err != nil || got.TotalXP != total || got.Level != legacy.Level || got.Coins != legacy.Coins || got.Harvest != legacy.Harvest {
			t.Fatal("XP or preexisting state changed", err)
		}
		before := bytes.Clone(f.Data)
		sync, err := Sync(context.Background(), f, f.LastSimulatedAt)
		if err != nil || sync.Changed || !bytes.Equal(sync.Farm.Data, before) {
			t.Fatal("no-op sync altered durable XP", err)
		}
	}
	for _, bad := range []string{`"total_xp":1000000000001`, `"total_xp":-1`} {
		if _, err := Decode(xpFixtureField(t, base, bad)); !errors.Is(err, ErrSnapshot) {
			t.Fatal("persisted XP exceeded bounds", err)
		}
	}
}

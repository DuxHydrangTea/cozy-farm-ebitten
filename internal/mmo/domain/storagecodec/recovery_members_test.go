package storagecodec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
)

type recoveryCase struct {
	name    string
	replace func([]byte) []byte
}

func replaceOnceForTest(t *testing.T, raw []byte, from, to string) []byte {
	t.Helper()
	if !bytes.Contains(raw, []byte(from)) {
		t.Fatalf("missing witness %q", from)
	}
	return bytes.Replace(raw, []byte(from), []byte(to), 1)
}

// Both alias orders must really reach typed names on the original unmodified
// raw input; marshaling a map to create these witnesses would sort the keys.
func recoveryAliasCases(t *testing.T) []recoveryCase {
	t.Helper()
	rep := func(name, from, to string) recoveryCase {
		return recoveryCase{name, func(raw []byte) []byte { return replaceOnceForTest(t, raw, from, to) }}
	}
	return []recoveryCase{
		rep("Wood-first", `"Wood":12`, `"Wood":12,"wood":13`),
		rep("wood-first", `"Wood":12`, `"wood":13,"Wood":12`),
		rep("wood-only", `"Wood":12`, `"wood":12`),
		rep("nested-LastForageDay-first", `"LastForageDay":-2`, `"LastForageDay":-2,"lastForageDay":-1`),
		rep("nested-lastForageDay-first", `"LastForageDay":-2`, `"lastForageDay":-1,"LastForageDay":-2`),
		rep("nested-only", `"LastForageDay":-2`, `"lastForageDay":-2`),
	}
}

func verifyRecoveryAliases(t *testing.T, h *Hybrid) {
	t.Helper()
	f := starter(t)
	p, err := h.Split(f.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range recoveryAliasCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			mod := tc.replace(f.Data)
			if !strictUniqueJSON(mod) {
				t.Fatal("not exact-key-unique")
			}
			// Legacy domain *can* decode ambiguous key spelling; the migration
			// validator must reject the member explicitly, not due to invalid
			// currency/forage semantics.
			mut := f
			mut.Data = mod
			if _, err := domain.Decode(mut); err != nil {
				t.Fatal("not a valid legacy decoded state", err)
			}
			if err := domain.ValidateV12MemberNames(mod); err == nil {
				t.Fatal("typed member guard accepted")
			}
			if _, err := h.Split(mod); err == nil {
				t.Fatal("Split accepted typed alias")
			}
			// Aux must be guarded when read from SQL as well.
			bad := p
			bad.Aux = tc.replace(p.Aux)
			if _, err := h.Join(bad); err == nil {
				t.Fatal("Join accepted typed alias")
			}
		})
	}
}

func TestRecoveryAliasesAndLossyWorld(t *testing.T) {
	for _, size := range []int{16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			h, err := NewHybrid(size, economyDouble{})
			if err != nil {
				t.Fatal(err)
			}
			verifyRecoveryAliases(t, h)
			f := starter(t)
			for _, tc := range []recoveryCase{
				{"world-object-alias", func(raw []byte) []byte { return replaceOnceForTest(t, raw, `"Kind":0`, `"kind":0,"Kind":0`) }},
				{"world-plot-alias", func(raw []byte) []byte { return replaceOnceForTest(t, raw, `"Moist":80`, `"moist":79,"Moist":80`) }},
				{"world-unknown", func(raw []byte) []byte {
					return replaceOnceForTest(t, raw, `"Moist":80`, `"Moist":80,"futurePlotData":{"n":18446744073709551615}`)
				}},
				{"world-number-token", func(raw []byte) []byte { return replaceOnceForTest(t, raw, `"Moist":80`, `"Moist":80.0`) }},
				{"world-explicit-null", func(raw []byte) []byte { return replaceOnceForTest(t, raw, `"Kind":0`, `"pen":null,"Kind":0`) }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					raw := tc.replace(f.Data)
					mut := f
					mut.Data = raw
					if _, err := domain.Decode(mut); err != nil {
						t.Fatal("not valid legacy state", err)
					}
					if _, err := h.Split(raw); err == nil {
						t.Fatal("lossy world accepted")
					}
				})
			}
			var m map[string]json.RawMessage
			if err := json.Unmarshal(f.Data, &m); err != nil {
				t.Fatal(err)
			}
			var fields map[string]map[string]json.RawMessage
			if err := json.Unmarshal(m["Fields"], &fields); err != nil {
				t.Fatal(err)
			}
			for key, v := range fields {
				fields["0"+key] = v
				delete(fields, key)
				break
			}
			m["Fields"], _ = json.Marshal(fields)
			bad, _ := json.Marshal(m)
			if _, err := h.Split(bad); err == nil {
				t.Fatal("numeric map alias accepted")
			}
			// Reorder every plot/object member (not array entries); unknown
			// nonworld raw data must survive, incl null/zero/large number.
			var world any
			d := json.NewDecoder(bytes.NewReader(f.Data))
			d.UseNumber()
			if err = d.Decode(&world); err != nil {
				t.Fatal(err)
			}
			world.(map[string]any)["extension"] = map[string]any{"X": nil, "x": json.Number("0"), "huge": json.Number("18446744073709551615")}
			raw, _ := json.Marshal(world)
			p, err := h.Split(raw)
			if err != nil {
				t.Fatal("reordered valid state rejected", err)
			}
			joined, err := h.Join(p)
			if err != nil {
				t.Fatal(err)
			}
			var a, b any
			da := json.NewDecoder(bytes.NewReader(raw))
			da.UseNumber()
			db := json.NewDecoder(bytes.NewReader(joined))
			db.UseNumber()
			if da.Decode(&a) != nil || db.Decode(&b) != nil {
				t.Fatal("bad raw")
			}
			// Use json.Marshal of decoded maps to compare exact raw members.
			aa, _ := json.Marshal(a)
			bb, _ := json.Marshal(b)
			if !bytes.Equal(aa, bb) {
				t.Fatal("raw member map changed")
			}
			before, after := f, f
			before.Data = raw
			after.Data = joined
			if !bytes.Equal(canonical(t, load(t, before)), canonical(t, load(t, after))) {
				t.Fatal("typed state changed")
			}
		})
	}
}

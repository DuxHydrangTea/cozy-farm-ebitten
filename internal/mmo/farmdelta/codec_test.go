package farmdelta

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestDeltaActualSnapshotCanonical(t *testing.T) {
	now := time.Date(2026, 12, 30, 1, 0, 11, 0, time.UTC)
	f, e := domain.NewFarm(context.Background(), now)
	if e != nil {
		t.Fatal(e)
	}
	data := f.Data
	if _, _, e = Canonical(data); e != nil {
		t.Fatalf("starter failed schema: %v", e)
	}
	if path := os.Getenv("COZY_MMO_V31_PROJECTED_FIXTURE"); path != "" {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		var obj map[string]json.RawMessage
		if e = json.Unmarshal(raw, &obj); e != nil {
			t.Fatal(e)
		}
		// This optional fixture is projected by the trusted server-side fixture
		// test before entering the codec. Never accept a raw fishing seed.
		if _, _, e = Canonical(raw); e != nil {
			t.Fatal("projected dense failed schema", e)
		}
	}
	s, e := domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	// Change legitimate serialized fields and arrays, preserving valid values.
	p := r.At(59, 94)
	pl := s.Fields[p.ID()]
	pl.Moist = 45.25
	s.Fields[p.ID()] = pl
	s.Coins += 100
	s.TotalXP += 5
	after, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	patch, bh, rh, e := Diff(data, after)
	if e != nil {
		t.Fatal(e)
	}
	got, e := Apply(data, patch, bh, rh)
	if e != nil {
		t.Fatal(e)
	}
	want, _, e := Canonical(after)
	if e != nil || !bytes.Equal(want, got) {
		t.Fatal("not lossless", e)
	}
	if len(patch) >= len(data) {
		t.Fatal("starter patch not smaller")
	}
}
func TestDeltaStructuralAndMalicious(t *testing.T) {
	// Valid typed shape, not a complete farm; this isolates structural codec.
	a := []byte(`{"Version":12,"NextPenId":3,"nextPenId":18446744073709551615}`)
	if _, _, e := Canonical(a); e == nil {
		t.Fatal("case alias accepted")
	}
	a = []byte(`{"Version":12,"nextPenId":18446744073709551615,"Coins":1,"Fields":{"1":{"Moist":1.0,"Growth":0,"Planted":false}},"Objects":[]}`)
	b := []byte(`{"Version":12,"nextPenId":18446744073709551615,"Coins":0,"Fields":{"1":{"Moist":1,"Growth":0,"Planted":false}},"Objects":[{"Kind":1,"Foot":{"Row":5,"Col":4}}]}`)
	patch, bh, rh, e := Diff(a, b)
	if e != nil {
		t.Fatal(e)
	}
	got, e := Apply(a, patch, bh, rh)
	if e != nil {
		t.Fatal(e)
	}
	want, _, e := Canonical(b)
	if e != nil || !bytes.Equal(want, got) {
		t.Fatal("exact numeric/array mismatch")
	}
	for _, bad := range [][]byte{
		[]byte(`{"ops":[{"op":"set","path":["coins"],"value":0}]}`),
		[]byte(`{"ops":[{"op":"set","path":["Coins"],"value":1},{"op":"set","path":["Coins"],"value":0}]}`),
		[]byte(`{"ops":[{"op":"set","path":["Fields"],"value":{}},{"op":"set","path":["Fields","1"],"value":{}}]}`),
		[]byte(`{"ops":[{"op":"splice","path":["Objects"],"start":0,"delete_count":0,"old_length":1,"items":[]}]}`),
		[]byte(`{"ops":[{"op":"set","path":["Fishing"],"value":{"seed":18446744073709551615}}]}`),
	} {
		if _, e = Apply(a, bad, bh, rh); e == nil {
			t.Fatal("accepted bad patch", string(bad))
		}
	}
	if _, e = Apply(a, patch, rh, rh); e == nil {
		t.Fatal("accepted wrong base")
	}
	if _, e = Apply(a, patch, bh, bh); e == nil {
		t.Fatal("accepted wrong result")
	}
}

// Generate exact typed shapes for every exported serialized V12 root/nested
// field; this is a codec property test, not a claim those arbitrary values
// are playable farms. Real domain/PG witnesses validate actual commands.
func schemaExample(t reflect.Type, variant, depth int) any {
	if depth > 24 {
		return nil
	}
	if t.Kind() == reflect.Pointer {
		if (variant+depth)%5 == 0 {
			return nil
		}
		return schemaExample(t.Elem(), variant, depth+1)
	}
	switch t.Kind() {
	case reflect.Struct:
		out := map[string]any{}
		for name, ft := range schemaFields(t) {
			if (variant+len(name)+depth)%7 == 0 {
				continue
			}
			out[name] = schemaExample(ft, variant+len(name), depth+1)
		}
		return out
	case reflect.Map:
		if (variant+depth)%4 == 0 {
			return nil
		}
		out := map[string]any{}
		var key string
		switch t.Key().Kind() {
		case reflect.String:
			key = `escaped \ key <&`
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			key = strconv.Itoa(variant % 17)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			key = strconv.Itoa(variant % 17)
		default:
			return nil
		}
		out[key] = schemaExample(t.Elem(), variant+1, depth+1)
		return out
	case reflect.Array, reflect.Slice:
		n := 2 + variant%3
		if t.Kind() == reflect.Array {
			n = t.Len()
		} else if (variant+depth)%5 == 0 {
			return nil
		}
		out := make([]any, n)
		for i := range out {
			out[i] = schemaExample(t.Elem(), variant+i, depth+1)
		}
		return out
	case reflect.String:
		return `Đậu <& \ " ` + strconv.Itoa(variant) + string(rune(0x2028))
	case reflect.Bool:
		return variant%2 == 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return json.Number(strconv.Itoa(variant%53 - 20))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if t.Bits() == 64 {
			return json.Number("18446744073709551615")
		}
		return json.Number(strconv.Itoa(variant % 53))
	case reflect.Float32, reflect.Float64:
		return json.Number(strconv.Itoa(variant%53) + ".2500")
	default:
		return nil
	}
}
func TestDeltaSchemaCoverageProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(20261230))
	fields := schemaFields(reflect.TypeOf(r.State{}))
	for _, name := range []string{"Fields", "Objects", "farmEconomy", "hives", "warehouse", "silo", "forestry", "realtime", "fishing", "collectionJournal", "total_xp", "resourceNodes", "woodDrops", "Interior", "Version"} {
		// State.Interior is serialized as lower-case interior.
		if name == "Interior" {
			name = "interior"
		}
		if _, ok := fields[name]; !ok {
			t.Fatal("schema missing known root", name)
		}
	}
	for i := 0; i < 100; i++ {
		makeImage := func(variant int) []byte {
			root := map[string]any{}
			for k, ft := range fields {
				if i%2 == 0 || (variant+len(k))%5 != 0 {
					root[k] = schemaExample(ft, variant+len(k), 0)
				}
			}
			root["Version"] = 12
			if f, ok := root["fishing"].(map[string]any); ok {
				f["seed"] = 1
			} else {
				delete(root, "fishing")
			}
			raw, e := json.Marshal(root)
			if e != nil {
				t.Fatal(e)
			}
			return raw
		}
		before, after := makeImage(rng.Intn(1000)), makeImage(rng.Intn(1000))
		for _, raw := range [][]byte{before, after} {
			d := json.NewDecoder(bytes.NewReader(raw))
			d.UseNumber()
			var oracle any
			if e := d.Decode(&oracle); e != nil {
				t.Fatal(e)
			}
			want, _ := json.Marshal(oracle)
			got, _, e := Canonical(raw)
			if e != nil || !bytes.Equal(got, want) {
				t.Fatalf("canonical Go JSON mismatch case %d: %v", i, e)
			}
		}
		patch, bh, rh, e := Diff(before, after)
		if e != nil {
			t.Fatalf("small schema case %d unexpectedly fallback: %v", i, e)
		}
		got, e := Apply(before, patch, bh, rh)
		want, _, we := Canonical(after)
		if e != nil || we != nil || !bytes.Equal(got, want) {
			t.Fatalf("schema roundtrip %d: %v / %v", i, e, we)
		}
	}
}
func TestDeltaBudgetAndDuplicates(t *testing.T) {
	before := []byte(`{"Version":12,"Fields":{}}`)
	var b strings.Builder
	b.WriteString(`{"Version":12,"Fields":{`)
	for i := 0; i < 6000; i++ {
		if i != 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(strconv.Itoa(i)))
		b.WriteString(`:{"Moist":0,"Growth":1,"Planted":true,"crop":0}`)
	}
	b.WriteString("}}")
	if _, _, _, e := Diff(before, []byte(b.String())); e == nil {
		t.Fatal("oversize patch must fallback")
	}
	for _, raw := range []string{
		`{"Version":12,"Fields":{"1":{"Moist":1,"\u004doist":2}}}`,
		`{"Version":12,"Fields":{"01":{"Moist":1}}}`,
		`{"Version":12,"Fields":{"-0":{"Moist":1}}}`,
		`{"Version":12,"fishing":{"version":1,"seed":18446744073709551615,"progress":{}}}`,
		`{"Version":12,"fishing":{"version":1,"seed":1,"progress":{"\uD800":1}}}`,
		`{"Version":12,"\uD800":1}`,
		`{"Version":12,"\uDC00":1}`,
		`{"Version":12,"Fields":{"1":{"moist":1}}}`,
	} {
		if _, _, e := Canonical([]byte(raw)); e == nil {
			t.Fatal("accepted ambiguous/private view", raw)
		}
	}
}

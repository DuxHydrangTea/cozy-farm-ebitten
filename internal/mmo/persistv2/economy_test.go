package persistv2_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	p "cozyfarm.local/golang/internal/mmo/persistv2"
)

const economyRich = `{
 "Version":12,"Coins":2147483647,"Minutes":9007199254740993,
 "farmEconomy":{"Version":1,"Bag":{"82":4,"0":0,"64":210,"27":3,"32":0},"Shipping":{"59":3,"32":100,"64":0},"transactionSeq":18446744073709551615,"latestReceipt":{"Coins":12},"residentOrders":{"events":[2,1,0]},"affinity":{"scores":{"Nam":12}},"kitchen":{"jobs":[{"id":9007199254740993}]}},
 "warehouse":{"nextWarehouseId":18446744073709551614,"goods":{"82":11,"0":1},"futureField":null},
 "Fields":{"12":{"Crop":1,"growth":0.125}},"Objects":[{"ID":9007199254740992,"Stored":5},{"ID":9007199254740993,"Stored":9}],
 "buildStock":{"2":8},"treeStock":{"1":3},"collection":{"observations":[1,2]},"silo":{"feed":300},"Wood":7,"future":{"Coins":4,"Bag":{"0":1}}}`

func requireProjection(t *testing.T, raw string) p.Projection {
	t.Helper()
	got, err := (p.EconomyCodec{}).Split([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func roundTrip(t *testing.T, raw []byte) p.Projection {
	t.Helper()
	c := p.EconomyCodec{}
	before := bytes.Clone(raw)
	a, err := c.Split(raw)
	if err != nil {
		t.Fatal("Split:", err)
	}
	if !bytes.Equal(raw, before) {
		t.Fatal("Split modified input")
	}
	auxBefore := bytes.Clone(a.Aux)
	joined, err := c.Join(a)
	if err != nil {
		t.Fatal("Join:", err)
	}
	if !p.EqualJSON(raw, joined) {
		t.Fatalf("semantic drift: input=%s\njoined=%s", raw, joined)
	}
	if !bytes.Equal(a.Aux, auxBefore) {
		t.Fatal("Join modified projection")
	}
	b, err := c.Split(joined)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("non-deterministic split: %v", err)
	}
	rejoined, err := c.Join(b)
	if err != nil || !bytes.Equal(joined, rejoined) {
		t.Fatalf("non-deterministic join: %v", err)
	}
	// Caller owns all buffers: mutation of the original JSON after Split
	// must not modify removed fields or retained Aux.
	for i := range raw {
		raw[i] = ' '
	}
	b2, err := c.Join(a)
	if err != nil || !bytes.Equal(b2, joined) {
		t.Fatal("projection aliases source")
	}
	copy(raw, before)
	return a
}

func TestEconomyCodecRichRoundTrip(t *testing.T) {
	a := roundTrip(t, []byte(economyRich))
	want := []p.Container{
		{Kind: p.Bag, Presence: p.Object, Items: []p.Item{{ID: 27, Quantity: 3}, {ID: 64, Quantity: 210}, {ID: 82, Quantity: 4}}, ZeroIDs: []int{0, 32}},
		{Kind: p.Shipping, Presence: p.Object, Items: []p.Item{{ID: 32, Quantity: 100}, {ID: 59, Quantity: 3}}, ZeroIDs: []int{64}},
		{Kind: p.Warehouse, Presence: p.Object, Items: []p.Item{{ID: 0, Quantity: 1}, {ID: 82, Quantity: 11}}},
	}
	if a.Wallet != math.MaxInt32 || !reflect.DeepEqual(a.Containers, want) {
		t.Fatalf("wrong economy ownership: %+v", a.Containers)
	}
	var aux, farm, wh map[string]json.RawMessage
	if json.Unmarshal(a.Aux, &aux) != nil || json.Unmarshal(aux["farmEconomy"], &farm) != nil || json.Unmarshal(aux["warehouse"], &wh) != nil {
		t.Fatal("malformed Aux")
	}
	for _, x := range []struct {
		m map[string]json.RawMessage
		k string
	}{
		{aux, "Coins"}, {farm, "Bag"}, {farm, "Shipping"}, {wh, "goods"},
	} {
		if _, ok := x.m[x.k]; ok {
			t.Fatal("duplicated economy field", x.k)
		}
	}
	for _, expected := range []string{
		`"transactionSeq":18446744073709551615`, `"nextWarehouseId":18446744073709551614`,
		`"ID":9007199254740992`, `"ID":9007199254740993`, `"latestReceipt":{"Coins":12}`,
		`"future":{"Coins":4,"Bag":{"0":1}}`,
	} {
		if !strings.Contains(string(a.Aux), expected) {
			t.Error("lost non-owned state", expected)
		}
	}
}

func TestEconomyCodecWarehousePresence(t *testing.T) {
	for _, tc := range []struct {
		name, suffix string
		presence     p.Presence
	}{
		{"absent-parent", "", p.Missing},
		{"null-parent", `,"warehouse":null`, p.Missing},
		{"empty-parent", `,"warehouse":{}`, p.Missing},
		{"missing-goods", `,"warehouse":{"nextWarehouseId":99}`, p.Missing},
		{"null-goods", `,"warehouse":{"goods":null,"nextWarehouseId":99}`, p.Null},
		{"empty-goods", `,"warehouse":{"goods":{},"nextWarehouseId":99}`, p.Object},
		{"positive-goods", `,"warehouse":{"goods":{"82":3},"nextWarehouseId":99}`, p.Object},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := roundTrip(t, []byte(`{"Version":12,"Coins":0,"farmEconomy":{"Bag":{"0":0},"Shipping":{}}`+tc.suffix+`}`))
			if a.Containers[2].Presence != tc.presence || !reflect.DeepEqual(a.Containers[0].ZeroIDs, []int{0}) {
				t.Fatal("lost presence or explicit zero")
			}
		})
	}
}

func TestEconomyCodecRejectSplit(t *testing.T) {
	base := `{"Version":12,"Coins":7,"farmEconomy":{"Bag":{"0":1},"Shipping":{}}}`
	cases := map[string]string{
		"invalid-json": `{`, "trailing-value": base + ` {}`, "array": `[]`,
		"wrong-version":     strings.Replace(base, `"Version":12`, `"Version":11`, 1),
		"duplicate-version": strings.Replace(base, `"Version":12`, `"Version":12,"Version":12`, 1),
		"aliased-version":   strings.Replace(base, `"Version":12`, `"version":12`, 1),
		"duplicate-coins":   strings.Replace(base, `"Coins":7`, `"Coins":7,"Coins":8`, 1),
		"aliased-coins":     strings.Replace(base, `"Coins":7`, `"Coins":7,"coins":8`, 1),
		"missing-coins":     strings.Replace(base, `"Coins":7,`, "", 1),
		"negative-coins":    strings.Replace(base, `"Coins":7`, `"Coins":-1`, 1),
		"overflow-coins":    strings.Replace(base, `"Coins":7`, `"Coins":2147483648`, 1),
		"noninteger-coins":  strings.Replace(base, `"Coins":7`, `"Coins":7.0`, 1),
		"null-economy":      `{"Version":12,"Coins":7,"farmEconomy":null}`,
		"aliased-economy":   strings.Replace(base, `"farmEconomy"`, `"FarmEconomy"`, 1),
		"missing-bag":       `{"Version":12,"Coins":7,"farmEconomy":{"Shipping":{}}}`,
		"null-bag":          strings.Replace(base, `{"0":1}`, `null`, 1),
		"array-bag":         strings.Replace(base, `{"0":1}`, `[]`, 1),
		"alias-bag":         strings.Replace(base, `"Bag"`, `"bag"`, 1),
		"duplicate-bag":     strings.Replace(base, `"Bag":{"0":1}`, `"Bag":{"0":1},"Bag":{}`, 1),
		"missing-shipping":  `{"Version":12,"Coins":7,"farmEconomy":{"Bag":{}}}`,
		"null-shipping":     strings.Replace(base, `"Shipping":{}`, `"Shipping":null`, 1),
		"alias-shipping":    strings.Replace(base, `"Shipping"`, `"shipping"`, 1),
		"duplicate-item":    strings.Replace(base, `{"0":1}`, `{"0":1,"0":2}`, 1),
		"alias-warehouse":   strings.TrimSuffix(base, "}") + `,"Warehouse":{}}`,
		"alias-goods":       strings.TrimSuffix(base, "}") + `,"warehouse":{"Goods":{}}}`,
		"zero-warehouse":    strings.TrimSuffix(base, "}") + `,"warehouse":{"goods":{"82":0}}}`,
		"array-warehouse":   strings.TrimSuffix(base, "}") + `,"warehouse":[]}`,
	}
	for _, k := range []string{"-1", "28", "31", "60", "63", "83", "01", "+1", "1.0", "1e0", "9223372036854775808", "bogus"} {
		cases["invalid-id-"+k] = strings.Replace(base, `"0":1`, `"`+k+`":1`, 1)
	}
	for _, q := range []string{"-1", "2147483648", "18446744073709551616", "1.0", "1e0", "null", "true", `"1"`, "{}"} {
		cases["invalid-qty-"+q] = strings.Replace(base, `"0":1`, `"0":`+q, 1)
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := (p.EconomyCodec{}).Split([]byte(raw)); !errors.Is(err, p.ErrProjection) {
				t.Fatalf("expected ErrProjection, got %v", err)
			}
		})
	}
}

func TestEconomyCodecRejectCorruptProjection(t *testing.T) {
	cases := map[string]func(*p.Projection){
		"codec":                     func(a *p.Projection) { a.CodecVersion++ },
		"negative-wallet":           func(a *p.Projection) { a.Wallet = -1 },
		"wallet-overflow":           func(a *p.Projection) { a.Wallet = math.MaxInt32 + 1 },
		"spatial-metadata":          func(a *p.Projection) { a.MapID = "map" },
		"spatial-chunk":             func(a *p.Projection) { a.Chunks = []p.Chunk{{X: 1, Y: 2, Data: []byte("x")}} },
		"spatial-entity":            func(a *p.Projection) { a.Entities = []p.Entity{{Kind: "object", ID: "1"}} },
		"missing-container":         func(a *p.Projection) { a.Containers = a.Containers[:2] },
		"wrong-container-order":     func(a *p.Projection) { a.Containers[0], a.Containers[1] = a.Containers[1], a.Containers[0] },
		"duplicate-container":       func(a *p.Projection) { a.Containers[1] = a.Containers[0] },
		"missing-bag":               func(a *p.Projection) { a.Containers[0].Presence = p.Missing },
		"invalid-presence":          func(a *p.Projection) { a.Containers[2].Presence = p.Presence(255) },
		"null-warehouse-with-items": func(a *p.Projection) { a.Containers[2].Presence = p.Null },
		"warehouse-zero":            func(a *p.Projection) { a.Containers[2].ZeroIDs = []int{32} },
		"invalid-positive-id":       func(a *p.Projection) { a.Containers[0].Items[0].ID = 28 },
		"zero-positive-item":        func(a *p.Projection) { a.Containers[0].Items[0].Quantity = 0 },
		"negative-positive-item":    func(a *p.Projection) { a.Containers[0].Items[0].Quantity = -1 },
		"overflow-positive-item":    func(a *p.Projection) { a.Containers[0].Items[0].Quantity = math.MaxInt32 + 1 },
		"unsorted-items": func(a *p.Projection) {
			a.Containers[0].Items[0], a.Containers[0].Items[1] = a.Containers[0].Items[1], a.Containers[0].Items[0]
		},
		"duplicate-items":           func(a *p.Projection) { a.Containers[0].Items[1] = a.Containers[0].Items[0] },
		"duplicate-zero":            func(a *p.Projection) { a.Containers[0].ZeroIDs = []int{0, 0} },
		"unsorted-zero":             func(a *p.Projection) { a.Containers[0].ZeroIDs = []int{32, 0} },
		"overlap-zero":              func(a *p.Projection) { a.Containers[0].ZeroIDs = []int{27} },
		"invalid-zero":              func(a *p.Projection) { a.Containers[0].ZeroIDs = []int{83} },
		"aux-null":                  func(a *p.Projection) { a.Aux = []byte("null") },
		"aux-duplicate":             func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"Version":12,"farmEconomy":{},"warehouse":{}}`) },
		"aux-wrong-version":         func(a *p.Projection) { a.Aux = []byte(`{"Version":11,"farmEconomy":{},"warehouse":{}}`) },
		"aux-duplicate-wallet":      func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"Coins":0,"farmEconomy":{},"warehouse":{}}`) },
		"aux-aliased-wallet":        func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"coins":0,"farmEconomy":{},"warehouse":{}}`) },
		"aux-duplicate-bag":         func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"farmEconomy":{"Bag":{}},"warehouse":{}}`) },
		"aux-aliased-shipping":      func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"farmEconomy":{"shipping":{}},"warehouse":{}}`) },
		"aux-duplicate-goods":       func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"farmEconomy":{},"warehouse":{"goods":{}}}`) },
		"aux-no-warehouse-parent":   func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"farmEconomy":{}}`) },
		"aux-null-warehouse-parent": func(a *p.Projection) { a.Aux = []byte(`{"Version":12,"farmEconomy":{},"warehouse":null}`) },
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			a := requireProjection(t, economyRich)
			corrupt(&a)
			if _, err := (p.EconomyCodec{}).Join(a); !errors.Is(err, p.ErrProjection) {
				t.Fatalf("expected ErrProjection, got %v", err)
			}
		})
	}
}

func TestEconomyCodecActualV12Farm(t *testing.T) {
	f, err := domain.NewFarm(context.Background(), time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	original := bytes.Clone(f.Data)
	a := roundTrip(t, f.Data)
	joined, err := (p.EconomyCodec{}).Join(a)
	if err != nil {
		t.Fatal(err)
	}
	f.Data = joined
	if _, err = domain.Decode(f); err != nil {
		t.Fatal("actual V12 roundtrip decode:", err)
	}
	if !p.EqualJSON(original, joined) {
		t.Fatal("actual V12 changed")
	}
}

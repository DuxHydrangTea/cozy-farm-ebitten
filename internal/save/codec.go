package save

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"
)

// Odin arrays with enum indexes are JSON objects keyed by case-sensitive enum names.
func versionItems(v int) int {
	if v == 1 {
		return 18
	}
	if v == 2 {
		return 24
	}
	return len(itemNames)
}
func toWire(s Snapshot, v int) map[string]any {
	inv := map[string]int{}
	stash := map[string]int{}
	for i, k := range itemNames[:versionItems(v)] {
		inv[k] = s.Inv[i]
		stash[k] = s.Stash[i]
	}
	f := map[string]any{"day": s.Day, "level": s.Level, "coins": s.Coins, "slot": s.Slot, "clock": s.Clock, "player": s.Player, "area": s.Area, "inv": inv, "plots": s.Plots, "animals": s.Animals, "quests": map[string]any{"records": s.Quests}}
	if v >= 4 {
		f["order_claim_day"] = s.OrderClaimDay
	}
	if v >= 5 {
		f["stash"] = stash
	}
	if v >= 6 {
		f["market_supply_day"] = s.MarketSupplyDay
	}
	if v == 7 {
		f["field_cells"] = s.FieldCells
	}
	return map[string]any{"version": v, "farm": f}
}

// tokenizer rejects duplicate object keys, excessive nesting, trailing values, and out-of-range numbers.
func tree(data []byte) (any, error) {
	if len(data) == 0 || len(data) > maxBytes || !utf8.Valid(data) {
		return nil, bad("payload size or UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var visit func(int) (any, error)
	visit = func(depth int) (any, error) {
		t, e := d.Token()
		if e != nil {
			return nil, e
		}
		switch n := t.(type) {
		case json.Delim:
			if depth >= 16 {
				return nil, bad("depth")
			}
			if n == '{' {
				m := map[string]any{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return nil, e
					}
					key, ok := k.(string)
					if !ok {
						return nil, bad("key")
					}
					if _, ok = m[key]; ok {
						return nil, bad("duplicate key")
					}
					value, e := visit(depth + 1)
					if e != nil {
						return nil, e
					}
					m[key] = value
				}
				c, e := d.Token()
				if e != nil || c != json.Delim('}') {
					return nil, bad("object")
				}
				return m, nil
			}
			if n == '[' {
				a := []any{}
				for d.More() {
					v, e := visit(depth + 1)
					if e != nil {
						return nil, e
					}
					a = append(a, v)
				}
				c, e := d.Token()
				if e != nil || c != json.Delim(']') {
					return nil, bad("array")
				}
				return a, nil
			}
			return nil, bad("delimiter")
		case json.Number:
			f, e := strconv.ParseFloat(n.String(), 64)
			if e != nil || !real(f, -1e9, 1e9) {
				return nil, bad("number bounds")
			}
			return n, nil
		case bool, string:
			return n, nil
		default:
			return nil, bad("null")
		}
	}
	n, e := visit(0)
	if e != nil {
		return nil, fmt.Errorf("%w: JSON: %v", ErrInvalid, e)
	}
	if _, end := d.Token(); end != io.EOF {
		return nil, bad("trailing JSON")
	}
	return n, nil
}
func sameShape(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			if !sameShape(v, y[k]) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameShape(x[i], y[i]) {
				return false
			}
		}
		return true
	case bool:
		_, ok := b.(bool)
		return ok
	case json.Number:
		_, ok := b.(json.Number)
		return ok
	default:
		return false
	}
}

type wireFarm struct {
	Day, Level, Coins, Slot int
	Clock                   float64
	Player                  [2]float64
	Area                    int
	OrderClaimDay           int `json:"order_claim_day"`
	MarketSupplyDay         int `json:"market_supply_day"`
	Inv, Stash              map[string]int
	Plots                   [36]Plot
	Animals                 [20]Animal
	Quests                  struct{ Records [2][2]Quest }
	FieldCells              [36]int `json:"field_cells"`
}

func decode(data []byte, odinPrecision bool) (Snapshot, error) {
	n, e := tree(data)
	if e != nil {
		return Snapshot{}, e
	}
	m, ok := n.(map[string]any)
	if !ok {
		return Snapshot{}, bad("envelope")
	}
	ver, ok := m["version"].(json.Number)
	if !ok {
		return Snapshot{}, bad("version")
	}
	v64, e := ver.Int64()
	if e != nil || v64 < 1 {
		return Snapshot{}, bad("version")
	}
	if v64 > 7 {
		return Snapshot{}, fmt.Errorf("%w: %d", ErrVersion, v64)
	}
	v := int(v64)
	schema, _ := json.Marshal(toWire(Snapshot{}, v))
	shape, e := tree(schema)
	if e != nil {
		return Snapshot{}, e
	}
	if !sameShape(shape, n) {
		return Snapshot{}, bad("field/key/array mismatch")
	}
	var w struct{ Farm wireFarm }
	if e = json.Unmarshal(data, &w); e != nil {
		return Snapshot{}, bad("field type")
	}
	f := w.Farm
	s := Snapshot{SourceVersion: v, Day: f.Day, Level: f.Level, Coins: f.Coins, Slot: f.Slot, Clock: f.Clock, Player: f.Player, Area: f.Area, OrderClaimDay: f.OrderClaimDay, MarketSupplyDay: f.MarketSupplyDay, Plots: f.Plots, Animals: f.Animals, Quests: f.Quests.Records, FieldCells: f.FieldCells}
	for i, k := range itemNames {
		s.Inv[i] = f.Inv[k]
		s.Stash[i] = f.Stash[k]
	}
	if v == 1 {
		for _, p := range s.Plots {
			if p.Crop > 4 {
				return Snapshot{}, bad("V1 crop")
			}
		}
	}
	for _, b := range s.Quests {
		for _, q := range b {
			if q.Item < 0 || q.Item >= versionItems(v) {
				return Snapshot{}, bad("legacy quest item")
			}
		}
	}
	if odinPrecision {
		f32 := func(x float64) float64 { return float64(float32(x)) }
		s.Clock = f32(s.Clock)
		for i := range s.Player {
			s.Player[i] = f32(s.Player[i])
		}
		for i := range s.Plots {
			s.Plots[i].Growth = f32(s.Plots[i].Growth)
		}
		for i := range s.Animals {
			s.Animals[i].Feed = f32(s.Animals[i].Feed)
			s.Animals[i].Progress = f32(s.Animals[i].Progress)
		}
	}
	if e = s.Validate(); e != nil {
		return Snapshot{}, e
	}
	return s, nil
}
func DecodeOdin(data []byte) (Snapshot, error) { return decode(data, true) }
func versionFor(s Snapshot) int {
	if s.FieldCells != [36]int{} {
		return 7
	}
	return 6
}

const goFormat = "cozy-farm-golang/v1"

func encodeNative(s Snapshot) ([]byte, error) {
	if e := s.Validate(); e != nil {
		return nil, e
	}
	p, e := json.MarshalIndent(map[string]any{"format": goFormat, "snapshot": toWire(s, versionFor(s))}, "", "  ")
	if e == nil && len(p) > maxBytes {
		return nil, bad("save size")
	}
	return p, e
}
func decodeNative(data []byte) (Snapshot, error) {
	n, e := tree(data)
	if e != nil {
		return Snapshot{}, e
	}
	m, ok := n.(map[string]any)
	if !ok || len(m) != 2 || m["format"] != goFormat {
		return Snapshot{}, fmt.Errorf("%w: private Go profile", ErrVersion)
	}
	if _, ok := m["snapshot"].(map[string]any); !ok {
		return Snapshot{}, bad("private Go snapshot")
	}
	s, e := json.Marshal(m["snapshot"])
	if e != nil {
		return Snapshot{}, e
	}
	return decode(s, false)
}

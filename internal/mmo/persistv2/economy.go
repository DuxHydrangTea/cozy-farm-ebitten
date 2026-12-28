package persistv2

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

var ErrProjection = errors.New("invalid V2 persistence projection")

// EconomyCodec is a measured phase-one candidate, not the final spatial
// codec. It removes only Coins, farmEconomy.Bag/Shipping and warehouse.goods.
// Every other field (including parent presence and high-water IDs) stays in
// Aux. The trusted domain validates V12 state before/after this lossless split.
// No application-side registration or cutover is automatic.
type EconomyCodec struct{}

const EconomyCodecVersion = 1
const MaxBytes = 16 << 20

func object(raw []byte) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > MaxBytes {
		return nil, ErrProjection
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, ErrProjection
	}
	m := make(map[string]json.RawMessage)
	for d.More() {
		t, err := d.Token()
		k, ok := t.(string)
		if err != nil || !ok {
			return nil, ErrProjection
		}
		if _, exists := m[k]; exists {
			return nil, ErrProjection
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, ErrProjection
		}
		m[k] = v
	}
	if t, err = d.Token(); err != nil || t != json.Delim('}') {
		return nil, ErrProjection
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, ErrProjection
	}
	return m, nil
}

func noAlias(m map[string]json.RawMessage, key string, allowExact bool) bool {
	for k := range m {
		if strings.EqualFold(k, key) && (!allowExact || k != key) {
			return false
		}
	}
	return true
}

func isNull(b []byte) bool { return bytes.Equal(bytes.TrimSpace(b), []byte("null")) }
func integer(b []byte) (int64, bool) {
	n, err := strconv.ParseInt(string(bytes.TrimSpace(b)), 10, 64)
	return n, err == nil && n >= 0 && n <= math.MaxInt32
}

// V12 stable FarmItem ranges. A future domain/catalog version deliberately
// requires an explicit codec/schema update, not widening this V12 mapping.
func ValidItemID(id int) bool {
	return id >= 0 && id <= 27 || id >= 32 && id <= 59 || id >= 64 && id <= 82
}

func splitContainer(kind string, m map[string]json.RawMessage, key string) (Container, error) {
	c := Container{Kind: kind, Presence: Missing}
	if !noAlias(m, key, true) {
		return c, ErrProjection
	}
	v, exists := m[key]
	if !exists {
		return c, nil
	}
	delete(m, key)
	if isNull(v) {
		c.Presence = Null
		return c, nil
	}
	items, err := object(v)
	if err != nil {
		return c, err
	}
	c.Presence = Object
	for k, raw := range items {
		id, e := strconv.Atoi(k)
		n, ok := integer(raw)
		if e != nil || strconv.Itoa(id) != k || !ValidItemID(id) || !ok || (kind == Warehouse && n == 0) {
			return c, ErrProjection
		}
		if n == 0 {
			c.ZeroIDs = append(c.ZeroIDs, id)
		} else {
			c.Items = append(c.Items, Item{ID: id, Quantity: n})
		}
	}
	sort.Slice(c.Items, func(i, j int) bool { return c.Items[i].ID < c.Items[j].ID })
	sort.Ints(c.ZeroIDs)
	return c, nil
}

func (EconomyCodec) Split(canonicalV12 []byte) (Projection, error) {
	p := Projection{CodecVersion: EconomyCodecVersion}
	m, err := object(canonicalV12)
	if err != nil {
		return Projection{}, err
	}
	for _, key := range []string{"Version", "Coins", "farmEconomy", "warehouse"} {
		if !noAlias(m, key, true) {
			return Projection{}, ErrProjection
		}
	}
	if v, ok := integer(m["Version"]); !ok || v != 12 {
		return Projection{}, ErrProjection
	}
	if v, ok := integer(m["Coins"]); !ok {
		return Projection{}, ErrProjection
	} else {
		p.Wallet = v
	}
	delete(m, "Coins")
	e, err := object(m["farmEconomy"])
	if err != nil {
		return Projection{}, err
	}
	bag, err := splitContainer(Bag, e, "Bag")
	if err != nil || bag.Presence != Object {
		return Projection{}, ErrProjection
	}
	ship, err := splitContainer(Shipping, e, "Shipping")
	if err != nil || ship.Presence != Object {
		return Projection{}, ErrProjection
	}
	m["farmEconomy"], err = json.Marshal(e)
	if err != nil {
		return Projection{}, ErrProjection
	}
	wh := Container{Kind: Warehouse, Presence: Missing}
	if raw, ok := m["warehouse"]; ok && !isNull(raw) {
		w, err := object(raw)
		if err != nil {
			return Projection{}, err
		}
		wh, err = splitContainer(Warehouse, w, "goods")
		if err != nil {
			return Projection{}, err
		}
		m["warehouse"], err = json.Marshal(w)
		if err != nil {
			return Projection{}, ErrProjection
		}
	}
	p.Containers = []Container{bag, ship, wh}
	p.Aux, err = json.Marshal(m)
	if err != nil {
		return Projection{}, ErrProjection
	}
	if err = ValidateEconomyProjection(p); err != nil {
		return Projection{}, err
	}
	return p, nil
}

// ValidateEconomyProjection checks the exact phase-one representation shape.
// Domain checks (stack capacities, catalog, time, and gameplay) remain mandatory.
func ValidateEconomyProjection(p Projection) error {
	if p.CodecVersion != EconomyCodecVersion || p.Wallet < 0 || p.Wallet > math.MaxInt32 || p.ChunkSize != 0 || p.MapID != "" || p.MapDigest != "" || p.ObjectCount != 0 || len(p.Chunks) != 0 || len(p.Entities) != 0 || len(p.Aux) == 0 || len(p.Aux) > MaxBytes || len(p.Containers) != 3 {
		return ErrProjection
	}
	for i, kind := range []string{Bag, Shipping, Warehouse} {
		c := p.Containers[i]
		if c.Kind != kind || c.Presence > Object || i < 2 && c.Presence != Object || c.Presence != Object && (len(c.Items) > 0 || len(c.ZeroIDs) > 0) || kind == Warehouse && len(c.ZeroIDs) > 0 {
			return ErrProjection
		}
		last := -1
		seen := map[int]bool{}
		for _, it := range c.Items {
			if !ValidItemID(it.ID) || it.ID <= last || it.Quantity < 1 || it.Quantity > math.MaxInt32 {
				return ErrProjection
			}
			last = it.ID
			seen[it.ID] = true
		}
		last = -1
		for _, id := range c.ZeroIDs {
			if !ValidItemID(id) || id <= last || seen[id] {
				return ErrProjection
			}
			last = id
		}
	}
	return nil
}

func putContainer(m map[string]json.RawMessage, key string, c Container) error {
	if !noAlias(m, key, false) {
		return ErrProjection
	}
	switch c.Presence {
	case Missing:
		return nil
	case Null:
		m[key] = json.RawMessage("null")
	case Object:
		v := make(map[string]int64, len(c.Items)+len(c.ZeroIDs))
		for _, it := range c.Items {
			v[strconv.Itoa(it.ID)] = it.Quantity
		}
		for _, id := range c.ZeroIDs {
			v[strconv.Itoa(id)] = 0
		}
		b, err := json.Marshal(v)
		if err != nil {
			return ErrProjection
		}
		m[key] = b
	default:
		return ErrProjection
	}
	return nil
}

func (EconomyCodec) Join(p Projection) ([]byte, error) {
	if err := ValidateEconomyProjection(p); err != nil {
		return nil, err
	}
	m, err := object(p.Aux)
	if err != nil {
		return nil, err
	}
	if !noAlias(m, "Coins", false) || !noAlias(m, "Version", true) || !noAlias(m, "farmEconomy", true) || !noAlias(m, "warehouse", true) {
		return nil, ErrProjection
	}
	if v, ok := integer(m["Version"]); !ok || v != 12 {
		return nil, ErrProjection
	}
	m["Coins"] = json.RawMessage(strconv.FormatInt(p.Wallet, 10))
	e, err := object(m["farmEconomy"])
	if err != nil {
		return nil, err
	}
	if putContainer(e, "Bag", p.Containers[0]) != nil || putContainer(e, "Shipping", p.Containers[1]) != nil {
		return nil, ErrProjection
	}
	m["farmEconomy"], err = json.Marshal(e)
	if err != nil {
		return nil, ErrProjection
	}
	if raw, ok := m["warehouse"]; ok && !isNull(raw) {
		w, err := object(raw)
		if err != nil {
			return nil, err
		}
		if err = putContainer(w, "goods", p.Containers[2]); err != nil {
			return nil, err
		}
		m["warehouse"], err = json.Marshal(w)
		if err != nil {
			return nil, ErrProjection
		}
	} else if p.Containers[2].Presence != Missing {
		return nil, ErrProjection
	}
	b, err := json.Marshal(m)
	if err != nil || len(b) > MaxBytes {
		return nil, ErrProjection
	}
	return b, nil
}

// EqualJSON compares canonical semantic JSON without lossy float64 conversion.
// Exact numbers (including uint64 IDs), array ordering, null/missing and zero
// entries are preserved; whitespace and JSON object key order are irrelevant.
func EqualJSON(a, b []byte) bool {
	parse := func(raw []byte) (any, bool) {
		if len(raw) == 0 || len(raw) > MaxBytes {
			return nil, false
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		var v any
		if d.Decode(&v) != nil {
			return nil, false
		}
		var extra any
		if d.Decode(&extra) != io.EOF {
			return nil, false
		}
		return v, true
	}
	x, ok := parse(a)
	y, ok2 := parse(b)
	return ok && ok2 && reflect.DeepEqual(x, y)
}

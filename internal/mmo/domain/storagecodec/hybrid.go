package storagecodec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
)

// HybridVersion is the combined spatial+economy projection format; the S1
// economy codec owns its own version. A DB farm anchor independently records
// storage layout version, not inferred from the chunk size.
const HybridVersion = 2
const EconomyVersion = 1
const objectKind = "river_object"

// Hybrid composes the independently owned S1 economy codec with S2 spatial
// records. The economy codec handles the small non-world JSON, never the large
// Fields/Objects maps. Unknown non-world raw members retain their JSON semantics.
type Hybrid struct {
	world   *Codec
	economy persistv2.Codec
	unique  func([]byte) bool
}

var _ persistv2.Codec = (*Hybrid)(nil)

// NewHybrid accepts the shared persistv2.ValidateUniqueJSON when S1 is linked.
// Fallback uses a bounded standard-library token scan, so this S2 source can
// compile/test prior to the S1 dependency. It must not silently skip the guard.
func NewHybrid(size int, economy persistv2.Codec, validator ...func([]byte) bool) (*Hybrid, error) {
	if economy == nil || len(validator) > 1 || len(validator) == 1 && validator[0] == nil {
		return nil, ErrProjection
	}
	w, e := New(size)
	if e != nil {
		return nil, e
	}
	unique := strictUniqueJSON
	if len(validator) == 1 {
		unique = validator[0]
	}
	return &Hybrid{world: w, economy: economy, unique: unique}, nil
}
func economyOnly(p persistv2.Projection) bool {
	return p.CodecVersion == EconomyVersion && p.MapID == "" && p.MapDigest == "" && p.ChunkSize == 0 && p.ObjectCount == 0 && len(p.Chunks) == 0 && len(p.Entities) == 0
}

// strictUniqueJSON is a bounded fallback. Real S1 integration supplies its
// faster independently fuzzed validator. Both reject decoded duplicate keys,
// including escaped spellings and nested arrays, and never convert numbers to
// float64. Limit matches S1 scanner (256 nested levels).
func strictUniqueJSON(raw []byte) bool {
	if len(raw) == 0 || len(raw) > domain.MaxSnapshotBytes {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var val func(int) bool
	val = func(depth int) bool {
		if depth > 256 {
			return false
		}
		t, e := d.Token()
		if e != nil {
			return false
		}
		delim, ok := t.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				s, ok := k.(string)
				if e != nil || !ok || seen[s] {
					return false
				}
				seen[s] = true
				if !val(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim('}')
		case '[':
			for d.More() {
				if !val(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim(']')
		default:
			return false
		}
	}
	if !val(0) {
		return false
	}
	_, e := d.Token()
	return e == io.EOF
}
func auxObjectWith(raw []byte, unique func([]byte) bool) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if !unique(raw) || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, ErrProjection
	}
	return m, nil
}
func auxObject(raw []byte) (map[string]json.RawMessage, error) {
	return auxObjectWith(raw, strictUniqueJSON)
}
func noWorldAlias(m map[string]json.RawMessage, require bool) bool {
	for k := range m {
		if strings.EqualFold(k, "Fields") && (!require || k != "Fields") || strings.EqualFold(k, "Objects") && (!require || k != "Objects") {
			return false
		}
	}
	return !require || len(m["Fields"]) > 0 && len(m["Objects"]) > 0
}

// validateTyped uses the same domain load gate as domain.Decode, without
// an additional parse of a full world JSON document already reconstructed
// in typed memory. Repository must independently verify the external anchor
// LastSimulatedAt (not inferred from this payload). This function does not
// give any cache/representation proof authority over that check.
func validateTyped(s *r.State) error {
	if s == nil || s.Version != domain.SchemaVersion || s.Realtime == nil || !s.UnitEconomyActive() {
		return domain.ErrSnapshot
	}
	if err := s.ValidateLoaded(); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrSnapshot, err)
	}
	return nil
}

// rawWorldMatches proves that projection cannot silently normalize or drop
// spatial members. Exact bytes are fast for server-encoded snapshots; accept
// reordered/whitespace-only objects by comparing decoded raw numbers (never
// float64). Unique keys have already been checked by the caller.
func rawWorldMatches(raw []byte, typed any) bool {
	canonical, err := json.Marshal(typed)
	if err != nil {
		return false
	}
	if bytes.Equal(raw, canonical) {
		return true
	}
	decode := func(b []byte) (any, error) {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var v any
		err := d.Decode(&v)
		return v, err
	}
	a, e := decode(raw)
	b, f := decode(canonical)
	return e == nil && f == nil && reflect.DeepEqual(a, b)
}

func (h *Hybrid) Split(canonicalV12 []byte) (persistv2.Projection, error) {
	// Check every raw key once before stripping, then validate full native
	// state once. Do not round-trip the large world through the economy codec.
	aux, e := auxObjectWith(canonicalV12, h.unique)
	if e != nil || !noWorldAlias(aux, true) || domain.ValidateV12AuxMembers(aux) != nil {
		return persistv2.Projection{}, ErrProjection
	}
	var s r.State
	if e = json.Unmarshal(canonicalV12, &s); e != nil {
		return persistv2.Projection{}, e
	}
	if e = validateTyped(&s); e != nil {
		return persistv2.Projection{}, e
	}
	// Comparing after ValidateLoaded also rejects load-time normalization of
	// world fields (unknown fields, type aliases, explicit null/zero loss,
	// alternate numeric map keys, and non-exact numeric tokens).
	if !rawWorldMatches(aux["Fields"], s.Fields) || !rawWorldMatches(aux["Objects"], s.Objects) {
		return persistv2.Projection{}, fmt.Errorf("%w: lossy world split", ErrProjection)
	}
	w, e := h.world.Project(&s)
	if e != nil {
		return persistv2.Projection{}, e
	}
	delete(aux, "Fields")
	delete(aux, "Objects")
	small, e := json.Marshal(aux)
	if e != nil {
		return persistv2.Projection{}, e
	}
	p, e := h.economy.Split(small)
	if e != nil {
		return persistv2.Projection{}, e
	}
	if !economyOnly(p) {
		return persistv2.Projection{}, ErrProjection
	}
	innerAux, e := auxObjectWith(p.Aux, h.unique)
	if e != nil || !noWorldAlias(innerAux, false) || domain.ValidateV12AuxMembers(innerAux) != nil {
		return persistv2.Projection{}, ErrProjection
	}
	p.CodecVersion = HybridVersion
	p.MapID = w.Meta.MapID
	p.MapDigest = w.Meta.BaseDigest
	p.ChunkSize = w.Meta.ChunkSize
	p.ObjectCount = w.Meta.ObjectCount
	keys := make([]ChunkKey, 0, len(w.Chunks))
	for k := range w.Chunks {
		keys = append(keys, k)
	}
	sortKeys(keys)
	for _, k := range keys {
		p.Chunks = append(p.Chunks, persistv2.Chunk{X: k.X, Y: k.Y, Data: w.Chunks[k]})
	}
	order := make([]int, 0, len(w.Entities))
	for i := range w.Entities {
		order = append(order, i)
	}
	sort.Ints(order)
	for _, i := range order {
		p.Entities = append(p.Entities, persistv2.Entity{Kind: objectKind, ID: strconv.Itoa(i), Order: i, Data: w.Entities[i]})
	}
	return p, nil
}
func (h *Hybrid) Join(p persistv2.Projection) ([]byte, error) {
	if p.CodecVersion != HybridVersion {
		return nil, ErrProjection
	}
	aux, e := auxObjectWith(p.Aux, h.unique)
	if e != nil || !noWorldAlias(aux, false) || domain.ValidateV12AuxMembers(aux) != nil {
		return nil, ErrProjection
	}
	w := Projection{Meta: WorldMeta{MapID: p.MapID, BaseDigest: p.MapDigest, CodecVersion: Version, ChunkSize: p.ChunkSize, ObjectCount: p.ObjectCount}, Chunks: map[ChunkKey][]byte{}, Entities: map[int][]byte{}}
	var prev ChunkKey
	for i, v := range p.Chunks {
		k := ChunkKey{X: v.X, Y: v.Y}
		if i > 0 && (k.Y < prev.Y || k.Y == prev.Y && k.X <= prev.X) {
			return nil, ErrProjection
		}
		w.Chunks[k] = v.Data
		prev = k
	}
	prior := -1
	for _, v := range p.Entities {
		if v.Kind != objectKind || v.Order <= prior || v.ID != strconv.Itoa(v.Order) {
			return nil, ErrProjection
		}
		w.Entities[v.Order] = v.Data
		prior = v.Order
	}
	// Reset spatial metadata, then let S1 restore economic data into the small
	// aux before attaching world rows. Inner cannot claim world ownership.
	p.CodecVersion = EconomyVersion
	p.MapID = ""
	p.MapDigest = ""
	p.ChunkSize = 0
	p.ObjectCount = 0
	p.Chunks = nil
	p.Entities = nil
	small, e := h.economy.Join(p)
	if e != nil {
		return nil, e
	}
	aux, e = auxObjectWith(small, h.unique)
	if e != nil || !noWorldAlias(aux, false) || domain.ValidateV12AuxMembers(aux) != nil {
		return nil, ErrProjection
	}
	var s r.State
	if e = json.Unmarshal(small, &s); e != nil {
		return nil, e
	}
	if e = h.world.assemble(&s, w, len(p.Aux)); e != nil {
		return nil, e
	}
	fields, e := json.Marshal(s.Fields)
	if e != nil {
		return nil, e
	}
	objects, e := json.Marshal(s.Objects)
	if e != nil {
		return nil, e
	}
	// Validate the complete typed state once; confirm ValidateLoaded did not
	// normalize the stored world (same check as the original full Decode path).
	if e = validateTyped(&s); e != nil {
		return nil, e
	}
	postFields, e := json.Marshal(s.Fields)
	if e != nil {
		return nil, e
	}
	postObjects, e := json.Marshal(s.Objects)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(fields, postFields) || !bytes.Equal(objects, postObjects) {
		return nil, fmt.Errorf("%w: composed world changed", ErrProjection)
	}
	// Preserve original raw non-world semantics: typed marshaling the entire
	// state would erase explicit zero/null/empty values belonging to S1.
	aux["Fields"] = fields
	aux["Objects"] = objects
	raw, e := json.Marshal(aux)
	if e != nil || len(raw) > domain.MaxSnapshotBytes {
		return nil, ErrProjection
	}
	return raw, nil
}

package storagecodec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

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
// records. S1 returns all non-economy fields in Aux, including world fields;
// S2 strips only the two top-level world fields, preserving all remaining
// raw JSON members (including presence distinctions and exact uint64 values).
type Hybrid struct {
	world   *Codec
	economy persistv2.Codec
}

var _ persistv2.Codec = (*Hybrid)(nil)

func NewHybrid(size int, economy persistv2.Codec) (*Hybrid, error) {
	if economy == nil {
		return nil, ErrProjection
	}
	w, e := New(size)
	if e != nil {
		return nil, e
	}
	return &Hybrid{world: w, economy: economy}, nil
}
func economyOnly(p persistv2.Projection) bool {
	return p.CodecVersion == EconomyVersion && p.MapID == "" && p.MapDigest == "" && p.ChunkSize == 0 && p.ObjectCount == 0 && len(p.Chunks) == 0 && len(p.Entities) == 0
}
func canonicalFarm(raw []byte) (domain.Farm, error) {
	var cursor struct {
		Version  int
		Realtime *struct{ AppliedUnix int64 }
	}
	if len(raw) == 0 || len(raw) > domain.MaxSnapshotBytes {
		return domain.Farm{}, ErrProjection
	}
	if e := json.Unmarshal(raw, &cursor); e != nil || cursor.Realtime == nil {
		return domain.Farm{}, ErrProjection
	}
	return domain.Farm{SchemaVersion: cursor.Version, LastSimulatedAt: time.Unix(cursor.Realtime.AppliedUnix, 0).UTC(), Data: raw}, nil
}
func auxObject(raw []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if e := decodeExact(raw, &m); e != nil || m == nil {
		return nil, ErrProjection
	}
	return m, nil
}
func (h *Hybrid) Split(canonicalV12 []byte) (persistv2.Projection, error) {
	f, e := canonicalFarm(canonicalV12)
	if e != nil {
		return persistv2.Projection{}, e
	}
	s, e := domain.Decode(f)
	if e != nil {
		return persistv2.Projection{}, e
	}
	w, e := h.world.Project(s)
	if e != nil {
		return persistv2.Projection{}, e
	}
	p, e := h.economy.Split(canonicalV12)
	if e != nil {
		return persistv2.Projection{}, e
	}
	if !economyOnly(p) {
		return persistv2.Projection{}, ErrProjection
	}
	aux, e := auxObject(p.Aux)
	if e != nil {
		return persistv2.Projection{}, e
	}
	if len(aux["Fields"]) == 0 || len(aux["Objects"]) == 0 {
		return persistv2.Projection{}, fmt.Errorf("%w: S1 aux missing world", ErrProjection)
	}
	delete(aux, "Fields")
	delete(aux, "Objects")
	p.Aux, e = json.Marshal(aux)
	if e != nil {
		return persistv2.Projection{}, e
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
	aux, e := auxObject(p.Aux)
	if e != nil {
		return nil, e
	}
	if _, ok := aux["Fields"]; ok {
		return nil, ErrProjection
	}
	if _, ok := aux["Objects"]; ok {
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
	var s r.State
	if e = h.world.assemble(&s, w, len(p.Aux)); e != nil {
		return nil, e
	}
	aux["Fields"], e = json.Marshal(s.Fields)
	if e != nil {
		return nil, e
	}
	aux["Objects"], e = json.Marshal(s.Objects)
	if e != nil {
		return nil, e
	}
	// Reset spatial metadata before delegating economy reconstruction. Do not
	// alter any input slice/map. The inner codec handles its presence contract.
	p.CodecVersion = EconomyVersion
	p.MapID = ""
	p.MapDigest = ""
	p.ChunkSize = 0
	p.ObjectCount = 0
	p.Chunks = nil
	p.Entities = nil
	p.Aux, e = json.Marshal(aux)
	if e != nil {
		return nil, e
	}
	raw, e := h.economy.Join(p)
	if e != nil {
		return nil, e
	}
	f, e := canonicalFarm(raw)
	if e != nil {
		return nil, e
	}
	full, e := domain.Decode(f)
	if e != nil {
		return nil, e
	}
	// S1 Join must not mutate world. Validate exact canonical world projection
	// equivalent to raw assembled objects, with semantic domain normalization.
	if !bytes.Equal(aux["Fields"], mustJSON(full.Fields)) || !bytes.Equal(aux["Objects"], mustJSON(full.Objects)) {
		return nil, fmt.Errorf("%w: composed world changed", ErrProjection)
	}
	return raw, nil
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

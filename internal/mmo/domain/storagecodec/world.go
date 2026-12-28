// Package storagecodec prototypes a storage-only projection of River V12.
// It has no SQL, network, live-world ticks or client authority.
package storagecodec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"time"

	content "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	r "cozyfarm.local/golang/internal/world/river"
)

const Version = 1
const MapID = persistcatalog.MapID

var ErrProjection = errors.New("invalid farm world projection")

// ErrMapDigestMismatch identifies baseline incompatibility, not a malformed
// row or an in-process content change. Requires a deliberate pinned migration.
var ErrMapDigestMismatch = fmt.Errorf("%w: persisted private farm baseline digest mismatch", ErrProjection)

// ChunkKey uses X=column block, Y=row block. Ordering is Y then X.
type ChunkKey struct{ X, Y int }

// WorldMeta is stored once, independently of economy or simulation cursor.
// ObjectCount retains the native ordered slice, including swap-last removal.
type WorldMeta struct {
	MapID                                string
	BaseDigest                           string
	CodecVersion, ChunkSize, ObjectCount int
}

// Projection has one authoritative owner per world member. Chunk payloads
// own sparse plots and natural/decor object overrides; entity rows own other
// objects with their existing nested IDs. Row keys are *ordinals*, NOT new
// durable gameplay identities. Payloads are canonical JSON and detached.
type Projection struct {
	Meta     WorldMeta
	Chunks   map[ChunkKey][]byte
	Entities map[int][]byte
}

// Plot/object nil = explicit tombstone against a base entry; absent key =
// use pinned base (if any). Object override is anchored to its current Foot;
// tombstones are anchored to the base Foot. Multi-tile occupancy is derived.
type chunk struct {
	Plots   map[int]*r.Plot   `json:"plots,omitempty"`
	Objects map[int]*r.Object `json:"objects,omitempty"`
}

type Codec struct {
	chunkKinds    [r.Count]bool
	size          int
	digest        string
	contentDigest string
	fields        map[int]r.Plot
	objects       map[int]r.Object // immutable, static base slots only
}

// New pins S3's private farm persistence identity, separate from the full
// gameplay/art registry digest, which remains an in-process consistency guard.
// Previously written pilot digests are intentionally incompatible; never
// rewrite a stored marker or reinterpret sparse overrides on a different base.
func New(size int) (*Codec, error) {
	if size != 16 && size != 32 {
		return nil, fmt.Errorf("%w: chunk size", ErrProjection)
	}
	identity, err := persistcatalog.Capture()
	if err != nil {
		return nil, err
	}
	if identity.MapID != MapID || identity.BaselineVersion != persistcatalog.BaselineVersion || identity.PersistenceDigest == "" {
		return nil, ErrProjection
	}
	base := r.New()
	c := &Codec{size: size, digest: identity.PersistenceDigest, contentDigest: identity.RegistryDigest, fields: base.Fields, objects: make(map[int]r.Object)}
	for k := r.Kind(0); k < r.Count; k++ {
		c.chunkKinds[k] = k.Decor() || k.Natural()
	}
	for i, o := range base.Objects {
		if c.chunkOwned(o) {
			c.objects[i] = o
		}
	}
	if content.Active().Digest() != identity.RegistryDigest {
		return nil, fmt.Errorf("%w: registry changed while capturing world", ErrProjection)
	}
	return c, nil
}
func (c *Codec) chunkOwned(o r.Object) bool {
	return o.Kind >= 0 && o.Kind < r.Count && c.chunkKinds[o.Kind] && o.Pen == nil && o.Hive == nil && o.Processing == nil && o.WarehouseID == 0 && len(o.Herd) == 0
}
func (c *Codec) Key(p r.Cell) ChunkKey { return ChunkKey{p.Col / c.size, p.Row / c.size} }
func (c *Codec) validKey(k ChunkKey) bool {
	return k.X >= 0 && k.Y >= 0 && k.X < (r.Cols+c.size-1)/c.size && k.Y < (r.Rows+c.size-1)/c.size
}
func (c *Codec) BaseDigest() string { return c.digest }

// Project accepts only an already validated/canonical domain state. Call
// domain.Decode first at persistence boundaries. It does not modify s.
func (c *Codec) Project(s *r.State) (Projection, error) {
	return c.project(s, nil, nil)
}

// A nil filter means all records; a non-nil filter emits only selected rows.
func (c *Codec) project(s *r.State, onlyChunks map[ChunkKey]bool, onlyEntities map[int]bool) (Projection, error) {
	if c.contentDigest != content.Active().Digest() || s == nil || s.Version != domain.SchemaVersion || s.Fields == nil || len(s.Objects) < 3 || len(s.Objects) > r.Size {
		return Projection{}, ErrProjection
	}
	p := Projection{Meta: WorldMeta{MapID, c.digest, Version, c.size, len(s.Objects)}, Chunks: map[ChunkKey][]byte{}, Entities: map[int][]byte{}}
	chunks := map[ChunkKey]*chunk{}
	get := func(k ChunkKey) *chunk {
		v := chunks[k]
		if v == nil {
			v = &chunk{Plots: map[int]*r.Plot{}, Objects: map[int]*r.Object{}}
			chunks[k] = v
		}
		return v
	}
	for id, f := range s.Fields {
		if id < 0 || id >= r.Size {
			return Projection{}, ErrProjection
		}
		if onlyChunks != nil && !onlyChunks[c.Key(r.From(id))] {
			continue
		}
		if b, ok := c.fields[id]; ok && b == f {
			continue
		}
		v := f
		get(c.Key(r.From(id))).Plots[id] = &v
	}
	for id := range c.fields {
		if onlyChunks != nil && !onlyChunks[c.Key(r.From(id))] {
			continue
		}
		if _, ok := s.Fields[id]; !ok {
			get(c.Key(r.From(id))).Plots[id] = nil
		}
	}
	for i, o := range s.Objects {
		if !o.Foot.Valid() || o.Kind < 0 || o.Kind >= r.Count {
			return Projection{}, ErrProjection
		}
		if c.chunkOwned(o) {
			if onlyChunks != nil && !onlyChunks[c.Key(o.Foot)] {
				continue
			}
			if b, ok := c.objects[i]; ok && reflect.DeepEqual(b, o) {
				continue
			}
			v := o
			get(c.Key(o.Foot)).Objects[i] = &v
		} else {
			if onlyEntities != nil && !onlyEntities[i] {
				continue
			}
			raw, err := json.Marshal(o)
			if err != nil {
				return Projection{}, err
			}
			p.Entities[i] = raw
		}
	}
	for i, o := range c.objects {
		if i >= len(s.Objects) && (onlyChunks == nil || onlyChunks[c.Key(o.Foot)]) {
			get(c.Key(o.Foot)).Objects[i] = nil
		}
	}
	for k, v := range chunks {
		raw, err := json.Marshal(v)
		if err != nil {
			return Projection{}, err
		}
		p.Chunks[k] = raw
	}
	return p, nil
}

func decodeExact(raw []byte, v any) error {
	if len(raw) == 0 || len(raw) > domain.MaxSnapshotBytes {
		return ErrProjection
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%w: %v", ErrProjection, err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return ErrProjection
	}
	return nil
}

// Stored world payloads are canonical BYTEA; re-encode catches duplicate
// keys and alternate field spellings accepted by encoding/json. Do not feed
// PostgreSQL JSONB's re-formatted text directly into this codec.
func decodeCanonical(raw []byte, v any) error {
	if err := decodeExact(raw, v); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil || !bytes.Equal(raw, b) {
		return fmt.Errorf("%w: noncanonical world row", ErrProjection)
	}
	return nil
}

// Compose fills only Fields/Objects in the separately assembled V12 state.
// It returns detached state with all native derived indices rebuilt, and
// validates the complete snapshot under the supplied authoritative cursor.
// The aux must not carry duplicate world data. Economy remains S1-owned.
func (c *Codec) Compose(aux domain.Farm, p Projection) (*r.State, error) {
	var s r.State
	if err := decodeExact(aux.Data, &s); err != nil {
		return nil, err
	}
	if s.Fields != nil || s.Objects != nil {
		return nil, fmt.Errorf("%w: duplicate world authority", ErrProjection)
	}
	if err := c.assemble(&s, p, len(aux.Data)); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(&s)
	if err != nil {
		return nil, err
	}
	// Same invariant gate as domain.Decode, without encoding and then
	// parsing the entire reconstructed JSON just to validate the typed state.
	if len(raw) > domain.MaxSnapshotBytes || aux.SchemaVersion != domain.SchemaVersion || s.Version != domain.SchemaVersion || !s.UnitEconomyActive() || s.Realtime == nil || aux.LastSimulatedAt.IsZero() || !aux.LastSimulatedAt.Equal(time.Unix(s.Realtime.AppliedUnix, 0).UTC()) {
		return nil, domain.ErrSnapshot
	}
	if err := s.ValidateLoaded(); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrSnapshot, err)
	}
	return &s, nil
}

// assemble is spatial-only; complete state is validated by Compose or the
// composed S1 economy codec. s must be newly allocated with no world fields.
func (c *Codec) assemble(s *r.State, p Projection, auxBytes int) error {
	m := p.Meta
	if c.contentDigest != content.Active().Digest() || m.MapID != MapID || m.CodecVersion != Version || m.ChunkSize != c.size || m.ObjectCount < 3 || m.ObjectCount > r.Size || len(p.Chunks) > (r.Rows+c.size-1)/c.size*((r.Cols+c.size-1)/c.size) || len(p.Entities) > m.ObjectCount {
		return ErrProjection
	}
	if m.BaseDigest != c.digest {
		return ErrMapDigestMismatch
	}
	s.Fields = make(map[int]r.Plot, len(c.fields))
	for id, f := range c.fields {
		s.Fields[id] = f
	}
	s.Objects = make([]r.Object, m.ObjectCount)
	present := make([]bool, m.ObjectCount)
	for i, o := range c.objects {
		if i < m.ObjectCount {
			s.Objects[i] = o
			present[i] = true
		}
	}
	// Seen catches cross-chunk competing overrides, including a tombstone
	// and a replacement for the same slot. Tombstones at >= count are required.
	seen := make(map[int]bool)
	plots := make(map[int]bool)
	total := auxBytes
	for k, raw := range p.Chunks {
		total += len(raw)
		if total > domain.MaxSnapshotBytes*2 || !c.validKey(k) {
			return ErrProjection
		}
		var v chunk
		if err := decodeCanonical(raw, &v); err != nil {
			return err
		}
		if len(v.Plots)+len(v.Objects) == 0 || len(v.Plots) > c.size*c.size || len(v.Objects) > r.Size {
			return ErrProjection
		}
		for id, f := range v.Plots {
			if id < 0 || id >= r.Size || plots[id] || c.Key(r.From(id)) != k {
				return ErrProjection
			}
			plots[id] = true
			if f == nil {
				if _, ok := c.fields[id]; !ok {
					return ErrProjection
				}
				delete(s.Fields, id)
			} else {
				if b, ok := c.fields[id]; ok && b == *f {
					return ErrProjection
				}
				s.Fields[id] = *f
			}
		}
		for i, o := range v.Objects {
			if i < 0 || i >= r.Size || seen[i] {
				return ErrProjection
			}
			seen[i] = true
			if o == nil {
				b, ok := c.objects[i]
				if !ok || c.Key(b.Foot) != k || i < m.ObjectCount {
					return ErrProjection
				}
				continue
			}
			if i >= m.ObjectCount || !o.Foot.Valid() || c.Key(o.Foot) != k || !c.chunkOwned(*o) {
				return ErrProjection
			}
			if b, ok := c.objects[i]; ok && reflect.DeepEqual(b, *o) {
				return ErrProjection
			}
			s.Objects[i] = *o
			present[i] = true
		}
	}
	for i, raw := range p.Entities {
		total += len(raw)
		if total > domain.MaxSnapshotBytes*2 || i < 0 || i >= m.ObjectCount || seen[i] {
			return ErrProjection
		}
		seen[i] = true
		var o r.Object
		if err := decodeCanonical(raw, &o); err != nil {
			return err
		}
		if !o.Foot.Valid() || o.Kind < 0 || o.Kind >= r.Count || c.chunkOwned(o) {
			return ErrProjection
		}
		s.Objects[i] = o
		present[i] = true
	}
	for i := range c.objects {
		if i >= m.ObjectCount && !seen[i] {
			return fmt.Errorf("%w: missing base tombstone", ErrProjection)
		}
	}
	for _, ok := range present {
		if !ok {
			return fmt.Errorf("%w: missing ordered object", ErrProjection)
		}
	}
	return nil
}

// Split is a prototype adapter for parity/benchmark. Aux preserves *all*
// other fields, including wallet/stock; S1 must remove its normalized
// fields before DB adoption. This is not a persisted second source of truth.
func (c *Codec) Split(f domain.Farm) (domain.Farm, Projection, error) {
	s, err := domain.Decode(f)
	if err != nil {
		return domain.Farm{}, Projection{}, err
	}
	p, err := c.Project(s)
	if err != nil {
		return domain.Farm{}, Projection{}, err
	}
	s.Fields = nil
	s.Objects = nil
	f.Data, err = json.Marshal(s)
	return f, p, err
}

func sortKeys(keys []ChunkKey) {
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Y != keys[j].Y {
			return keys[i].Y < keys[j].Y
		}
		return keys[i].X < keys[j].X
	})
}

// ChangeSet contains exact canonical upserts/deletes, sorted by deterministic
// lock order. A meta change (e.g. object count) must commit with these rows.
type ChangeSet struct {
	MetaChanged                bool
	ChunkUpsert, ChunkDelete   []ChunkKey
	EntityUpsert, EntityDelete []int
}

func Diff(before, after Projection) (ChangeSet, error) {
	if before.Meta.MapID != after.Meta.MapID || before.Meta.BaseDigest != after.Meta.BaseDigest || before.Meta.CodecVersion != after.Meta.CodecVersion || before.Meta.ChunkSize != after.Meta.ChunkSize {
		return ChangeSet{}, ErrProjection
	}
	d := ChangeSet{MetaChanged: before.Meta != after.Meta}
	for k, v := range after.Chunks {
		if !bytes.Equal(before.Chunks[k], v) {
			d.ChunkUpsert = append(d.ChunkUpsert, k)
		}
	}
	for k := range before.Chunks {
		if _, ok := after.Chunks[k]; !ok {
			d.ChunkDelete = append(d.ChunkDelete, k)
		}
	}
	for i, v := range after.Entities {
		if !bytes.Equal(before.Entities[i], v) {
			d.EntityUpsert = append(d.EntityUpsert, i)
		}
	}
	for i := range before.Entities {
		if _, ok := after.Entities[i]; !ok {
			d.EntityDelete = append(d.EntityDelete, i)
		}
	}
	sortKeys(d.ChunkUpsert)
	sortKeys(d.ChunkDelete)
	sort.Ints(d.EntityUpsert)
	sort.Ints(d.EntityDelete)
	return d, nil
}

// DirtyFootprints returns derived occupancy invalidation cells by chunk. It
// does not create authoritative rows for the same object in several chunks.
// Both former and new footprints are included, including swap-last removal.
func (c *Codec) DirtyFootprints(before, after *r.State) []ChunkKey {
	keys := map[ChunkKey]bool{}
	add := func(o r.Object) {
		for p := range o.Cells {
			if p.Valid() {
				keys[c.Key(p)] = true
			}
		}
	}
	for i := 0; i < max(len(before.Objects), len(after.Objects)); i++ {
		if i < len(before.Objects) && i < len(after.Objects) && reflect.DeepEqual(&before.Objects[i], &after.Objects[i]) {
			continue
		}
		if i < len(before.Objects) {
			add(before.Objects[i])
		}
		if i < len(after.Objects) {
			add(after.Objects[i])
		}
	}
	for id, p := range before.Fields {
		q, ok := after.Fields[id]
		if !ok || p != q {
			keys[c.Key(r.From(id))] = true
		}
	}
	for id := range after.Fields {
		if _, ok := before.Fields[id]; !ok {
			keys[c.Key(r.From(id))] = true
		}
	}
	out := make([]ChunkKey, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sortKeys(out)
	return out
}

// ProjectChanged compares the validated committed/candidate states directly.
// It serializes only world rows that may have changed; its output is a patch
// (upserts only) and deterministic change set including deletes. Before and
// old must come from the same trusted revision/transaction, never client.
// The caller must apply meta + patch + deletes atomically with economy/receipt.
func (c *Codec) ProjectChanged(before, after *r.State, old Projection) (Projection, ChangeSet, error) {
	if before == nil || after == nil || old.Meta != (WorldMeta{MapID, c.digest, Version, c.size, len(before.Objects)}) || len(after.Objects) < 3 || len(after.Objects) > r.Size || before.Fields == nil || after.Fields == nil || c.contentDigest != content.Active().Digest() {
		return Projection{}, ChangeSet{}, ErrProjection
	}
	chunks := map[ChunkKey]bool{}
	entities := map[int]bool{}
	for id, f := range before.Fields {
		p, ok := after.Fields[id]
		if !ok || p != f {
			chunks[c.Key(r.From(id))] = true
		}
	}
	for id := range after.Fields {
		if _, ok := before.Fields[id]; !ok {
			chunks[c.Key(r.From(id))] = true
		}
	}
	for i := 0; i < max(len(before.Objects), len(after.Objects)); i++ {
		oldOK, newOK := i < len(before.Objects), i < len(after.Objects)
		if oldOK && newOK && reflect.DeepEqual(&before.Objects[i], &after.Objects[i]) {
			continue
		}
		if oldOK {
			o := before.Objects[i]
			if c.chunkOwned(o) {
				chunks[c.Key(o.Foot)] = true
			} else {
				entities[i] = true
			}
		}
		if newOK {
			o := after.Objects[i]
			if c.chunkOwned(o) {
				chunks[c.Key(o.Foot)] = true
			} else {
				entities[i] = true
			}
		}
		if oldOK != newOK {
			if base, ok := c.objects[i]; ok {
				chunks[c.Key(base.Foot)] = true
			}
		}
	}
	if len(chunks) == 0 && len(entities) == 0 {
		return Projection{Meta: WorldMeta{MapID, c.digest, Version, c.size, len(after.Objects)}, Chunks: map[ChunkKey][]byte{}, Entities: map[int][]byte{}}, ChangeSet{MetaChanged: old.Meta.ObjectCount != len(after.Objects)}, nil
	}
	patch, err := c.project(after, chunks, entities)
	if err != nil {
		return Projection{}, ChangeSet{}, err
	}
	d := ChangeSet{MetaChanged: old.Meta != patch.Meta}
	for k := range chunks {
		v, has := patch.Chunks[k]
		b, had := old.Chunks[k]
		switch {
		case has && (!had || !bytes.Equal(v, b)):
			d.ChunkUpsert = append(d.ChunkUpsert, k)
		case !has && had:
			d.ChunkDelete = append(d.ChunkDelete, k)
		default:
			delete(patch.Chunks, k)
		}
	}
	for i := range entities {
		v, has := patch.Entities[i]
		b, had := old.Entities[i]
		switch {
		case has && (!had || !bytes.Equal(v, b)):
			d.EntityUpsert = append(d.EntityUpsert, i)
		case !has && had:
			d.EntityDelete = append(d.EntityDelete, i)
		default:
			delete(patch.Entities, i)
		}
	}
	sortKeys(d.ChunkUpsert)
	sortKeys(d.ChunkDelete)
	sort.Ints(d.EntityUpsert)
	sort.Ints(d.EntityDelete)
	return patch, d, nil
}

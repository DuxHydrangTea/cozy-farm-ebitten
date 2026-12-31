package river

import "slices"

// DirtyTile is a direct domain-recorded plot upsert for relational storage.
type DirtyTile struct {
	CellID int
	Plot   Plot
}

// DirtyObject is a direct domain-recorded object slot upsert for relational storage.
type DirtyObject struct {
	SlotIndex int
	Object    Object
}

// StateDirtySet contains the exact net tile and object slot mutations recorded
// while dirty tracking was active on a single authoritative State instance.
// TruncateObjectsFrom is -1 when no previously persisted object slots at the
// tail of Objects need deletion; otherwise slots >= TruncateObjectsFrom were removed.
type StateDirtySet struct {
	UpsertTiles         []DirtyTile
	DeleteTiles         []int
	UpsertObjects       []DirtyObject
	TruncateObjectsFrom int
}

func (d StateDirtySet) HasTileMutations() bool {
	return len(d.UpsertTiles) > 0 || len(d.DeleteTiles) > 0
}

func (d StateDirtySet) HasObjectMutations() bool {
	return len(d.UpsertObjects) > 0 || d.TruncateObjectsFrom >= 0
}

type dirtyTracker struct {
	owner             *State
	initialObjectsLen int
	tileWord          [Size / 64]uint64
	dirtyTileIDs      []int
	objectWord        [Size / 64]uint64
	dirtyObjectSlots  []int
	allObjects        bool
}

// BeginDirtyTracking enables O(1) direct mutation recording on s. Shallow value
// copies (such as placement preview trials `trial := *s`) do not match owner
// and therefore never pollute s's recorded dirty set.
func (s *State) BeginDirtyTracking() {
	if s == nil {
		return
	}
	s.dirty = &dirtyTracker{
		owner:             s,
		initialObjectsLen: len(s.Objects),
	}
}

// StopDirtyTracking detaches any active dirty tracker from s.
func (s *State) StopDirtyTracking() {
	if s != nil {
		s.dirty = nil
	}
}

// TrackingDirty reports whether s itself currently owns an active dirty tracker.
func (s *State) TrackingDirty() bool {
	return s != nil && s.dirty != nil && s.dirty.owner == s
}

func (t *State) inheritDirtyTrackingFrom(src *State) {
	if t == nil || !src.TrackingDirty() {
		return
	}
	old := src.dirty
	cp := &dirtyTracker{
		owner:             t,
		initialObjectsLen: old.initialObjectsLen,
		tileWord:          old.tileWord,
		dirtyTileIDs:      slices.Clone(old.dirtyTileIDs),
		objectWord:        old.objectWord,
		dirtyObjectSlots:  slices.Clone(old.dirtyObjectSlots),
		allObjects:        old.allObjects,
	}
	t.dirty = cp
}

func (s *State) markTileDirty(id int) {
	if !s.TrackingDirty() || id < 0 || id >= Size {
		return
	}
	d := s.dirty
	word := id >> 6
	mask := uint64(1) << (uint(id) & 63)
	if d.tileWord[word]&mask == 0 {
		d.tileWord[word] |= mask
		d.dirtyTileIDs = append(d.dirtyTileIDs, id)
	}
}

func (s *State) setField(id int, p Plot) {
	if s.Fields == nil {
		s.Fields = make(map[int]Plot)
	}
	if prev, ok := s.Fields[id]; ok && prev == p {
		return
	}
	s.Fields[id] = p
	s.markTileDirty(id)
}

func (s *State) deleteField(id int) {
	if _, ok := s.Fields[id]; !ok {
		return
	}
	delete(s.Fields, id)
	s.markTileDirty(id)
}

func (s *State) markObjectDirty(slot int) {
	if !s.TrackingDirty() || slot < 0 || slot >= Size {
		return
	}
	d := s.dirty
	if d.allObjects {
		return
	}
	word := slot >> 6
	mask := uint64(1) << (uint(slot) & 63)
	if d.objectWord[word]&mask == 0 {
		d.objectWord[word] |= mask
		d.dirtyObjectSlots = append(d.dirtyObjectSlots, slot)
	}
}

func (s *State) markAllObjectsDirty() {
	if !s.TrackingDirty() {
		return
	}
	s.dirty.allObjects = true
}

// DrainDirty returns the sorted, deduplicated net mutations recorded on s and
// clears the active tracker. Returned objects are deep-cloned so persistence
// buffers never alias live gameplay state.
func (s *State) DrainDirty() (StateDirtySet, bool) {
	if !s.TrackingDirty() {
		return StateDirtySet{TruncateObjectsFrom: -1}, false
	}
	d := s.dirty
	s.dirty = nil

	out := StateDirtySet{TruncateObjectsFrom: -1}
	if len(d.dirtyTileIDs) > 0 {
		slices.Sort(d.dirtyTileIDs)
		for _, id := range d.dirtyTileIDs {
			if p, ok := s.Fields[id]; ok {
				out.UpsertTiles = append(out.UpsertTiles, DirtyTile{CellID: id, Plot: p})
			} else {
				out.DeleteTiles = append(out.DeleteTiles, id)
			}
		}
	}

	if d.allObjects {
		if len(s.Objects) > 0 {
			out.UpsertObjects = make([]DirtyObject, len(s.Objects))
			for i, o := range s.Objects {
				out.UpsertObjects[i] = DirtyObject{SlotIndex: i, Object: CloneObject(o)}
			}
		}
	} else if len(d.dirtyObjectSlots) > 0 {
		slices.Sort(d.dirtyObjectSlots)
		for _, slot := range d.dirtyObjectSlots {
			if slot >= 0 && slot < len(s.Objects) {
				out.UpsertObjects = append(out.UpsertObjects, DirtyObject{
					SlotIndex: slot,
					Object:    CloneObject(s.Objects[slot]),
				})
			}
		}
	}
	if len(s.Objects) < d.initialObjectsLen {
		out.TruncateObjectsFrom = len(s.Objects)
	}
	return out, true
}

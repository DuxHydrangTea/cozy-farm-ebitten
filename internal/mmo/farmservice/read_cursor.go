package farmservice

import (
	"container/list"
	"context"
	"crypto/sha256"
	"strings"
	"sync"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

const readCursorCapacity = 512

// Key fields are fixed-size, with no references into the repository's JSON or
// identity strings. LastSimulatedAt is represented as its exact instant
// (seconds + nanoseconds, not UnixNano which overflows distant valid dates).
// Content digest guards the validation policy if startup content changes.
type readCursorKey struct {
	owner, farm [36]byte
	schema      int
	revision    int64
	lastSecond  int64
	lastNano    int32
	dataSHA     [sha256.Size]byte
	content     [64]byte
}

func cursorKey(snap storage.Snapshot) (readCursorKey, bool) {
	var key readCursorKey
	// A non-standard repository still follows the uncached Decode semantics.
	// Production IDs are exactly 36 bytes; reject truncated/oversized keys
	// rather than retaining arbitrarily large caller-owned strings.
	digest := rc.Active().Digest()
	if len(snap.OwnerID) != len(key.owner) || len(snap.FarmID) != len(key.farm) || len(digest) != len(key.content) ||
		snap.SchemaVersion <= 0 || snap.Revision < 0 || snap.LastSimulatedAt.IsZero() ||
		len(snap.Data) == 0 || len(snap.Data) > domain.MaxSnapshotBytes {
		return key, false
	}
	copy(key.owner[:], snap.OwnerID)
	copy(key.farm[:], snap.FarmID)
	copy(key.content[:], digest)
	key.schema, key.revision = snap.SchemaVersion, snap.Revision
	key.lastSecond, key.lastNano = snap.LastSimulatedAt.Unix(), int32(snap.LastSimulatedAt.Nanosecond())
	key.dataSHA = sha256.Sum256(snap.Data)
	return key, true
}

type readCursorEntry struct {
	key    readCursorKey
	cursor realtime.Cursor // value only: Zone.Name is immutable bounded text
}

// readCursorMemo remembers only the cursor resulting from a successful full
// Decode+ValidateLoaded of an identical persisted snapshot. It is neither an
// authorization cache nor a snapshot/read-result cache. Its lock is used only
// for a bounded LRU lookup/insert; no DB, decoding, hashing or planning under it.
type readCursorMemo struct {
	mu      sync.Mutex
	limit   int
	lru     list.List
	entries map[readCursorKey]*list.Element
}

func newReadCursorMemo(limit int) *readCursorMemo {
	limit = max(0, min(limit, readCursorCapacity))
	return &readCursorMemo{limit: limit, entries: make(map[readCursorKey]*list.Element, limit)}
}
func (m *readCursorMemo) get(key readCursorKey) (realtime.Cursor, bool) {
	if m == nil || m.limit == 0 {
		return realtime.Cursor{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key]
	if !ok {
		return realtime.Cursor{}, false
	}
	m.lru.MoveToFront(e)
	return e.Value.(readCursorEntry).cursor, true
}
func (m *readCursorMemo) put(key readCursorKey, c realtime.Cursor) {
	if m == nil || m.limit == 0 {
		return
	}
	// Cursor.Validate in Decode already bounded this string. Clone to avoid
	// retaining any backing allocation larger than the exact bounded value.
	c.Zone.Name = strings.Clone(c.Zone.Name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.entries[key]; e != nil {
		e.Value = readCursorEntry{key, c}
		m.lru.MoveToFront(e)
		return
	}
	if len(m.entries) >= m.limit {
		last := m.lru.Back()
		delete(m.entries, last.Value.(readCursorEntry).key)
		m.lru.Remove(last)
	}
	m.entries[key] = m.lru.PushFront(readCursorEntry{key, c})
}

// validatedReadCursor may only be called after GetFarm succeeded and its
// owner/farm exactly matched this authenticated request. The repository
// returns detached read bytes (Postgres GetFarm clones the scanned JSON).
// Apply/Sync and
// commands never call it: their detached candidates are fully decoded, and
// only a subsequent committed repository read can populate the LRU.
func (s *Service) validatedReadCursor(ctx context.Context, snap storage.Snapshot) (realtime.Cursor, error) {
	if s.readCursors == nil || s.readCursors.limit == 0 {
		state, err := domain.DecodeContext(ctx, fromSnapshot(snap))
		if err != nil {
			return realtime.Cursor{}, err
		}
		return *state.Realtime, nil
	}
	finish := perf.Start(ctx, perf.FarmCursorHash)
	key, eligible := cursorKey(snap)
	finish()
	if eligible {
		if c, hit := s.readCursors.get(key); hit && rc.Active().Digest() == string(key.content[:]) {
			perf.Start(ctx, perf.FarmCursorHit)()
			return c, nil
		}
	}
	perf.Start(ctx, perf.FarmCursorMiss)()
	state, err := domain.DecodeContext(ctx, fromSnapshot(snap))
	if err != nil {
		return realtime.Cursor{}, err
	}
	c := *state.Realtime
	// ValidateLoaded uses the active content registry. Do not publish a
	// validation if the policy changed during decode.
	if eligible && rc.Active().Digest() == string(key.content[:]) {
		s.readCursors.put(key, c)
	}
	return c, nil
}

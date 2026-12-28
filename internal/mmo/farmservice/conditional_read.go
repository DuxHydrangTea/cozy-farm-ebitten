package farmservice

import (
	"container/list"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

const viewCapacity = 512

// Entry values contain no snapshot, state, credentials, or raw client bytes.
// Fixed-size key avoids retained identity/metadata string backing allocations.
type viewKey struct {
	owner, farm    [36]byte
	schema         int
	revision       int64
	seconds        int64
	nanos          int32
	size           int
	digest         [32]byte
	representation storage.RepresentationFingerprint
	content        [64]byte
	projection     uint32
}

func fingerprintKey(v storage.FarmFingerprint, content string, projection uint32) (viewKey, bool) {
	var key viewKey
	if len(v.OwnerID) != 36 || len(v.FarmID) != 36 || v.SchemaVersion != domain.SchemaVersion || v.Revision < 0 || v.LastSimulatedAt.IsZero() || len(content) != 64 || projection == 0 {
		return key, false
	}
	copy(key.owner[:], v.OwnerID)
	copy(key.farm[:], v.FarmID)
	copy(key.content[:], content)
	key.schema = v.SchemaVersion
	key.revision = v.Revision
	key.seconds = v.LastSimulatedAt.Unix()
	key.nanos = int32(v.LastSimulatedAt.Nanosecond())
	if v.Representation == (storage.RepresentationFingerprint{}) {
		if v.Size <= 0 || v.Size > domain.MaxSnapshotBytes {
			return viewKey{}, false
		}
		key.size = v.Size
		key.digest = v.Digest
	} else {
		if !v.Representation.Valid() {
			return viewKey{}, false
		}
		// A projected representation's size/digest are not canonical JSON
		// byte length/hash. Do not compare those distinct namespaces.
		key.representation = v.Representation
	}
	key.projection = projection
	return key, true
}

type viewProof struct {
	key    viewKey
	cursor realtime.Cursor
}
type viewEntry struct {
	proof viewProof
	token [32]byte
}
type viewMemo struct {
	mu       sync.Mutex
	capacity int
	byToken  map[[32]byte]*list.Element
	byKey    map[viewKey]*list.Element
	lru      list.List
}

func newViewMemo(n int) *viewMemo {
	n = max(0, min(viewCapacity, n))
	return &viewMemo{capacity: n, byToken: make(map[[32]byte]*list.Element, n), byKey: make(map[viewKey]*list.Element, n)}
}
func parseViewToken(s string) (v [32]byte, ok bool) {
	if len(s) != 43 {
		return v, false
	}
	n, e := base64.RawURLEncoding.Strict().Decode(v[:], []byte(s))
	return v, e == nil && n == len(v)
}
func formatViewToken(v [32]byte) string { return base64.RawURLEncoding.EncodeToString(v[:]) }
func (m *viewMemo) get(token string) (viewEntry, bool) {
	if m == nil {
		return viewEntry{}, false
	}
	v, ok := parseViewToken(token)
	if !ok {
		return viewEntry{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.byToken[v]
	if e == nil {
		return viewEntry{}, false
	}
	m.lru.MoveToFront(e)
	return e.Value.(viewEntry), true
}
func (m *viewMemo) put(p viewProof) string {
	if m == nil || m.capacity == 0 {
		return ""
	}
	// Entropy is independent of the raw snapshot including its private seed.
	// Do not hold the LRU lock across randomness generation.
	var token [32]byte
	if _, e := rand.Read(token[:]); e != nil {
		return ""
	}
	p.cursor.Zone.Name = strings.Clone(p.cursor.Zone.Name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.byKey[p.key]; e != nil {
		m.lru.MoveToFront(e)
		return formatViewToken(e.Value.(viewEntry).token)
	}
	if m.byToken[token] != nil {
		return ""
	}
	if len(m.byToken) >= m.capacity {
		tail := m.lru.Back()
		old := tail.Value.(viewEntry)
		delete(m.byToken, old.token)
		delete(m.byKey, old.proof.key)
		m.lru.Remove(tail)
	}
	e := m.lru.PushFront(viewEntry{p, token})
	m.byToken[token] = e
	m.byKey[p.key] = e
	return formatViewToken(token)
}

// Publication is called only by the trusted HTTP adapter AFTER successfully
// projecting/validating the full returned read. The proof is private and can
// be constructed only by readLockedAt's successful full validation.
func (s *Service) IssueProjectedView(result ReadResult) string {
	if result.proof == nil || result.Unchanged || result.RemainingMinutes != 0 || s == nil || s.views == nil {
		return ""
	}
	p := *result.proof
	if rc.Active().Digest() != string(p.key.content[:]) {
		return ""
	}
	return s.views.put(p)
}

// ReadConditional describes a durable validated snapshot, not the actor's
// ephemeral WS pose. All full fallbacks preserve readLocked's authoritative
// actor/catchup behavior and the same pinned server time.
func (s *Service) ReadConditional(ctx context.Context, owner, farm, token string, projection uint32) (ReadResult, error) {
	return s.ReadConditionalBeforeSync(ctx, owner, farm, token, projection, nil)
}

// ReadConditionalBeforeSync retains the account-gated hook on the full
// catch-up path only. A proven unchanged read never invokes it.
func (s *Service) ReadConditionalBeforeSync(ctx context.Context, owner, farm, token string, projection uint32, beforeSync func()) (ReadResult, error) {
	e, err := s.movement.acquire(farm, true, false)
	if err != nil {
		return ReadResult{}, err
	}
	defer s.movement.release(farm, e)
	observed := s.clock.Now().UTC()
	repo, hasFingerprint := s.repo.(storage.FarmFingerprintRepository)
	// No usable fingerprint capability => same full read, no pointless memo.
	if !hasFingerprint || s.views == nil || projection == 0 {
		return s.readLockedAt(ctx, owner, farm, e, observed, 0, nil, beforeSync)
	}
	entry, hit := s.views.get(token)
	var known *viewKey
	if hit && string(entry.proof.key.owner[:]) == owner && string(entry.proof.key.farm[:]) == farm {
		known = &entry.proof.key
	}
	active := rc.Active()
	if known != nil && entry.proof.key.projection == projection && string(entry.proof.key.content[:]) == active.Digest() &&
		(e.actor == nil || e.actor.lease.owner == owner && !e.actor.suspended && e.actor.rev == entry.proof.key.revision) {
		v, err := repo.GetOwnedFarmFingerprint(ctx, owner, farm)
		if errors.Is(err, storage.ErrForbidden) {
			return ReadResult{}, err
		}
		if err == nil {
			if v.OwnerID != owner || v.FarmID != farm {
				return ReadResult{}, storage.ErrForbidden
			}
			current, ok := fingerprintKey(v, active.Digest(), projection)
			if ok && current == entry.proof.key && rc.Active() == active {
				plan, err := entry.proof.cursor.Plan(observed, domain.MaxSyncMinutes)
				if err != nil {
					return ReadResult{}, err
				}
				if plan.ClockBackwards {
					return ReadResult{}, domain.ErrClockBackwards
				}
				if plan.Minutes+plan.RemainingMinutes == 0 {
					if err = ctx.Err(); err != nil {
						return ReadResult{}, err
					}
					return ReadResult{Snapshot: storage.Snapshot{OwnerID: v.OwnerID, FarmID: v.FarmID, SchemaVersion: v.SchemaVersion, Revision: v.Revision, LastSimulatedAt: v.LastSimulatedAt}, ServerTime: observed, Unchanged: true, ViewToken: token}, nil
				}
			} else if e.actor != nil && e.actor.rev == v.Revision && v.Revision == entry.proof.key.revision && e.actor.lease.owner == owner {
				// Abnormal same-revision content drift could invalidate runtime geometry.
				// Do not retain a potentially stale authoritative collision view.
				e.actor = nil
			}
		}
		if err = ctx.Err(); err != nil {
			return ReadResult{}, err
		}
	}
	return s.readLockedAt(ctx, owner, farm, e, observed, projection, known, beforeSync)
}

// A known prior view can detect otherwise impossible same-revision drift
// even if the fingerprint query failed. Only the currently matching owned
// actor is affected. A projection-version change alone is not geometry drift.
func invalidateActorOnKnownDrift(e *movementEntry, snap storage.Snapshot, known *viewKey) {
	if known == nil || e.actor == nil || e.actor.lease.owner != snap.OwnerID || e.actor.rev != snap.Revision || known.revision != snap.Revision {
		return
	}
	if string(known.owner[:]) != snap.OwnerID || string(known.farm[:]) != snap.FarmID {
		return
	}
	if known.schema != snap.SchemaVersion || known.seconds != snap.LastSimulatedAt.Unix() || known.nanos != int32(snap.LastSimulatedAt.Nanosecond()) || !matchesRepresentation(*known, snap) || string(known.content[:]) != rc.Active().Digest() {
		e.actor = nil
	}
}

// The comparison is also performed inside the owned row-lock callback.
// An absent, malformed, different-layout or different-codec proof must never
// authorize reuse of a known same-revision actor's possibly stale geometry.
func matchesRepresentation(known viewKey, snap storage.Snapshot) bool {
	legacy := storage.RepresentationFingerprint{}
	if known.representation == legacy {
		return snap.Representation == legacy && known.size == len(snap.Data) && known.digest == sha256.Sum256(snap.Data)
	}
	return snap.Representation.Valid() && known.representation == snap.Representation
}

func proofForRead(snap storage.Snapshot, stateCursor realtime.Cursor, content string, projection uint32) *viewProof {
	v := storage.FarmFingerprint{OwnerID: snap.OwnerID, FarmID: snap.FarmID, SchemaVersion: snap.SchemaVersion, Revision: snap.Revision, LastSimulatedAt: snap.LastSimulatedAt, Representation: snap.Representation}
	if snap.Representation == (storage.RepresentationFingerprint{}) {
		v.Size, v.Digest = len(snap.Data), sha256.Sum256(snap.Data)
	}
	key, ok := fingerprintKey(v, content, projection)
	if !ok {
		return nil
	}
	if stateCursor.Validate() != nil || !snap.LastSimulatedAt.Equal(time.Unix(stateCursor.AppliedUnix, 0).UTC()) {
		return nil
	}
	return &viewProof{key, stateCursor}
}

package server

import (
	"encoding/json"
	"net/http"
	"sync"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Per-handler ring, at most 64 * 512 block hashes. No state or snapshot
// bytes retained. Losing a baseline always falls back to an ordinary full.
type farmDeltaCache struct {
	mu     sync.Mutex
	slots  [64]farmDeltaEntry
	cursor int
}
type farmDeltaEntry struct {
	owner Principal
	token string
	index protocol.FarmBlockIndex
}

func (c *farmDeltaCache) exchange(owner Principal, token, next string, index protocol.FarmBlockIndex) protocol.FarmBlockIndex {
	c.mu.Lock()
	defer c.mu.Unlock()
	var old protocol.FarmBlockIndex
	pos := -1
	for i, v := range c.slots {
		if v.owner != owner {
			continue
		}
		if v.token == token {
			old = v.index
		}
		if v.token == next {
			pos = i
		}
	}
	if pos < 0 {
		pos = c.cursor
		c.cursor = (pos + 1) % len(c.slots)
	}
	c.slots[pos] = farmDeltaEntry{owner, next, index}
	return old
}

func (h *Handler) writeConditionalSnapshot(w http.ResponseWriter, r *http.Request, p Principal, token string, f protocol.FarmResponse) {
	versions := r.Header.Values(protocol.FarmDeltaHeader)
	next := w.Header().Get(protocol.FarmViewHeader)
	if h.deltas != nil && len(versions) == 1 && versions[0] == protocol.FarmDeltaVersion && protocol.ValidFarmViewToken(next) && len(f.Snapshot) <= protocol.FarmDeltaLimit {
		// Match json.RawMessage escaping and compaction of the ordinary response.
		if wire, err := json.Marshal(f.Snapshot); err == nil && len(wire) <= protocol.FarmDeltaLimit {
			f.Snapshot = wire
			index := protocol.IndexFarmView(f)
			base := h.deltas.exchange(p, token, next, index)
			if patch := base.Encode(token, next, f, index); patch != nil {
				w.Header().Set(protocol.FarmDeltaHeader, protocol.FarmDeltaVersion)
				writeFarmBytes(w, r, patch)
				return
			}
		}
	}
	writeFarmSnapshot(w, r, f)
}

package server

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// A presentation-only placeholder. Every introduced farm receives the same
// nonzero value regardless of its actual private seed. River's read-only
// ValidateLoaded requires a nonzero seed; this is never accepted as server
// state or used for authoritative fishing.
const fishingSeedProjection = "1"

// projectFarmSnapshot redacts only the top-level canonical fishing.seed.
// The repository-owned bytes are never modified. Preserve all surrounding
// bytes (including other numeric IDs, state and formatting) instead of
// passing the entire snapshot through float64 or a new DTO marshaler.
// The preceding repository/domain read validates the real state; this
// additional structural scan fails closed on ambiguous sensitive fields.
func projectFarmSnapshot(src []byte) ([]byte, bool) {
	if len(src) == 0 || len(src) > protocol.MaxSnapshotBytes || !utf8.Valid(src) || !json.Valid(src) {
		return nil, false
	}
	seedStart, seedEnd := -1, -1
	found := false
	seen := make(map[string]bool)
	ok := protocol.VisitValidatedObjectFields(src, func(key string, start, end int) bool {
		if seen[key] {
			return false
		}
		seen[key] = true
		if !strings.EqualFold(key, "fishing") {
			return true
		}
		// Go's State decoder matches case variants; never let a differently
		// spelled or duplicated key bypass the single redaction path.
		if key != "fishing" || found {
			return false
		}
		found = true
		var version, progress bool
		fields := make(map[string]bool, 3)
		return protocol.VisitValidatedObjectFields(src[start:end], func(k string, l, h int) bool {
			if fields[k] {
				return false
			}
			fields[k] = true
			switch k {
			case "version":
				version = bytes.Equal(src[start+l:start+h], []byte("1"))
				return version
			case "progress":
				progress = src[start+l] == '{'
				return progress
			case "seed":
				raw := src[start+l : start+h]
				// Canonical uint64 only; JSON string/null/float/negative/zero
				// and overflow must never be forwarded.
				if len(raw) > 20 || len(raw) == 0 {
					return false
				}
				n, err := strconv.ParseUint(string(raw), 10, 64)
				if err != nil || n == 0 {
					return false
				}
				seedStart, seedEnd = start+l, start+h
				return true
			default:
				// Unknown/case-variant fields in the sensitive object are
				// ambiguous relative to the canonical v1 FishingSave schema.
				return false
			}
		}) && version && progress && seedStart >= 0
	})
	if !ok {
		return nil, false
	}
	if !found {
		return bytes.Clone(src), true
	} // canonical pre-introduction omits fishing
	if seedStart < 0 || seedEnd <= seedStart {
		return nil, false
	}
	out := make([]byte, 0, len(src)-(seedEnd-seedStart)+len(fishingSeedProjection))
	out = append(out, src[:seedStart]...)
	out = append(out, fishingSeedProjection...)
	out = append(out, src[seedEnd:]...)
	return out, true
}

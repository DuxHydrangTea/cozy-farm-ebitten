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
	ok := scanProjectionObject(src, func(key string, start, end int) bool {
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
		return scanProjectionObject(src[start:end], func(k string, l, h int) bool {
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

func projectionWS(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

// The source has already passed json.Valid. Scan complete string spans,
// accounting for escaped quotes/backslashes. No raw secret is interpreted
// as a string diagnostic.
func projectionStringEnd(b []byte, i int) int {
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return -1
}

// Skip one valid JSON value without allocating a RawMessage for each field.
// Only the small key strings are decoded. This keeps the scan linear even
// for the maximum-size Fields/Objects arrays and avoids recursive stack use.
func projectionValueEnd(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		return projectionStringEnd(b, i)
	case '{', '[':
		depth := 1
		for j := i + 1; j < len(b); j++ {
			switch b[j] {
			case '"':
				k := projectionStringEnd(b, j)
				if k < 0 {
					return -1
				}
				j = k - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return -1
	default:
		j := i
		for j < len(b) {
			switch b[j] {
			case ',', '}', ']', ' ', '\t', '\r', '\n':
				return j
			default:
				j++
			}
		}
		return j
	}
}

// scanProjectionObject walks exactly one object and exposes value ranges
// within its original bytes. Call only on the already-validated JSON source.
func scanProjectionObject(b []byte, visit func(string, int, int) bool) bool {
	i := projectionWS(b, 0)
	if i >= len(b) || b[i] != '{' {
		return false
	}
	i = projectionWS(b, i+1)
	if i < len(b) && b[i] == '}' {
		return projectionWS(b, i+1) == len(b)
	}
	for i < len(b) {
		if b[i] != '"' {
			return false
		}
		j := projectionStringEnd(b, i)
		if j < 0 {
			return false
		}
		var key string
		if json.Unmarshal(b[i:j], &key) != nil {
			return false
		}
		i = projectionWS(b, j)
		if i >= len(b) || b[i] != ':' {
			return false
		}
		i = projectionWS(b, i+1)
		j = projectionValueEnd(b, i)
		if j <= i || j > len(b) || !visit(key, i, j) {
			return false
		}
		i = projectionWS(b, j)
		if i >= len(b) {
			return false
		}
		if b[i] == '}' {
			return projectionWS(b, i+1) == len(b)
		}
		if b[i] != ',' {
			return false
		}
		i = projectionWS(b, i+1)
	}
	return false
}

package protocol

import (
	"bytes"
	"encoding/json"
)

// snapshotResponseObject is deliberately used only for the independently
// bounded raw response snapshot. The request/metadata decoder retains
// oneObject. json.Valid provides the full JSON grammar check; the second pass
// walks spans instead of allocating a Decoder.Token for each scalar. It adds
// exactly the depth, root object and decoded duplicate-key checks required by
// oneObject. The caller already checked UTF-8 and escaped surrogate pairing.
func snapshotResponseObject(b []byte) bool {
	if !json.Valid(b) {
		return false
	}
	i := objectSpanWS(b, 0)
	if i >= len(b) || b[i] != '{' {
		return false
	}
	end := snapshotResponseContainer(b, i, 1)
	return end >= 0 && objectSpanWS(b, end) == len(b)
}

// Most plot/animal/prop objects have only a handful of fields. Keep their
// key spans on the stack; use a native string-keyed map for wider objects.
// No unsafe string aliasing, non-cryptographic hashes, or collision shortcuts.
// Only escaped keys require decoding, so e.g. "a" and "\u0061" still collide.
const snapshotSmallKeys = 24

type snapshotResponseKey struct {
	raw     []byte // non-nil for an ordinary UTF-8 key, even the empty key
	decoded string
}

func snapshotMakeKey(b []byte, start, end int) (snapshotResponseKey, bool) {
	raw := b[start+1 : end-1]
	if bytes.IndexByte(raw, '\\') < 0 {
		return snapshotResponseKey{raw: raw}, true
	}
	var key string
	if json.Unmarshal(b[start:end], &key) != nil {
		return snapshotResponseKey{}, false
	}
	return snapshotResponseKey{decoded: key}, true
}
func (k snapshotResponseKey) equal(other snapshotResponseKey) bool {
	if k.raw != nil && other.raw != nil {
		return bytes.Equal(k.raw, other.raw)
	}
	if k.raw != nil {
		return string(k.raw) == other.decoded
	}
	if other.raw != nil {
		return k.decoded == string(other.raw)
	}
	return k.decoded == other.decoded
}
func (k snapshotResponseKey) name() string {
	if k.raw != nil {
		return string(k.raw)
	}
	return k.decoded
}

// Input is syntactically valid JSON. The depth bound is enforced before
// recursing, including empty arrays/objects. Primitive children do not add
// depth, matching scanContainer in the original decoder.
func snapshotResponseContainer(b []byte, i, depth int) int {
	if depth > maxJSONDepth || i < 0 || i >= len(b) {
		return -1
	}
	object := b[i] == '{'
	close := byte(']')
	if object {
		close = '}'
	} else if b[i] != '[' {
		return -1
	}
	i = objectSpanWS(b, i+1)
	if i >= len(b) {
		return -1
	}
	if b[i] == close {
		return i + 1
	}
	var small [snapshotSmallKeys]snapshotResponseKey
	n := 0
	var wide map[string]struct{}
	for i < len(b) {
		if object {
			if b[i] != '"' {
				return -1
			}
			end := objectSpanStringEnd(b, i)
			if end <= i || end > len(b) {
				return -1
			}
			key, ok := snapshotMakeKey(b, i, end)
			if !ok {
				return -1
			}
			if wide == nil && n < len(small) {
				for j := 0; j < n; j++ {
					if key.equal(small[j]) {
						return -1
					}
				}
				small[n] = key
				n++
			} else {
				if wide == nil {
					wide = make(map[string]struct{}, len(small)*2)
					for _, k := range small {
						wide[k.name()] = struct{}{}
					}
				}
				name := key.name()
				if _, seen := wide[name]; seen {
					return -1
				}
				wide[name] = struct{}{}
			}
			i = objectSpanWS(b, end)
			if i >= len(b) || b[i] != ':' {
				return -1
			}
			i = objectSpanWS(b, i+1)
		}
		if i >= len(b) {
			return -1
		}
		var end int
		switch b[i] {
		case '{', '[':
			end = snapshotResponseContainer(b, i, depth+1)
		default:
			end = objectSpanValueEnd(b, i)
		}
		if end <= i || end > len(b) {
			return -1
		}
		i = objectSpanWS(b, end)
		if i >= len(b) {
			return -1
		}
		if b[i] == close {
			return i + 1
		}
		if b[i] != ',' {
			return -1
		}
		i = objectSpanWS(b, i+1)
	}
	return -1
}

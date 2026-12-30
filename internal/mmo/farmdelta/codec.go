// Package farmdelta implements the bounded v3.1 projected JSON codec. It
// never sees raw durable private data; callers must project both images
// first. Only already-authenticated, validated V12 views may be patched.
package farmdelta

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// This stage deliberately caps projected images below the HTTP 16 MiB bound.
// Larger farms retain the existing receipt-only/GET path.
const MaxImageBytes = 2 << 20
const MaxPatchBytes = 64 << 10
const MaxOps = 4096
const MaxDepth = 32
const ProjectionVersion = 1

var ErrDelta = errors.New("farm delta unavailable")
var ErrBudget = errors.New("farm delta exceeds budget")
var ErrSchema = errors.New("farm delta schema unsupported")

type Operation struct {
	Op          string             `json:"op"`
	Path        []string           `json:"path"`
	Value       json.RawMessage    `json:"value,omitempty"`
	Start       *int               `json:"start,omitempty"`
	DeleteCount *int               `json:"delete_count,omitempty"`
	OldLength   *int               `json:"old_length,omitempty"`
	Items       *[]json.RawMessage `json:"items,omitempty"`
}
type Patch struct {
	Ops []Operation `json:"ops"`
}

func Hash(b []byte) string { h := sha256.Sum256(b); return "sha256:" + hex.EncodeToString(h[:]) }
func ValidHash(s string) bool {
	if len(s) != 71 || !strings.HasPrefix(s, "sha256:") {
		return false
	}
	b, e := hex.DecodeString(s[7:])
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s[7:]
}
func Canonical(raw []byte) ([]byte, string, error) {
	t, e := parseTree(raw)
	if e != nil {
		return nil, "", e
	}
	b, e := t.encode(len(raw), false)
	if e != nil {
		return nil, "", e
	}
	return b, Hash(b), nil
}
func validMapKey(k string, t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String:
		return true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if !canonicalIntKey(k, true) {
			return false
		}
		_, e := strconv.ParseInt(k, 10, t.Bits())
		return e == nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if !canonicalIntKey(k, false) {
			return false
		}
		_, e := strconv.ParseUint(k, 10, t.Bits())
		return e == nil
	default:
		return false
	}
}
func canonicalIntKey(k string, signed bool) bool {
	if k == "" {
		return false
	}
	if k[0] == '-' && signed {
		k = k[1:]
		if k == "" || k[0] == '0' {
			return false
		}
	}
	if k[0] < '0' || k[0] > '9' || len(k) > 1 && k[0] == '0' {
		return false
	}
	return true
}
func extend(path []string, key string) []string {
	out := make([]string, len(path)+1)
	copy(out, path)
	out[len(path)] = key
	return out
}
func Diff(before, after []byte) (patch []byte, baseHash, resultHash string, err error) {
	a, e := parseTree(before)
	if e != nil {
		return nil, "", "", e
	}
	b, e := parseTree(after)
	if e != nil {
		return nil, "", "", e
	}
	ac, e := a.encode(len(before), true)
	if e != nil {
		return nil, "", "", e
	}
	bc, e := b.encode(len(after), true)
	if e != nil {
		return nil, "", "", e
	}
	p := Patch{Ops: make([]Operation, 0, 16)}
	budget := len(`{"ops":[]}`)
	if !diff(a, a.root, ac, b, b.root, bc, nil, &p.Ops, &budget) {
		return nil, "", "", ErrBudget
	}
	out, e := json.Marshal(p)
	if e != nil || len(out) > MaxPatchBytes {
		return nil, "", "", ErrBudget
	}
	return out, Hash(ac), Hash(bc), nil
}
func addOp(ops *[]Operation, o Operation, budget *int) bool {
	if len(*ops) >= MaxOps || len(o.Path) == 0 || len(o.Path) > MaxDepth {
		return false
	}
	// Conservative upper bound before allocating a large encoded patch.
	cost := 96 + len(o.Value)
	for _, k := range o.Path {
		cost += 6*len(k) + 3
	}
	if o.Items != nil {
		for _, item := range *o.Items {
			cost += len(item) + 1
		}
	}
	if cost > MaxPatchBytes-*budget {
		return false
	}
	*budget += cost
	*ops = append(*ops, o)
	return true
}
func setOp(path []string, raw []byte, ops *[]Operation, budget *int) bool {
	return len(raw) <= MaxPatchBytes && addOp(ops, Operation{Op: "set", Path: path, Value: raw}, budget)
}
func span(t *tree, id int, b []byte) []byte { n := t.nodes[id]; return b[n.start:n.end] }
func diff(a *tree, ai int, ac []byte, b *tree, bi int, bc []byte, path []string, ops *[]Operation, budget *int) bool {
	if bytes.Equal(span(a, ai, ac), span(b, bi, bc)) {
		return true
	}
	an, bn := &a.nodes[ai], &b.nodes[bi]
	if an.kind == '{' && bn.kind == '{' {
		i, j := 0, 0
		for i < len(an.fields) || j < len(bn.fields) {
			if j == len(bn.fields) || i < len(an.fields) && an.fields[i].key < bn.fields[j].key {
				if !addOp(ops, Operation{Op: "remove", Path: extend(path, an.fields[i].key)}, budget) {
					return false
				}
				i++
			} else if i == len(an.fields) || bn.fields[j].key < an.fields[i].key {
				f := bn.fields[j]
				if !setOp(extend(path, f.key), span(b, f.child, bc), ops, budget) {
					return false
				}
				j++
			} else {
				fa, fb := an.fields[i], bn.fields[j]
				if !diff(a, fa.child, ac, b, fb.child, bc, extend(path, fa.key), ops, budget) {
					return false
				}
				i++
				j++
			}
		}
		return true
	}
	if an.kind == '[' && bn.kind == '[' {
		aa, bb := an.items, bn.items
		pre := 0
		for pre < len(aa) && pre < len(bb) && bytes.Equal(span(a, aa[pre], ac), span(b, bb[pre], bc)) {
			pre++
		}
		suffix := 0
		for suffix < len(aa)-pre && suffix < len(bb)-pre && bytes.Equal(span(a, aa[len(aa)-1-suffix], ac), span(b, bb[len(bb)-1-suffix], bc)) {
			suffix++
		}
		items := make([]json.RawMessage, 0, len(bb)-pre-suffix)
		total := 0
		for _, id := range bb[pre : len(bb)-suffix] {
			raw := span(b, id, bc)
			total += len(raw)
			if total > MaxPatchBytes {
				return false
			}
			items = append(items, raw)
		}
		old, del := len(aa), len(aa)-pre-suffix
		return addOp(ops, Operation{Op: "splice", Path: path, Start: &pre, DeleteCount: &del, OldLength: &old, Items: &items}, budget)
	}
	return setOp(path, span(b, bi, bc), ops, budget)
}
func comparePath(a, b []string) int {
	for i := 0; i < min(len(a), len(b)); i++ {
		if a[i] != b[i] {
			return strings.Compare(a[i], b[i])
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}
func prefix(a, b []string) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func decodePatch(raw []byte) (Patch, error) {
	var p Patch
	if len(raw) > MaxPatchBytes || !protocol.ValidResponseObject(raw, MaxPatchBytes) {
		return p, ErrDelta
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil || len(root) != 1 || root["ops"] == nil {
		return p, ErrDelta
	}
	var raws []json.RawMessage
	if json.Unmarshal(root["ops"], &raws) != nil || raws == nil || len(raws) > MaxOps {
		return p, ErrDelta
	}
	p.Ops = make([]Operation, 0, len(raws))
	for _, raw := range raws {
		var obj map[string]json.RawMessage
		var o Operation
		if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(raw, &o) != nil || len(o.Path) == 0 || len(o.Path) > MaxDepth {
			return Patch{}, ErrDelta
		}
		fields := []string{"op", "path"}
		switch o.Op {
		case "set":
			fields = append(fields, "value")
		case "remove":
		case "splice":
			fields = append(fields, "start", "delete_count", "old_length", "items")
			if o.Start == nil || o.DeleteCount == nil || o.OldLength == nil || o.Items == nil || *o.Items == nil {
				return Patch{}, ErrDelta
			}
		default:
			return Patch{}, ErrDelta
		}
		if len(obj) != len(fields) {
			return Patch{}, ErrDelta
		}
		for _, k := range fields {
			if _, ok := obj[k]; !ok {
				return Patch{}, ErrDelta
			}
		}
		for _, k := range o.Path {
			if k == "" {
				return Patch{}, ErrDelta
			}
		}
		if len(p.Ops) > 0 {
			prev := p.Ops[len(p.Ops)-1].Path
			if comparePath(prev, o.Path) >= 0 || prefix(prev, o.Path) {
				return Patch{}, ErrDelta
			}
		}
		p.Ops = append(p.Ops, o)
	}
	return p, nil
}
func Apply(before, patch []byte, baseHash, resultHash string) ([]byte, error) {
	if !ValidHash(baseHash) || !ValidHash(resultHash) {
		return nil, ErrDelta
	}
	t, e := parseTree(before)
	if e != nil {
		return nil, e
	}
	// Already canonical prior delta bytes need no additional serialization.
	if Hash(before) != baseHash {
		ac, e := t.encode(len(before), false)
		if e != nil || Hash(ac) != baseHash {
			return nil, ErrDelta
		}
	}
	p, e := decodePatch(patch)
	if e != nil {
		return nil, e
	}
	for _, o := range p.Ops {
		parent := t.root
		for _, k := range o.Path[:len(o.Path)-1] {
			next, ok := t.lookup(parent, k)
			if !ok || t.nodes[next].kind != '{' {
				return nil, ErrDelta
			}
			parent = next
		}
		k := o.Path[len(o.Path)-1]
		switch o.Op {
		case "set":
			id, e := t.addValue(o.Value)
			if e != nil || t.set(parent, k, id) != nil {
				return nil, ErrDelta
			}
		case "remove":
			if !t.remove(parent, k) {
				return nil, ErrDelta
			}
		case "splice":
			id, ok := t.lookup(parent, k)
			if !ok || t.nodes[id].kind != '[' {
				return nil, ErrDelta
			}
			old := t.nodes[id].items
			if len(old) != *o.OldLength || *o.Start < 0 || *o.Start > len(old) || *o.DeleteCount < 0 || *o.DeleteCount > len(old)-*o.Start {
				return nil, ErrDelta
			}
			next := make([]int, 0, len(old)-*o.DeleteCount+len(*o.Items))
			next = append(next, old[:*o.Start]...)
			for _, raw := range *o.Items {
				child, e := t.addValue(raw)
				if e != nil {
					return nil, e
				}
				next = append(next, child)
			}
			t.nodes[id].items = append(next, old[*o.Start+*o.DeleteCount:]...)
		}
	}
	if !t.validateImage() {
		return nil, ErrDelta
	}
	b, e := t.encode(len(before), false)
	if e != nil || Hash(b) != resultHash {
		return nil, ErrDelta
	}
	return b, nil
}

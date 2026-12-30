package farmdelta

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	r "cozyfarm.local/golang/internal/world/river"
)

// A bounded arena retains scalar spans instead of decoding a large farm into
// maps of interface{} and then serializing it multiple times. json.Valid
// checks syntax; this parser additionally rejects duplicate decoded keys,
// unpaired surrogate escapes, invalid UTF-8 and excess depth.
const maxTreeNodes = 250000

type field struct {
	key     string
	encoded []byte
	child   int
}
type node struct {
	kind       byte
	raw        []byte // scalar canonical span (strings normalized when needed)
	fields     []field
	items      []int
	start, end int // canonical image span, populated by encode(mark=true)
}
type tree struct {
	nodes []node
	root  int
}
type parser struct {
	data []byte
	pos  int
	t    *tree
}

func (p *parser) spaces() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}
func (p *parser) takeString() ([]byte, error) {
	if p.pos >= len(p.data) || p.data[p.pos] != '"' {
		return nil, ErrDelta
	}
	start := p.pos
	p.pos++
	for p.pos < len(p.data) {
		ch := p.data[p.pos]
		p.pos++
		if ch == '\\' {
			if p.pos >= len(p.data) {
				return nil, ErrDelta
			}
			esc := p.data[p.pos]
			p.pos++
			if esc == 'u' {
				n, ok := readHex4(p.data, p.pos)
				if !ok {
					return nil, ErrDelta
				}
				p.pos += 4
				if n >= 0xdc00 && n <= 0xdfff {
					return nil, ErrDelta
				}
				if n >= 0xd800 && n <= 0xdbff {
					if p.pos+6 > len(p.data) || p.data[p.pos] != '\\' || p.data[p.pos+1] != 'u' {
						return nil, ErrDelta
					}
					low, ok := readHex4(p.data, p.pos+2)
					if !ok || low < 0xdc00 || low > 0xdfff {
						return nil, ErrDelta
					}
					p.pos += 6
				}
			}
			continue
		}
		if ch == '"' {
			return p.data[start:p.pos], nil
		}
	}
	return nil, ErrDelta
}
func readHex4(b []byte, pos int) (uint16, bool) {
	if pos < 0 || pos+4 > len(b) {
		return 0, false
	}
	var n uint16
	for _, ch := range b[pos : pos+4] {
		n <<= 4
		switch {
		case ch >= '0' && ch <= '9':
			n += uint16(ch - '0')
		case ch >= 'a' && ch <= 'f':
			n += uint16(ch - 'a' + 10)
		case ch >= 'A' && ch <= 'F':
			n += uint16(ch - 'A' + 10)
		default:
			return 0, false
		}
	}
	return n, true
}
func canonicalString(raw []byte) ([]byte, error) {
	if !bytes.ContainsAny(raw, "\\<>&") && !bytes.Contains(raw, []byte("\xe2\x80\xa8")) && !bytes.Contains(raw, []byte("\xe2\x80\xa9")) {
		return raw, nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return nil, ErrDelta
	}
	b, e := json.Marshal(s)
	if e != nil {
		return nil, ErrDelta
	}
	return b, nil
}
func (p *parser) value(depth int) (int, error) {
	if depth > MaxDepth {
		return 0, ErrDelta
	}
	if len(p.t.nodes) >= maxTreeNodes {
		return 0, ErrBudget
	}
	p.spaces()
	if p.pos >= len(p.data) {
		return 0, ErrDelta
	}
	id := len(p.t.nodes)
	p.t.nodes = append(p.t.nodes, node{})
	k := p.data[p.pos]
	n := node{kind: k}
	switch k {
	case '{':
		p.pos++
		p.spaces()
		if p.pos < len(p.data) && p.data[p.pos] == '}' {
			p.pos++
			break
		}
		n.fields = make([]field, 0, 4)
		for {
			p.spaces()
			raw, e := p.takeString()
			if e != nil {
				return 0, e
			}
			var key string
			if bytes.ContainsRune(raw, '\\') {
				if json.Unmarshal(raw, &key) != nil {
					return 0, ErrDelta
				}
			} else {
				key = string(raw[1 : len(raw)-1])
			}
			enc, e := canonicalString(raw)
			if e != nil {
				return 0, e
			}
			p.spaces()
			if p.pos >= len(p.data) || p.data[p.pos] != ':' {
				return 0, ErrDelta
			}
			p.pos++
			child, e := p.value(depth + 1)
			if e != nil {
				return 0, e
			}
			n.fields = append(n.fields, field{key, enc, child})
			p.spaces()
			if p.pos >= len(p.data) {
				return 0, ErrDelta
			}
			end := p.data[p.pos]
			p.pos++
			if end == '}' {
				break
			}
			if end != ',' {
				return 0, ErrDelta
			}
		}
		// Most objects are tiny records; generic sort avoids reflection,
		// and sorted map keys need no work at all.
		if !slices.IsSortedFunc(n.fields, func(a, b field) int { return strings.Compare(a.key, b.key) }) {
			slices.SortFunc(n.fields, func(a, b field) int { return strings.Compare(a.key, b.key) })
		}
		for i := 1; i < len(n.fields); i++ {
			if n.fields[i-1].key == n.fields[i].key {
				return 0, ErrDelta
			}
		}

	case '[':
		p.pos++
		p.spaces()
		if p.pos < len(p.data) && p.data[p.pos] == ']' {
			p.pos++
			break
		}
		for {
			child, e := p.value(depth + 1)
			if e != nil {
				return 0, e
			}
			n.items = append(n.items, child)
			p.spaces()
			if p.pos >= len(p.data) {
				return 0, ErrDelta
			}
			end := p.data[p.pos]
			p.pos++
			if end == ']' {
				break
			}
			if end != ',' {
				return 0, ErrDelta
			}
		}
	case '"':
		raw, e := p.takeString()
		if e != nil {
			return 0, e
		}
		n.raw, e = canonicalString(raw)
		if e != nil {
			return 0, e
		}
	default:
		start := p.pos
		for p.pos < len(p.data) {
			switch p.data[p.pos] {
			case ' ', '\r', '\n', '\t', ',', '}', ']':
				goto scalarDone
			default:
				p.pos++
			}
		}
	scalarDone:
		if start == p.pos {
			return 0, ErrDelta
		}
		n.raw = p.data[start:p.pos]
	}
	p.t.nodes[id] = n
	return id, nil
}
func (t *tree) addValue(raw []byte) (int, error) {
	// All patch values were already checked by the strict full patch scanner.
	p := parser{data: raw, t: t}
	id, e := p.value(0)
	p.spaces()
	if e != nil {
		return 0, e
	}
	if p.pos != len(raw) {
		return 0, ErrDelta
	}
	return id, nil
}
func (t *tree) lookup(id int, k string) (int, bool) {
	n := &t.nodes[id]
	if n.kind != '{' {
		return 0, false
	}
	i := sort.Search(len(n.fields), func(i int) bool { return n.fields[i].key >= k })
	if i == len(n.fields) || n.fields[i].key != k {
		return 0, false
	}
	return n.fields[i].child, true
}
func (t *tree) set(id int, k string, child int) error {
	n := &t.nodes[id]
	if n.kind != '{' {
		return ErrDelta
	}
	i := sort.Search(len(n.fields), func(i int) bool { return n.fields[i].key >= k })
	if i < len(n.fields) && n.fields[i].key == k {
		n.fields[i].child = child
		return nil
	}
	enc, e := json.Marshal(k)
	if e != nil {
		return ErrDelta
	}
	if len(n.fields) >= maxTreeNodes {
		return ErrDelta
	}
	n.fields = append(n.fields, field{})
	copy(n.fields[i+1:], n.fields[i:])
	n.fields[i] = field{k, enc, child}
	return nil
}
func (t *tree) remove(id int, k string) bool {
	n := &t.nodes[id]
	if n.kind != '{' {
		return false
	}
	i := sort.Search(len(n.fields), func(i int) bool { return n.fields[i].key >= k })
	if i == len(n.fields) || n.fields[i].key != k {
		return false
	}
	copy(n.fields[i:], n.fields[i+1:])
	n.fields[len(n.fields)-1] = field{}
	n.fields = n.fields[:len(n.fields)-1]
	return true
}
func (t *tree) appendNode(b []byte, id, depth int, mark bool) ([]byte, error) {
	if depth > MaxDepth || len(b) > MaxImageBytes {
		return nil, ErrDelta
	}
	n := &t.nodes[id]
	if mark {
		n.start = len(b)
	}
	switch n.kind {
	case '{':
		b = append(b, '{')
		for i, f := range n.fields {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, f.encoded...)
			b = append(b, ':')
			var e error
			b, e = t.appendNode(b, f.child, depth+1, mark)
			if e != nil {
				return nil, e
			}
		}
		b = append(b, '}')
	case '[':
		b = append(b, '[')
		for i, child := range n.items {
			if i > 0 {
				b = append(b, ',')
			}
			var e error
			b, e = t.appendNode(b, child, depth+1, mark)
			if e != nil {
				return nil, e
			}
		}
		b = append(b, ']')
	default:
		b = append(b, n.raw...)
	}
	if len(b) > MaxImageBytes {
		return nil, ErrDelta
	}
	if mark {
		n.end = len(b)
	}
	return b, nil
}
func (t *tree) encode(hint int, mark bool) ([]byte, error) {
	return t.appendNode(make([]byte, 0, min(hint, MaxImageBytes)), t.root, 0, mark)
}
func (t *tree) validate(id int, typ reflect.Type, depth int) bool {
	if depth > MaxDepth {
		return false
	}
	n := &t.nodes[id]
	for typ.Kind() == reflect.Pointer {
		if n.kind == 'n' {
			return true
		}
		typ = typ.Elem()
	}
	if n.kind == 'n' {
		return typ.Kind() == reflect.Map || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Interface
	}
	switch typ.Kind() {
	case reflect.Struct:
		if n.kind != '{' {
			return false
		}
		fields := schemaFields(typ)
		for _, f := range n.fields {
			ft, ok := fields[f.key]
			if !ok || !t.validate(f.child, ft, depth+1) {
				return false
			}
		}
		return true
	case reflect.Map:
		if n.kind != '{' {
			return false
		}
		for _, f := range n.fields {
			if !validMapKey(f.key, typ.Key()) || !t.validate(f.child, typ.Elem(), depth+1) {
				return false
			}
		}
		return true
	case reflect.Array, reflect.Slice:
		if n.kind != '[' || typ.Kind() == reflect.Array && len(n.items) != typ.Len() {
			return false
		}
		for _, child := range n.items {
			if !t.validate(child, typ.Elem(), depth+1) {
				return false
			}
		}
		return true
	case reflect.String:
		return n.kind == '"'
	case reflect.Bool:
		return n.kind == 't' || n.kind == 'f'
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n.kind != '-' && (n.kind < '0' || n.kind > '9') {
			return false
		}
		_, e := strconv.ParseInt(string(n.raw), 10, typ.Bits())
		return e == nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n.kind < '0' || n.kind > '9' {
			return false
		}
		_, e := strconv.ParseUint(string(n.raw), 10, typ.Bits())
		return e == nil
	case reflect.Float32, reflect.Float64:
		if n.kind != '-' && (n.kind < '0' || n.kind > '9') {
			return false
		}
		x, e := strconv.ParseFloat(string(n.raw), typ.Bits())
		return e == nil && !math.IsNaN(x) && !math.IsInf(x, 0)
	default:
		return false
	}
}
func (t *tree) validateImage() bool {
	if !t.validate(t.root, reflect.TypeOf(r.State{}), 0) {
		return false
	}
	version, ok := t.lookup(t.root, "Version")
	if !ok || !bytes.Equal(t.nodes[version].raw, []byte(strconv.Itoa(r.UnitEconomySaveVersion))) {
		return false
	}
	if fishing, ok := t.lookup(t.root, "fishing"); ok {
		seed, ok := t.lookup(fishing, "seed")
		if !ok || !bytes.Equal(t.nodes[seed].raw, []byte("1")) {
			return false
		}
	}
	return true
}
func parseTree(raw []byte) (*tree, error) {
	if len(raw) > MaxImageBytes {
		return nil, ErrBudget
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, ErrDelta
	}
	// Most farm values use >10 bytes per node; cap arena growth explicitly.
	t := &tree{nodes: make([]node, 0, min(len(raw)/12+16, maxTreeNodes))}
	root, e := t.addValue(raw)
	if e != nil {
		return nil, e
	}
	t.root = root
	if !t.validateImage() {
		return nil, ErrSchema
	}
	return t, nil
}

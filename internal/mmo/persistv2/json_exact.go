package persistv2

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// ValidateUniqueJSON accepts a bounded JSON document only when every object,
// including nested objects, has unique exact decoded keys. First validate the
// JSON grammar using the standard library; a single linear walk then checks
// duplicate keys without allocating Decoder.Token values for every scalar.
// Escaped/invalid-UTF8 key literals use the standard decoder's same semantics.
func ValidateUniqueJSON(raw []byte) bool {
	if len(raw) == 0 || len(raw) > MaxBytes || !json.Valid(raw) {
		return false
	}
	s := uniqueScanner{raw: raw}
	if !s.value(0) {
		return false
	}
	s.ws()
	return s.i == len(raw)
}

type uniqueScanner struct {
	raw []byte
	i   int
}

func (s *uniqueScanner) ws() {
	for s.i < len(s.raw) {
		switch s.raw[s.i] {
		case ' ', '\t', '\r', '\n':
			s.i++
		default:
			return
		}
	}
}

// quoted consumes a syntactically validated JSON string. The grammar pass
// guarantees a terminating quote and legal escapes; keep bounds defensively.
func (s *uniqueScanner) quoted() (start, end int, escaped bool, ok bool) {
	if s.i >= len(s.raw) || s.raw[s.i] != '"' {
		return 0, 0, false, false
	}
	start = s.i
	s.i++
	for s.i < len(s.raw) {
		c := s.raw[s.i]
		s.i++
		if c == '"' {
			return start, s.i, escaped, true
		}
		if c == '\\' {
			escaped = true
			s.i++
		}
	}
	return 0, 0, false, false
}
func (s *uniqueScanner) key() (string, bool) {
	a, b, escaped, ok := s.quoted()
	if !ok {
		return "", false
	}
	v := s.raw[a+1 : b-1]
	if !escaped && utf8.Valid(v) {
		return string(v), true
	}
	var key string
	if json.Unmarshal(s.raw[a:b], &key) != nil {
		return "", false
	}
	return key, true
}
func (s *uniqueScanner) consume(c byte) bool {
	s.ws()
	if s.i >= len(s.raw) || s.raw[s.i] != c {
		return false
	}
	s.i++
	return true
}
func (s *uniqueScanner) value(depth int) bool {
	if depth > 256 {
		return false
	}
	s.ws()
	if s.i >= len(s.raw) {
		return false
	}
	switch s.raw[s.i] {
	case '{':
		s.i++
		s.ws()
		if s.i < len(s.raw) && s.raw[s.i] == '}' {
			s.i++
			return true
		}
		// Typical plot/entity structs have a few keys. Avoid a heap map for those;
		// promote to a map for large dynamic-key dictionaries.
		var small [8]string
		count := 0
		var many map[string]struct{}
		for {
			s.ws()
			k, ok := s.key()
			if !ok {
				return false
			}
			if many != nil {
				if _, dup := many[k]; dup {
					return false
				}
				many[k] = struct{}{}
			} else {
				for i := 0; i < count; i++ {
					if small[i] == k {
						return false
					}
				}
				if count < len(small) {
					small[count] = k
					count++
				} else {
					many = make(map[string]struct{}, 16)
					for _, x := range small {
						many[x] = struct{}{}
					}
					many[k] = struct{}{}
				}
			}
			if !s.consume(':') || !s.value(depth+1) {
				return false
			}
			s.ws()
			if s.i >= len(s.raw) {
				return false
			}
			if s.raw[s.i] == '}' {
				s.i++
				return true
			}
			if !s.consume(',') {
				return false
			}
		}
	case '[':
		s.i++
		s.ws()
		if s.i < len(s.raw) && s.raw[s.i] == ']' {
			s.i++
			return true
		}
		for {
			if !s.value(depth + 1) {
				return false
			}
			s.ws()
			if s.i >= len(s.raw) {
				return false
			}
			if s.raw[s.i] == ']' {
				s.i++
				return true
			}
			if !s.consume(',') {
				return false
			}
		}
	case '"':
		_, _, _, ok := s.quoted()
		return ok
	default:
		// Grammar is already valid; scan the primitive without allocating strings
		// or converting integer/number tokens to float64.
		start := s.i
		for s.i < len(s.raw) {
			switch s.raw[s.i] {
			case ' ', '\t', '\r', '\n', ',', ']', '}':
				return s.i > start
			default:
				s.i++
			}
		}
		return s.i > start
	}
}

// EqualJSON compares exact JSON semantics after unique-key validation. Most
// canonical Fields/Objects subtrees are byte-identical even when top-level
// struct vs map ordering differs. Short-circuit those large values; recursively
// compare only differing raw members. Numbers are compared as exact tokens.
func EqualJSON(a, b []byte) bool {
	if !ValidateUniqueJSON(a) || !ValidateUniqueJSON(b) {
		return false
	}
	return equalValue(a, b)
}
func equalValue(a, b []byte) bool {
	a = bytes.TrimSpace(a)
	b = bytes.TrimSpace(b)
	if bytes.Equal(a, b) {
		return true
	}
	if len(a) == 0 || len(b) == 0 || a[0] != b[0] {
		return false
	}
	switch a[0] {
	case '{':
		var x, y map[string]json.RawMessage
		if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !equalValue(v, w) {
				return false
			}
		}
		return true
	case '[':
		var x, y []json.RawMessage
		if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equalValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case '"':
		var x, y string
		return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && x == y
	default:
		return false
	}
}

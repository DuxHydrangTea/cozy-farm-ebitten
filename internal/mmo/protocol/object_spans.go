package protocol

import "encoding/json"

func objectSpanWS(b []byte, i int) int {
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
func objectSpanStringEnd(b []byte, i int) int {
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
func objectSpanValueEnd(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		return objectSpanStringEnd(b, i)
	case '{', '[':
		depth := 1
		for j := i + 1; j < len(b); j++ {
			switch b[j] {
			case '"':
				k := objectSpanStringEnd(b, j)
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

// VisitValidatedObjectFields walks exactly one object and exposes value ranges
// within its original bytes. Call only after JSON syntax has been validated.
// This deliberately skips nested values without copying or decoding them.
func VisitValidatedObjectFields(b []byte, visit func(string, int, int) bool) bool {
	i := objectSpanWS(b, 0)
	if i >= len(b) || b[i] != '{' {
		return false
	}
	i = objectSpanWS(b, i+1)
	if i < len(b) && b[i] == '}' {
		return objectSpanWS(b, i+1) == len(b)
	}
	for i < len(b) {
		if b[i] != '"' {
			return false
		}
		j := objectSpanStringEnd(b, i)
		if j < 0 {
			return false
		}
		var key string
		if json.Unmarshal(b[i:j], &key) != nil {
			return false
		}
		i = objectSpanWS(b, j)
		if i >= len(b) || b[i] != ':' {
			return false
		}
		i = objectSpanWS(b, i+1)
		j = objectSpanValueEnd(b, i)
		if j <= i || j > len(b) || !visit(key, i, j) {
			return false
		}
		i = objectSpanWS(b, j)
		if i >= len(b) {
			return false
		}
		if b[i] == '}' {
			return objectSpanWS(b, i+1) == len(b)
		}
		if b[i] != ',' {
			return false
		}
		i = objectSpanWS(b, i+1)
	}
	return false
}

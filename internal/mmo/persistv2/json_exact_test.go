package persistv2

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestStrictJSONEscapedDuplicateAndSemanticEquality(t *testing.T) {
	if ValidateUniqueJSON([]byte("{\"\xff\":0,\"\\ufffd\":1}")) {
		t.Fatal("invalid UTF8 key normalizes to duplicate replacement")
	}
	if ValidateUniqueJSON([]byte(`{"\ud83d\ude00":0,"😀":1}`)) {
		t.Fatal("surrogate pair equals raw emoji key")
	}
	shallow := strings.Repeat("[", 256) + "0" + strings.Repeat("]", 256)
	deep := "[" + shallow + "]"
	if !ValidateUniqueJSON([]byte(shallow)) || ValidateUniqueJSON([]byte(deep)) {
		t.Fatal("depth bound mismatch")
	}

	for _, s := range []string{`{"x":1,"\u0078":2}`, `{"o":[{"x":1,"x":2}]}`, `{"\ud800":1,"\ufffd":2}`, `{"x":1} trailing`, `{"a":[1,]}`, `{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9,"a":10}`} {
		if ValidateUniqueJSON([]byte(s)) {
			t.Fatalf("accepted %s", s)
		}
	}
	for _, s := range []string{`{"x":[1,true,null,{"y":"\"\\\u0041"}]}`, `{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9,"j":10}`, ` [null, {}, [], -2.3e+20, "q"] `} {
		if !ValidateUniqueJSON([]byte(s)) {
			t.Fatalf("rejected %s", s)
		}
	}
	if !EqualJSON([]byte(`{"z":{"b":18446744073709551615,"a":"\u0041"},"a":[1,2]}`), []byte(`{ "a": [1, 2], "z": {"a":"A","b":18446744073709551615}}`)) {
		t.Fatal("semantic mismatch")
	}
	for _, pair := range [][2]string{{`{"x":1}`, `{"x":1.0}`}, {`{"x":18446744073709551615}`, `{"x":18446744073709551614}`}, {`{"x":null}`, `{}`}, {`{"x":[1,2]}`, `{"x":[2,1]}`}, {`{"x":1,"x":2}`, `{"x":2}`}} {
		if EqualJSON([]byte(pair[0]), []byte(pair[1])) {
			t.Fatalf("incorrect equality %v", pair)
		}
	}
}

// Independent reference uses encoding/json.Decoder's token walk rather than
// the optimized scanner. Differential fuzzing guards escaped-key handling and
// any missed duplicate in a valid nested object.
func FuzzUniqueJSONMatchesDecoder(f *testing.F) {
	for _, s := range []string{`{"a":[1,2]}`, `{"x":0,"\u0078":2}`, `[{"k":null},{"k":true}]`, `{"\ud800":0,"\ufffd":1}`, `{"x":"\\\""}`} {
		f.Add([]byte(s))
	}
	ref := func(raw []byte) bool {
		if len(raw) == 0 || len(raw) > MaxBytes {
			return false
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		var walk func(int) bool
		walk = func(depth int) bool {
			if depth > 256 {
				return false
			}
			t, e := d.Token()
			if e != nil {
				return false
			}
			switch t {
			case json.Delim('{'):
				seen := map[string]bool{}
				for d.More() {
					k, e := d.Token()
					s, ok := k.(string)
					if e != nil || !ok || seen[s] {
						return false
					}
					seen[s] = true
					if !walk(depth + 1) {
						return false
					}
				}
				t, e = d.Token()
				return e == nil && t == json.Delim('}')
			case json.Delim('['):
				for d.More() {
					if !walk(depth + 1) {
						return false
					}
				}
				t, e = d.Token()
				return e == nil && t == json.Delim(']')
			case json.Delim('}'), json.Delim(']'):
				return false
			default:
				return true
			}
		}
		if !walk(0) {
			return false
		}
		_, e := d.Token()
		return e == io.EOF
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		a, b := ValidateUniqueJSON(raw), ref(raw)
		if a != b {
			t.Fatalf("scanner=%v reference=%v raw=%q", a, b, raw)
		}
	})
}

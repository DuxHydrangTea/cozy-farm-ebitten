package protocol

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// Keep the pre-change implementation as the independent differential oracle.
func legacySnapshotResponseObject(b []byte, maxBytes int) bool {
	return maxBytes > 0 && maxBytes <= MaxSnapshotBytes && len(b) <= maxBytes &&
		utf8.Valid(b) && validEscapedSurrogates(b) && oneObject(b)
}

func snapshotNested(depth int) []byte {
	// Root object plus depth-1 nested arrays, leaf is a primitive.
	return []byte(`{"v":` + strings.Repeat("[", depth-1) + `0` + strings.Repeat("]", depth-1) + `}`)
}
func snapshotWide(duplicate string) []byte {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i < snapshotSmallKeys+3; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"key%d":%d`, i, i)
	}
	if duplicate != "" {
		b.WriteByte(',')
		b.WriteString(duplicate)
	}
	b.WriteByte('}')
	return []byte(b.String())
}

func TestSnapshotResponseScannerParity(t *testing.T) {
	tests := []struct {
		name string
		raw  []byte
		want bool
	}{
		{"empty", []byte(`{}`), true},
		{"whitespace", []byte(" \n\t{\"a\": [true,false,null,-0,1.2e+999999]}\r\n"), true},
		{"same key in siblings", []byte(`{"x":{"a":0},"y":{"a":1},"z":[{"a":2},{"a":3}]}`), true},
		{"different case", []byte(`{"a":1,"A":2}`), true},
		{"empty key", []byte(`{"":1}`), true},
		{"escaped quotes/slash", []byte(`{"a\"b":"\\","a/b":1,"a\\b":2}`), true},
		{"unicode", []byte(`{"ế":4,"\uD83D\uDE03":1,"\u0000":2}`), true},
		{"duplicate root", []byte(`{"a":1,"a":2}`), false},
		{"duplicate escaped", []byte(`{"a":1,"\u0061":2}`), false},
		{"duplicate escaped first", []byte(`{"\u0061":1,"a":2}`), false},
		{"duplicate two escapes", []byte(`{"a\/b":1,"a\u002fb":2}`), false},
		{"duplicate empty", []byte(`{"":1,"":2}`), false},
		{"duplicate nested", []byte(`{"a":[{"q":{"b":1,"b":2}}]}`), false},
		{"duplicate emoji", []byte(`{"😃":1,"\ud83d\ude03":2}`), false},
		{"duplicate accent", []byte(`{"ế":1,"\u1ebf":2}`), false},
		{"different normalization", []byte(`{"é":1,"e\u0301":2}`), true},
		{"invalid UTF8", []byte{'{', '"', 0xff, '"', ':', '0', '}'}, false},
		{"unpaired high", []byte(`{"x":"\uD800"}`), false},
		{"unpaired low key", []byte(`{"\uDC00":0}`), false},
		{"mispaired", []byte(`{"x":"\uD800\u0041"}`), false},
		{"escaped literal surrogate", []byte(`{"x":"\\uD800"}`), true},
		{"wrong root array", []byte(`[{}]`), false},
		{"wrong root scalar", []byte(`null`), false},
		{"trailing value", []byte(`{} {}`), false},
		{"trailing comma", []byte(`{"x":1,}`), false},
		{"leading zero", []byte(`{"x":01}`), false},
		{"incomplete object", []byte(`{"x":`), false},
		{"invalid escape", []byte(`{"x":"\q"}`), false},
		{"depth 32", snapshotNested(32), true},
		{"depth 33", snapshotNested(33), false},
		{"wide map", snapshotWide(""), true},
		{"wide duplicate small key", snapshotWide(`"key0":2`), false},
		{"wide duplicate escaped small key", snapshotWide(`"\u006bey0":2`), false},
		{"wide duplicate wide key", snapshotWide(fmt.Sprintf(`"key%d":9`, snapshotSmallKeys+2)), false},
		{"wide escaped wide key", snapshotWide(fmt.Sprintf(`"\u006bey%d":9`, snapshotSmallKeys+2)), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, max := range []int{0, -1, len(tt.raw) - 1, len(tt.raw), MaxSnapshotBytes, MaxSnapshotBytes + 1} {
				want := tt.want && max > 0 && max <= MaxSnapshotBytes && len(tt.raw) <= max
				old, new := legacySnapshotResponseObject(tt.raw, max), ValidResponseObject(tt.raw, max)
				if new != old || new != want {
					t.Fatalf("max=%d old=%v new=%v expected=%v", max, old, new, want)
				}
			}
		})
	}
	// Exact maximum boundary and oversized input, without copying it in output.
	raw := append([]byte(`{"x":"`), bytes.Repeat([]byte{'a'}, MaxSnapshotBytes-8)...)
	raw = append(raw, '"', '}')
	if len(raw) != MaxSnapshotBytes || !ValidResponseObject(raw, MaxSnapshotBytes) || !legacySnapshotResponseObject(raw, MaxSnapshotBytes) {
		t.Fatal("exact size boundary")
	}
	if ValidResponseObject(append(raw, ' '), MaxSnapshotBytes) {
		t.Fatal("oversized snapshot")
	}
}

func FuzzSnapshotResponseScannerEquivalent(f *testing.F) {
	for _, raw := range [][]byte{
		[]byte(`{}`), []byte(`{"a":[{"k":1},{"k":2}],"x":1e400}`), []byte(`{"x":1,"\u0078":2}`),
		[]byte(`{"😃":2,"\ud83d\ude03":3}`), []byte(`{"x":"\ud800"}`), []byte(`{"":0,"":1}`),
		[]byte{'{', '"', 0xff, '"', ':', '0', '}'}, snapshotNested(32), snapshotNested(33), snapshotWide(""), snapshotWide(`"\u006bey0":2`),
	} {
		f.Add(raw, 0)
		f.Add(raw, 1)
	}
	f.Fuzz(func(t *testing.T, b []byte, mode int) {
		if len(b) > MaxSnapshotBytes {
			return
		}
		max := MaxSnapshotBytes
		switch mode % 5 {
		case 1:
			max = len(b)
		case 2:
			max = len(b) - 1
		case 3:
			max = MaxSnapshotBytes + 1
		case 4:
			max = 0
		}
		if old, new := legacySnapshotResponseObject(b, max), ValidResponseObject(b, max); old != new {
			t.Fatalf("scanner divergence max=%d old=%v new=%v", max, old, new)
		}
	})
}

// Optional exact gameplay fixture, supplied privately to QA. It is never
// embedded, checked in or output by this benchmark. Same bytes for A and B.
func BenchmarkSnapshotResponseScannerPrivateFixture(b *testing.B) {
	path := os.Getenv("COZY_QA_PRIVATE_FARM")
	if path == "" {
		b.Skip("optional private QA fixture")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, test := range []struct {
		name string
		fn   func([]byte, int) bool
	}{{"legacy", legacySnapshotResponseObject}, {"span", ValidResponseObject}} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for range b.N {
				if !test.fn(raw, MaxSnapshotBytes) {
					b.Fatal("invalid authorized fixture")
				}
			}
		})
	}
}

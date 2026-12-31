package tilemap

import (
	"image"
	"strings"
	"testing"
)

const sampleJSON = `{"width":2,"height":1,"size":8,"chunk":4,"layers":[{"name":"a","data":[0,2]}]}`

func TestImport(t *testing.T) {
	s := sampleSet()
	tiled := `{"orientation":"orthogonal","tilewidth":8,"tileheight":8,"width":2,"height":1,"layers":[{"type":"tilelayer","width":2,"height":1,"name":"a","data":[0,45]}]}`
	ld := `{"pxWid":16,"pxHei":8,"layerInstances":[{"__type":"Tiles","__identifier":"b","__tilesetDefUid":5,"__gridSize":8,"__cWid":2,"__cHei":1},{"__type":"AutoLayer","__identifier":"a","__tilesetDefUid":5,"__gridSize":8,"__cWid":2,"__cHei":1,"autoLayerTiles":[{"px":[8,0],"t":0}]}]}`
	check := func(m *Map, err error) {
		if err != nil || m.layers[0].Name() != "a" || !m.Solid(image.Pt(1, 0)) || m.Solid(image.Point{}) {
			t.Fatal(err)
		}
	}
	check(DecodeJSON([]byte(sampleJSON), s))
	gids := map[uint32]ID{45: 2}
	check(DecodeTiled([]byte(tiled), s, 4, gids))
	ids := map[LDKey]ID{{5, 0}: 2}
	check(DecodeLDtk([]byte(ld), s, 4, ids))
	bad := func(m *Map, err error) {
		if err == nil || m != nil {
			t.Fatal("partial import")
		}
	}
	for _, v := range []string{"{", strings.Replace(sampleJSON, "0,2", "2", 1), strings.Replace(sampleJSON, "0,2", "2,3", 1)} {
		bad(DecodeJSON([]byte(v), s))
	}
	bad(DecodeTiled([]byte(tiled), s, 4, nil))
	bad(DecodeTiled([]byte(strings.Replace(tiled, "45", "2147483693", 1)), s, 4, gids))
	bad(DecodeLDtk([]byte(strings.Replace(ld, "8,0", "7,0", 1)), s, 4, ids))
}

func BenchmarkE18(b *testing.B) {
	s := sampleSet()
	data := []byte(sampleJSON)
	for b.Loop() {
		if _, err := DecodeJSON(data, s); err != nil {
			b.Fatal(err)
		}
	}
}

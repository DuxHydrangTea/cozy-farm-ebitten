package rivercontent

import (
	"encoding/json"
	"testing"
)

func TestInteriorCatalogAuthoredContract(t *testing.T) {
	p, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	d := p.Interior
	if d == nil || d.Room == nil || len(d.Room.Decor) != 7 || len(d.Room.Starter) != 1 || d.Room.Starter[0].Decor != "interior.bed" {
		t.Fatal("shipped interior contract")
	}
	if d.Room.Floor.Source != [4]int{32, 0, 32, 32} || d.Room.Door != [2]int{96, 132} {
		t.Fatal("floor/door registration")
	}
	for _, tc := range []struct {
		name string
		edit func(*InteriorDocument)
	}{
		{"atlas overflow", func(q *InteriorDocument) { q.Room.Decor[0].Art.Source[0] = 99999 }},
		{"reversed foot", func(q *InteriorDocument) { q.Room.Decor[0].Foot = [4]int{6, 4, -6, -4} }},
		{"non-native step", func(q *InteriorDocument) { q.Room.Decor[0].Step = 2 }},
		{"wall in walking floor", func(q *InteriorDocument) { q.Room.Walls[0].At = [2]int{32, 64} }},
		{"duplicate decor", func(q *InteriorDocument) { q.Room.Decor[1].ID = q.Room.Decor[0].ID }},
		{"door blocked starter", func(q *InteriorDocument) { q.Room.Starter[0].At = [2]int{96, 128} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			var q InteriorDocument
			if err = json.Unmarshal(data, &q); err != nil {
				t.Fatal(err)
			}
			tc.edit(&q)
			if err = validateInterior(&q, p.Terrain.PlayerSole); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
}

package river

import "testing"

func TestStarterYard(t *testing.T) {
	s := New()
	if len(s.Fields) != 12 || s.SelectedCrop != CropWheat {
		t.Fatal("starter field")
	}
	for row := 59; row <= 61; row++ {
		for col := 94; col <= 97; col++ {
			p := At(row, col)
			if !s.CanCultivate(p) || s.Use(Sow, p, At(0, 1), 0) != 1 {
				t.Fatal("not ready to plant", p)
			}
		}
	}
	if !s.Fields[Locate(s.Player).Add(0, 1).ID()].Planted {
		t.Fatal("first plot out of reach")
	}
	pens := map[Kind]int{}
	ids := map[int]bool{}
	for i, o := range s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		s.Player = o.Door().Center()
		if !s.Fits(s.Player) || s.Nearby(o.Door()) != i {
			t.Fatal(o.Kind, "entrance")
		}
		pens[o.Kind]++
		for _, animal := range o.Herd {
			if animal.ID <= 0 || ids[animal.ID] || animal.ID > s.NextAnimal {
				t.Fatal("animal ID", animal.ID)
			}
			ids[animal.ID] = true
		}
	}
	if pens[Barn] != 1 || pens[Coop] != 1 || len(ids) != 3 {
		t.Fatal(pens, ids)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

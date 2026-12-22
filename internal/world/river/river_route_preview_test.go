package river

import "testing"

func BenchmarkRiverPlacePreview(b *testing.B) {
	for _, name := range []string{"valid", "sealed-door", "moving-house"} {
		b.Run(name, func(b *testing.B) {
			s := New()
			o, moving, valid := Object{Kind: Fence, Foot: At(55, 92)}, -1, true
			switch name {
			case "sealed-door":
				for _, c := range []int{91, 93} {
					if msg := s.Place(Object{Kind: Fence, Foot: At(50, c)}, -1, true); msg != "" {
						b.Fatal(msg)
					}
				}
				o.Foot = At(51, 92)
				valid = false
			case "moving-house":
				o, moving = Object{Kind: House, Foot: At(48, 94)}, 0
			}
			msg := s.Place(o, moving, false)
			if (msg == "") != valid {
				b.Fatalf("unusable fixture: %s", msg)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if got := s.Place(o, moving, false); got != msg {
					b.Fatal(got)
				}
			}
		})
	}
}

// Placement validation must reject blocking the first affected building,
// restore preview occupancy, and allow duplicate goals to be reached once.
func TestRiverPreviewRouteGoals(t *testing.T) {
	s := New()
	house, shed := s.Objects[0], s.Objects[1]
	if msg := s.Routes(); msg != "" {
		t.Fatal(msg)
	}
	s.Player = house.Door().Center()
	if msg := s.Routes(); msg != "" {
		t.Fatalf("starting on a goal: %s", msg)
	}
	s.Objects = append(s.Objects, house)
	if msg := s.Routes(); msg != "" {
		t.Fatalf("shared reachable door: %s", msg)
	}
	s.Objects = s.Objects[:len(s.Objects)-1]
	s.Player = StarterPosition().Center()
	if message := s.Place(Object{Kind: Fence, Foot: shed.Door()}, -1, false); message != "Chặn lối vào: "+Catalog[Shed].Name || s.Index(shed.Door()) >= 0 {
		t.Fatal("preview failed to reject a blocked entrance without changing occupancy:", message)
	}

	// Deliberately inject blocked tiles; committed Place would reject them.
	for _, o := range []Object{shed, house} {
		i := len(s.Objects)
		s.Objects = append(s.Objects, Object{Kind: Fence, Foot: o.Door()})
		s.mark(i)
	}
	if message := s.Routes(); message != "Chặn lối vào: "+Catalog[House].Name {
		t.Fatalf("wrong blocked entrance or ordering: %s", message)
	}
	s.Player = shed.Door().Center()
	if msg := s.Routes(); msg != "Vị trí này sẽ làm bạn bị kẹt" {
		t.Fatalf("player collision must take precedence: %s", msg)
	}
}

func TestRiverPreviewRouteInvalidSecondaryDoor(t *testing.T) {
	s := New()
	s.Objects = append(s.Objects, Object{Kind: Barn, Foot: At(Rows-1, 77)})
	if msg := s.Routes(); msg != "Chặn lối vào: "+Catalog[Barn].Name {
		t.Fatalf("invalid door must not be treated as reached: %s", msg)
	}
}

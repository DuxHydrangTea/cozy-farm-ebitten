package river

// New farms only. These are regular, removable objects in the same spatial
// index as player construction. Keep the entrances and the crop approach open.
func (s *State) dressYard(add func(Kind, int, int)) {
	for _, p := range []Cell{{49, 88}, {49, 96}, {51, 84}, {51, 86}, {50, 106}, {54, 88}, {54, 96}} {
		add(Planter, p.Row, p.Col)
	}
	add(Barrel, 51, 104)
	add(Hay, 52, 105)
	add(Hay, 51, 105)
	add(Scarecrow, 60, 100)
	// Rest stops face the path. Leave both landing tiles and the dock open.
	for _, p := range []Cell{{54, 61}, {54, 117}, {54, 163}, {92, 133}, {32, 50}} {
		add(Sign, p.Row, p.Col)
	}
	for _, p := range []Cell{{92, 141}, {97, 141}, {54, 166}, {54, 174}, {32, 44}} {
		add(Lamp, p.Row, p.Col)
	}
	add(Bench, 92, 139)
	add(Bench, 32, 46)
	add(Picnic, 62, 86)
	add(Barrel, 59, 85)
	add(Planter, 61, 89)
	for _, col := range []int{85, 86, 88, 89} {
		add(Fence, 63, col)
	}
	add(Picnic, 90, 134)
	add(Picnic, 39, 53)
	add(Barrel, 96, 140)
	add(Planter, 92, 137)
	for _, c := range []int{138, 139, 140} {
		add(Fence, 97, c)
	}
	for _, c := range []int{44, 45, 46, 47, 48} {
		add(Fence, 31, c)
	}
	for _, line := range [][3]int{{48, 82, 85}, {47, 100, 102}, {53, 79, 82}, {53, 103, 106}, {62, 94, 96}, {62, 98, 100}} {
		for c := line[1]; c <= line[2]; c++ {
			if s.Index(At(line[0], c)) < 0 {
				add(Fence, line[0], c)
			}
		}
	}
	for _, p := range []Cell{{50, 87}, {50, 88}, {50, 89}, {50, 95}, {51, 87}, {51, 88}, {53, 83}, {54, 87}, {54, 89}, {54, 95}, {54, 97}, {59, 100}, {61, 100}, {62, 93}, {62, 101}} {
		if s.Index(p) < 0 {
			add(Bloom, p.Row, p.Col)
		}
	}
}
func (s *State) clearSite(p Cell, k Kind) bool {
	tree := k >= Oak && k <= Spruce
	for dr := -4; dr <= 2; dr++ {
		for dc := -2; dc <= 2; dc++ {
			q := p.Add(dr, dc)
			if !q.Valid() {
				continue
			}
			t := Land(q)
			if t == Dock || t == Bridge || t == Road && abs(dr) <= 1 && abs(dc) <= 1 {
				return false
			}
			if tree && dr <= 0 && (t == Road || t == Falls || t == Water) && abs(dc) <= 1 {
				return false
			}
			if i := s.Index(q); i >= 0 {
				other := s.Objects[i].Kind
				if !other.Natural() && abs(dc) <= 1 {
					return false
				}
				if tree && other >= Oak && other <= Spruce && sq(dr)+sq(dc) < 9 {
					return false
				}
				if k == Rock && other == Rock {
					return false
				}
			}
		}
	}
	return true
}

// Buildable keeps the save-format IDs stable and excludes wild resources and legacy path stock.
var Buildable = []Kind{Barn, Coop, Glass, Mill, Windmill, Stall, Fence, Gate, Bloom, Bench, Lamp, Barrel, Planter, Hay, Scarecrow, Sign, Picnic, Silo, Shed, Hive}

// Waypoints define the centerline only. The autotiler joins the shoulders,
// bends, landings and intersections. No new land is made impassable.
var trails = func() (out [Size]bool) {
	trail := func(points ...Cell) {
		for i, b := range points[1:] {
			a := points[i]
			dr, dc := b.Row-a.Row, b.Col-a.Col
			length := max(abs(dr), abs(dc))
			for j := 0; j <= length; j++ {
				p := a.Add(dr*j/length, dc*j/length)
				for y := -1; y <= 1; y++ {
					for x := -1; x <= 1; x++ {
						q := p.Add(y, x)
						if q.Valid() {
							out[q.ID()] = true
						}
					}
				}
			}
		}
	}
	// Orchard walk, lake loop and a winding approach to the jetty.
	trail(At(56, 40), At(46, 40), At(42, 44), At(35, 44), At(35, 56), At(39, 60), At(48, 60), At(52, 64), At(56, 64))
	trail(At(56, 120), At(64, 120), At(70, 114), At(78, 114), At(83, 119), At(83, 125), At(89, 131), At(94, 131), At(94, 141))
	trail(At(78, 92), At(78, 99), At(75, 102), At(75, 108), At(78, 111), At(78, 114))
	return out
}()

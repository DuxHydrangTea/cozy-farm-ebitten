package rivercontent

import (
	"fmt"
	"image"
)

// Life is a read-only, optional companion to the layout; the array order is
// not used to determine movement priority or who owns a counter.
type TownLifeDocument struct {
	Rigs            []TownRig  `json:"rigs,omitempty"`
	Looks           []TownLook `json:"looks,omitempty"`
	residentIndices []int
	Version         int           `json:"version"`
	Routines        []TownRoutine `json:"routines"`
}
type TownRoutine struct {
	Look       string           `json:"look,omitempty"`
	District   string           `json:"district,omitempty"`
	Work       []TownWork       `json:"work,omitempty"`
	Night      *TownNightOutfit `json:"night,omitempty"`
	ResidentID string           `json:"resident_id"`
	Role       string           `json:"role"` // merchant or ambient, never changes shop capabilities
	Facing     string           `json:"facing"`
	Lines      []string         `json:"lines"`
	Walk       *TownWalk        `json:"walk,omitempty"`
}
type TownWalk struct {
	Open   int             `json:"start_minute"`
	Close  int             `json:"end_minute"`
	Slot   int             `json:"slot"` // 0,1,2: up to two moving residents in any slot
	Retire bool            `json:"retire_at_home,omitempty"`
	Stops  [][2]int        `json:"stops"` // offsets from home in cells; home is implicit at both ends
	Phases []TownWalkPhase `json:"phases,omitempty"`
}

const (
	TownLifeMaxActors    = 24
	TownLifeCycleMinutes = 9
	TownLifeSlotMinutes  = 3
	TownLifeMaxLeg       = 12
)

// Bound both untrusted JSON endpoints before subtracting or multiplying.
// An extreme signed integer pair can otherwise wrap to a small positive window.
func validTownMinuteWindow(start, end, minDuration int) bool {
	return start >= 0 && start <= 1440 && end >= 0 && end <= 1440 && end >= start && end-start >= minDuration
}

func (d *TownLifeDocument) Passive(id string) bool {
	for _, p := range d.Routines {
		if p.ResidentID == id {
			return p.Role == "ambient"
		}
	}
	return false
}
func validateTownLife(d *TownLifeDocument, t *TownSpec, sole SoleSpec) error {
	if err := validateTownCast(d, t); err != nil {
		return err
	}
	if d.Version != 1 || len(d.Routines) > TownLifeMaxActors {
		return fmt.Errorf("life: expected version 1 and at most %d routines", TownLifeMaxActors)
	}
	if len(d.Routines) == 0 {
		return nil
	} // genuinely old authored town: use the existing static characters, no synthesized routes
	if len(d.Routines) != len(t.Residents) {
		return fmt.Errorf("life: configure every resident, without hidden characters or phantom interaction targets")
	}
	residents := map[string]TownResident{}
	services := map[string]string{}
	reserved := map[[2]int]bool{t.Portal.TownCell: true, t.Portal.TownArrival: true}
	observations := map[[2]int]bool{}
	for _, v := range t.Fixtures {
		services[v.ID] = v.Service
		if v.ID == "garden-butterfly" {
			observations[v.Cell] = true
		}
		if v.Approach != nil {
			reserved[*v.Approach] = true
		}
	}
	for _, p := range t.Residents {
		residents[p.ID] = p
	}
	bounds := image.Rect(0, 0, t.Cols*16, t.Rows*16)
	var solids []image.Rectangle
	t.CollisionRects(func(r image.Rectangle) bool { solids = append(solids, r); return true })
	t.WaterBounds(func(r image.Rectangle) bool { solids = append(solids, r); return true })
	free := func(a, b [2]int) bool {
		p, q := townPoint(a), townPoint(b)
		rect := image.Rect(min(p.X, q.X)+sole.Left, min(p.Y, q.Y)+sole.Top, max(p.X, q.X)+sole.Right+1, max(p.Y, q.Y)+sole.Bottom+1)
		if !rect.In(bounds) {
			return false
		}
		for _, v := range solids {
			if v.Overlaps(rect) {
				return false
			}
		}
		return true
	}
	seen := map[string]bool{}
	staff := map[string]bool{}
	slots := map[string][3]int{}
	d.residentIndices = make([]int, len(d.Routines))
	for i, r := range d.Routines {
		bad := func(why string) error { return fmt.Errorf("routines[%d] (%s): %s", i, r.ResidentID, why) }
		person, ok := residents[r.ResidentID]
		if !ok || seen[r.ResidentID] {
			return bad("unknown or duplicate resident_id")
		}
		seen[r.ResidentID] = true
		for j := range t.Residents {
			if t.Residents[j].ID == r.ResidentID {
				d.residentIndices[i] = j
				break
			}
		}
		switch r.Facing {
		case "south", "east", "west", "north":
		default:
			return bad("unknown idle facing")
		}
		if len(r.Lines) < 1 || len(r.Lines) > 6 {
			return bad("provide 1..6 short lines")
		}
		for _, line := range r.Lines {
			if !townText(line, 54) {
				return bad("speech must be short plain text (at most 54 runes)")
			}
		}
		if r.Role == "merchant" {
			service := services[person.Venue]
			if (service != "seed_shop" && service != "produce_market") || r.Walk != nil || staff[service] {
				return bad("merchant must stay at one unique trade venue")
			}
			staff[service] = true
			continue
		}
		if r.Role != "ambient" || r.Walk == nil {
			return bad("ambient role requires a walk; merchant role cannot roam")
		}
		w := r.Walk
		if w.Slot < 0 || w.Slot >= 3 {
			return bad("invalid movement slot")
		}
		if r.District != "" && !validID(r.District) {
			return bad("invalid walking district")
		}
		group := slots[r.District]
		group[w.Slot]++
		slots[r.District] = group
		if len(slots) > 4 {
			return bad("at most four walking districts")
		}
		if group[w.Slot] > 2 {
			return bad("at most two residents may use one movement slot")
		}
		if len(w.Stops) < 1 || len(w.Stops) > 15 || !validTownMinuteWindow(w.Open, w.Close, 90) {
			return bad("expected 1..15 stops and a daytime shift of at least 90 minutes")
		}
		if reserved[person.Cell] {
			return bad("home occupies a portal or public counter")
		}
		validateRoute := func(stops [][2]int, maxLeg int, phased bool) error {
			a := person.Cell
			for leg := 0; leg <= len(stops); leg++ {
				b := person.Cell
				if leg < len(stops) {
					off := stops[leg]
					if off[0] < -64 || off[0] > 64 || off[1] < -64 || off[1] > 64 {
						return bad("stop outside map")
					}
					b = [2]int{person.Cell[0] + off[0], person.Cell[1] + off[1]}
				}
				drow, dcol := b[0]-a[0], b[1]-a[1]
				distance := max(drow, -drow) + max(dcol, -dcol)
				if drow != 0 && dcol != 0 || distance < 1 || distance > maxLeg || !townIn(b, t.Rows, t.Cols) {
					return bad(fmt.Sprintf("each walk leg must be axis-aligned and 1..%d native cells", maxLeg))
				}
				if !free(a, b) {
					return bad(fmt.Sprintf("swept feet intersect scenery on leg %v to %v", a, b))
				}
				for k := 1; k <= distance; k++ {
					p := [2]int{a[0] + drow*k/distance, a[1] + dcol*k/distance}
					if reserved[p] {
						return bad(fmt.Sprintf("walk crosses public counter or portal at %v", p))
					}
					if phased && (observations[p] || overlapsTownFishing(image.Rect(p[1]*16, p[0]*16, (p[1]+1)*16, (p[0]+1)*16), t)) {
						return bad(fmt.Sprintf("phase crosses protected observation or fishing cell at %v", p))
					}
				}
				a = b
			}
			return nil
		}
		if err := validateRoute(w.Stops, TownLifeMaxLeg, false); err != nil {
			return err
		}
		if err := validatePhases(w, r.Work, person.Cell, validateRoute); err != nil {
			return bad(err.Error())
		}
	}
	if !staff["seed_shop"] || !staff["produce_market"] {
		return fmt.Errorf("life: both live counters require their own stationed merchant")
	}
	return nil
}

func (d *TownLifeDocument) ResidentIndex(i int) int { return d.residentIndices[i] }

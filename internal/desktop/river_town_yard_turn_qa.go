package desktop

import (
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"strings"
)

// An actual public play-mode vantage and a real clock sample. No changes to
// actor position/pose/visibility. Sample neighboring ticks to prove direction.
func (g *riverGame) prepareYardTurnQA(spec string) error {
	id, heading, ok := strings.Cut(spec, ":")
	if !ok {
		return fmt.Errorf("use town-yard-turn:<actor>:east|west|north|south|idle-north|idle-south")
	}
	vantage := ""
	switch id {
	case "garden-pollinator":
		vantage = "town-yard-apiary"
	case "west-ewe", "west-pig":
		vantage = "town-yard-paddock"
	case "courtyard-hen", "courtyard-rooster", "yard-duck", "yard-goose":
		vantage = "town-yard-birds"
	default:
		return fmt.Errorf("unknown QA yard actor %q", id)
	}
	if _, err := g.prepareTownStreetQA(vantage); err != nil {
		return err
	}
	base := g.s.Minutes / r.Day * r.Day
	const stride = r.TownLifeTicksPerMinute
	poseAt := func(tick int) (r.YardPose, bool) {
		g.s.Minutes = base + tick/stride
		g.frame = tick % stride
		f := g.s.TownAnimals(g.frame)
		for _, p := range f.Poses[:f.Count] {
			if p.ID == id {
				return p, true
			}
		}
		return r.YardPose{}, false
	}
	for tick := 11 * 60 * stride; tick < 12*60*stride; tick += 3 {
		prev, ok0 := poseAt(tick - 1)
		p, ok := poseAt(tick)
		if !ok0 || !ok {
			continue
		}
		l := c.Active().TownAnimals.Looks[p.Look]
		dx, dy := p.X-prev.X, p.Y-prev.Y
		match := false
		switch heading {
		case "east":
			match = p.Moving && dx > 0
		case "west":
			match = p.Moving && dx < 0
		case "north":
			match = p.Moving && dy < 0
		case "south":
			match = p.Moving && dy > 0
		case "idle-north":
			match = !p.Moving && p.Clip == l.NorthIdle
		case "idle-south":
			match = !p.Moving && p.Clip == l.SouthIdle
		default:
			return fmt.Errorf("unsupported yard heading %q", heading)
		}
		if !match || p.Column != 1 {
			continue
		}
		fmt.Printf("PASS: town-yard-turn %s %s tick=%d delta=(%.4f,%.4f) anchor=(%.2f,%.2f) native=%s clip=%s row=%d column=%d flip=%t moving=%t\n", id, heading, tick, dx, dy, p.X, p.Y, l.NativeSide, p.Clip, l.Clips[p.Clip].Row, p.Column, p.Flip, p.Moving)
		return nil
	}
	return fmt.Errorf("no actual daytime pose %s for %s", heading, id)
}

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

// Headless input replay using the ordinary fixed-tick tool and rendering paths.
// Called only by a fresh --river-debug farm (no profile path).
func (g *riverGame) prepareSoilContactQA(scene string) error {
	s := g.s
	p := r.At(59, 95)
	s.Minutes = 720
	s.Player = r.At(58, 95).Center()
	g.tool, g.dir, g.aim = r.Hoe, r.At(1, 0), p
	delete(s.Fields, p.ID())
	impact := poseTicks
	switch scene {
	case "feel-hoe-before", "feel-hoe-hit", "feel-hoe-settled":
	case "feel-water-before", "feel-water-hit", "feel-water-empty", "feel-water-cancel", "feel-water-mixed":
		g.tool = r.Pour
		s.Fields[p.ID()] = r.Plot{Moist: 0}
		s.Can = 3
		impact = 2 * poseTicks
		if scene == "feel-water-empty" {
			s.Can = 0
		}
		if scene == "feel-water-mixed" {
			s.Level, s.Can = 2, 2
			// Fixture includes a full and a bare plot; the others share only two charges.
			s.Fields[p.Add(0, -1).ID()] = r.Plot{Moist: 100}
			s.Fields[p.Add(0, 1).ID()] = r.Plot{Bare: true}
			g.held = 55
		}
	default:
		return fmt.Errorf("unknown soil contact scene %s", scene)
	}
	step := func(in riverInput) error { return g.stepRiver(in, 0, 0, false) }
	if err := step(riverInput{use: true}); err != nil {
		return err
	}
	if scene == "feel-water-empty" {
		if g.swing != nil || g.notice == 0 || len(g.effects) != 0 || s.Fields[p.ID()].Moist != 0 || s.Can != 0 {
			return fmt.Errorf("dry can changed the farm")
		}
		return nil
	}
	if g.swing == nil {
		return fmt.Errorf("input did not arm a swing")
	}
	if scene == "feel-water-cancel" {
		if err := step(riverInput{cancel: true}); err != nil {
			return err
		}
		if g.swing != nil || len(g.effects) != 0 || s.Can != 3 || s.Fields[p.ID()].Moist != 0 {
			return fmt.Errorf("cancelled pour spent water")
		}
		return nil
	}
	for i := 1; i < impact; i++ {
		if err := step(riverInput{}); err != nil {
			return err
		}
		if len(g.effects) != 0 {
			return fmt.Errorf("early soil feedback")
		}
	}
	if scene == "feel-hoe-before" || scene == "feel-water-before" {
		return nil
	}
	if err := step(riverInput{}); err != nil {
		return err
	}
	if scene == "feel-water-mixed" {
		if len(g.effects) != 2 || s.Can != 0 {
			return fmt.Errorf("charged tool spent/emitted wrong count")
		}
	} else if len(g.effects) != 1 || g.effects[0].cell != p || g.effects[0].age != 0 {
		return fmt.Errorf("missing contact at impact")
	}
	if scene == "feel-hoe-settled" {
		for range riverContactTicks {
			if err := step(riverInput{}); err != nil {
				return err
			}
		}
	}
	return nil
}

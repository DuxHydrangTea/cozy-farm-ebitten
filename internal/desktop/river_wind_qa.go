package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"strings"
)

func (g *riverGame) windView(town bool) error {
	s := g.s
	var emitter string
	var wx, wy int
	if !town {
		if err := g.prepareFootWalk(false); err != nil {
			return err
		}
		first := r.Locate(s.Player).Add(0, 1)
		q := first.Add(-1, 8)
		if err := s.SpawnContent("tree.oak", q); err != nil {
			return err
		}
		g.s.Player = first.Add(0, 7).Center()
		g.s.Player.Y += 4
		g.follow.reset(s.Player)
		o := s.Objects[s.Index(q)]
		tr := o.TreeGround()
		im := g.art[tr.Key]
		v := o.Anchor()
		sp := r.ObjectSpecFor(o.Kind)
		emitter = tr.Key
		wx = int(v.X) + sp.DrawShift[0] + tr.DrawDX - im.Bounds().Dx()/2
		wy = int(v.Y) + 8 + sp.DrawShift[1] + tr.DrawDY - im.Bounds().Dy()
	} else {
		if err := g.prepareTownQA("town-square"); err != nil {
			return err
		}
		var found bool
		for _, f := range rc.Active().Town.Fixtures {
			if f.ID != "oak-east" {
				continue
			}
			cell := townPt(f.Cell)
			for _, d := range [][2]int{{1, -1}, {2, -1}, {1, -2}, {2, 0}} {
				if err := g.townQAWalk(cell.Add(d[0], d[1])); err == nil {
					found = true
					break
				}
			}
			im, shift := g.townFrame(f.Sprite)
			v := cell.Center()
			emitter = f.Sprite
			wx = int(v.X) + shift.X - im.Bounds().Dx()/2
			wy = int(v.Y) + shift.Y + 8 - im.Bounds().Dy()
			break
		}
		if !found {
			return fmt.Errorf("wind QA: could not approach public town tree")
		}
	}
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 600
	g.aim = r.At(-10, -10)
	g.msg = ""
	g.notice = 0
	// Select a genuine point on the configured deterministic emission schedule;
	// do not manufacture leaves, change wind strength or accelerate playback.
	if g.wind.cfg != nil {
		interval := g.wind.cfg.Leaves.Interval
		if g.wind.reg[emitter].leaf != "" {
			g.frame = (interval - int(windSeed(wx+7, wy+11)%uint32(interval)) + 22) % interval
		}
	}
	return nil
}
func (g *riverGame) prepareWindQA(name string) (bool, error) {
	f8 := strings.HasSuffix(name, "-f8")
	name = strings.TrimSuffix(name, "-f8")
	off := strings.HasSuffix(name, "-off")
	name = strings.TrimSuffix(name, "-off")
	if name != "wind-field" && name != "wind-town" {
		return false, nil
	}
	err := g.windView(name == "wind-town")
	g.wind.mute = off
	g.debugCollision = f8
	return true, err
}
func (g *riverGame) windWalkTick(i int, town bool) error {
	var in riverInput
	if !town {
		if i >= 90 && i < 180 {
			in.dx = .42
		} else if i >= 215 && i < 300 {
			in.dx = -.42
		}
	} else {
		if i >= 110 && i < 145 {
			in.dx = -.42
		} else if i >= 175 && i < 210 {
			in.dx = .42
		}
	}
	g.footBrush.advance(g.s)
	g.advanceRiverInputFrame(&in)
	err := g.stepRiver(in, -1, -1, false)
	g.aim = r.At(-10, -10)
	g.inspectMouse = false
	return err
}

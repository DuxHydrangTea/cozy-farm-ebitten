package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"math"
)

var woodScenes = map[string]int{"wood-before": 15, "wood-hit": 106, "wood-fallen": 238, "wood-after": 560}

// Only disposable native QA calls this. Site selection refuses existing plots,
// solids or water; real species and the normal swing/player update are used.
func (g *riverGame) prepareWoodWalk() (r.Cell, error) {
	s := g.s
	for row := 50; row < 75; row++ {
		for col := 68; col < 100; col++ {
			q := r.At(row, col)
			ok := true
			for dr := -1; dr <= 4 && ok; dr++ {
				for dc := -1; dc <= 4; dc++ {
					p := q.Add(dr, dc)
					_, plot := s.Fields[p.ID()]
					if !p.Valid() || r.Land(p) != r.Grass || s.Index(p) >= 0 || plot || !s.Fits(p.Center()) {
						ok = false
						break
					}
				}
			}
			if !ok {
				continue
			}
			if err := s.SpawnContent("tree.oak", q); err != nil {
				continue
			}
			small := q.Add(0, 3)
			if err := s.SpawnContent("tree.oak-young", small); err != nil {
				s.Remove(s.Index(q))
				continue
			}
			s.Player = q.Center().Add(world.Vec{Y: 25})
			s.Minutes, s.Phase, s.Remaining = 720, 0, 1800
			g.follow.reset(s.Player)
			g.dir = r.At(-1, 0)
			g.tool = r.Clear
			g.aim = q
			g.pointer = true
			return q, nil
		}
	}
	return r.Cell{}, fmt.Errorf("no suitable wood QA clearing")
}
func (g *riverGame) woodWalkTick(t int, q r.Cell) error {
	s := g.s
	target := q
	if t >= 355 {
		target = q.Add(0, 3)
	}
	cam := g.cameraPixels()
	v := target.Center()
	mx, my := int(v.X)*2-cam.x, int(v.Y)*2-cam.y
	var in riverInput
	in.use = t == 35 || t == 100 || t == 165 || t == 415
	steer := func(p world.Vec) {
		d := p.Sub(s.Player)
		in.dx = math.Max(-1, math.Min(1, d.X/5))
		in.dy = math.Max(-1, math.Min(1, d.Y/5))
	}
	switch {
	case t >= 187 && t < 245:
		steer(q.Center().Add(world.Vec{Y: 53}))
	case t >= 275 && t < 350:
		steer(q.Center().Add(world.Vec{Y: 1}))
	case t >= 355 && t < 414:
		steer(target.Center().Add(world.Vec{Y: 20}))
	case t >= 445 && t < 520:
		steer(target.Center().Add(world.Vec{Y: 1}))
	}
	g.advanceRiverInputFrame(&in)
	if err := g.stepRiver(in, mx, my, false); err != nil {
		return err
	}
	idx := s.Index(q)
	ok := true
	switch t {
	case 40:
		ok = idx >= 0 && s.Objects[idx].ChopDamage == 1 && s.Wood == 12
	case 105:
		ok = idx >= 0 && s.Objects[idx].ChopDamage == 2 && s.Wood == 12
	case 173, 238:
		ok = idx < 0 && len(s.WoodDrops) == 2 && s.Wood == 12
	case 345:
		ok = len(s.WoodDrops) == 0 && s.Wood == 14
	case 422:
		ok = s.Index(target) < 0 && len(s.WoodDrops) == 1 && s.Wood == 14
	case 545:
		ok = len(s.WoodDrops) == 0 && s.Wood == 15
	}
	if !ok {
		return fmt.Errorf("wood native tick %d: big_idx=%d small_idx=%d drops=%d wood=%d player=%+v aim=%+v", t, idx, s.Index(q.Add(0, 3)), len(s.WoodDrops), s.Wood, s.Player, g.aim)
	}
	return nil
}

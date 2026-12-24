package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// QA renders exact moments found by replaying normal animal clock updates.
// Only a disposable camera vantage/time is prepared, never synthetic sprites
// or a forced face. The two sides use the same pen or lake actor.
func (g *riverGame) prepareRiverAnimalHeadingQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "farm-animal-turn:") {
		return false, nil
	}
	f := strings.Split(scene, ":")
	if len(f) != 3 {
		return true, fmt.Errorf("animal turn: expected cow|hen|duck:east|west")
	}
	want := farm.East
	if f[2] == "west" {
		want = farm.West
	} else if f[2] != "east" {
		return true, fmt.Errorf("unknown heading %q", f[2])
	}
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 1000
	g.frame = 0
	var pose func() (world.Vec, animalart.Motion)
	var aim r.Cell
	switch f[1] {
	case "duck":
		aim = r.At(94, 141)
		pose = func() (world.Vec, animalart.Motion) { return riverLakeDuckPose(0, g.frame) }
	case "cow", "hen":
		kind := r.Barn
		if f[1] == "hen" {
			kind = r.Coop
		}
		for _, o := range g.s.Objects {
			if o.Kind == kind && len(o.Herd) > 0 {
				aim = o.Door()
				pen := o
				pose = func() (world.Vec, animalart.Motion) { return g.riverPenAnimalPose(pen, 0) }
				break
			}
		}
	default:
		return true, fmt.Errorf("unknown animal %q", f[1])
	}
	if pose == nil || !g.s.Fits(aim.Center()) {
		return true, fmt.Errorf("animal viewpoint unavailable")
	}
	g.s.Player = aim.Center()
	g.follow.reset(g.s.Player)
	g.aim = r.At(-1, -1)
	g.updateRiverAnimalHeadings()
	prev, _ := pose()
	reversed := false
	for range 1600 {
		g.advanceRiverFrame()
		cur, m := pose()
		if m.Moving {
			if m.Facing != want {
				reversed = true
			}
			// Show a genuine stride, not a zero-displacement turnaround.
			dx := cur.X - prev.X
			if reversed && m.Facing == want && ((want == farm.East && dx > .018) || (want == farm.West && dx < -.018)) {
				fmt.Printf("PASS: %s live reversal at frame %d, deltaX=%+.5f, actual position=(%.2f,%.2f), camera=%+v\n", scene, g.frame, dx, cur.X, cur.Y, g.cameraPixels())
				return true, nil
			}
		}
		prev = cur
	}
	return true, fmt.Errorf("live actor never reversed toward %s", f[2])
}

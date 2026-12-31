package cozykit_test

import (
	"cozyfarm.local/golang/pkg/cozykit/animation"
	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/effects"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
	"cozyfarm.local/golang/pkg/cozykit/input"
	"cozyfarm.local/golang/pkg/cozykit/motion"
	"cozyfarm.local/golang/pkg/cozykit/render"
	"cozyfarm.local/golang/pkg/cozykit/state"
	"cozyfarm.local/golang/pkg/cozykit/timing"
	"cozyfarm.local/golang/pkg/cozykit/ui"
	"fmt"
	"time"
)

func Example_interaction() {
	player := geometry.Vec2{X: 24, Y: 40}
	well := geometry.Vec2{X: 49, Y: 40}
	fmt.Println(geometry.InRange(player, well, 25))
	// Output: true
}

func Example_mouse() {
	view := camera.Transform{Target: geometry.Vec2{X: 320, Y: 180}, Offset: geometry.Vec2{X: 640, Y: 360}, Zoom: 2}
	mouse := geometry.Vec2{X: 80, Y: 112}
	point := view.World(mouse)
	tiles := grid.Square(16)
	row, col := tiles.Locate(point)
	fmt.Println(row, col, tiles.Center(row, col))
	// Output: 3 2 {40 56}
}

func Example_movement() {
	start := time.Unix(0, 0)
	now := start.Add(25 * time.Millisecond)
	t := timing.Progress(start, now, 100*time.Millisecond)
	from := geometry.Vec2{X: 10, Y: 20}
	to := geometry.Vec2{X: 50, Y: 20}
	fmt.Println(motion.Lerp(from, to, t))
	// Output: {20 20}
}

func Example_keys() {
	row := ui.CenteredRow(1280, 660, 9, 51, 47, 5)
	fmt.Println(row.Hit(390, 680), row.Hit(441, 680))
	for n := 1; n <= 21; n++ {
		if input.Repeat(n, 17, 4) {
			fmt.Println(n)
		}
	}
	// Output:
	// 0 -1
	// 1
	// 17
	// 21
}

func Example_walking() {
	var action state.History[string]
	action.Transition(5, "walk")
	action.Transition(6, "walk")
	cycle := animation.WalkCycle{Length: 63, Speed: 105, Epsilon: .01, MaxStep: 6}
	fmt.Println(action.EnteredTick, action.UpdatedTick, cycle.Advance(62, 3, 1.0/60))
	// Output: 5 6 2
}

func Example_effects() {
	area := render.Margins{Left: 16, Right: 16}.Bounds(640, 360)
	fmt.Println(area.Contains(-16, 220), effects.Slide(1067, 1001, .5))
	// Output: true 1034
}

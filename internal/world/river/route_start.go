package river

import "cozyfarm.local/golang/internal/world"

// localFarmRouteSeeds is a bounded, collision-witnessed bridge from continuous
// player feet to the coarse tile graph. It explores legal cardinal pixel
// steps only and allows the caller to seed any center reachable from them.
// Never use this to reposition a player or to relax blocked entrance checks.
func (s *State) localFarmRouteSeeds(player world.Vec, trySeed func(world.Vec, Cell)) {
	const radius = Tile
	const span = 2*radius + 1
	type offset struct{ x, y int }
	var seen [span * span]bool
	var queue [span * span]offset
	index := func(o offset) int { return (o.y+radius)*span + o.x + radius }
	point := func(o offset) world.Vec { return player.Add(world.Vec{X: float64(o.x), Y: float64(o.y)}) }
	seen[index(offset{})] = true
	tail := 1
	for head := 0; head < tail; head++ {
		o := queue[head]
		p := point(o)
		cell := Locate(p)
		for _, d := range [...]Cell{{0, 0}, {0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
			trySeed(p, cell.Add(d.Row, d.Col))
		}
		for _, d := range [...]offset{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			n := offset{o.x + d.x, o.y + d.y}
			if abs(n.x) > radius || abs(n.y) > radius || seen[index(n)] || !s.contactsFree(p, point(n)) {
				continue
			}
			seen[index(n)] = true
			queue[tail] = n
			tail++
		}
	}
}

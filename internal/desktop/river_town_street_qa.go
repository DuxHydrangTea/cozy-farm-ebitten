package desktop

import (
	"fmt"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// Fixed public vantage points for paired before/after captures. These only
// exist in --river-debug; no resident, fixture, terrain or live save changes.
func (g *riverGame) prepareTownStreetQA(scene string) (bool, error) {
	var dst r.Cell
	switch strings.TrimSuffix(scene, "-f8") {
	case "town-west-street":
		dst = r.At(21, 15)
	case "town-mews":
		dst = r.At(20, 47)
	case "town-paving":
		dst = r.At(21, 26)
	case "town-gardens":
		dst = r.At(15, 11)
	case "town-boundaries":
		dst = r.At(33, 24)
	case "town-forecourt":
		dst = r.At(14, 38)
	case "town-forge":
		dst = r.At(34, 40)
	default:
		return false, nil
	}
	if err := g.prepareTownQA("town-square"); err != nil {
		return true, err
	}
	if err := g.townQAWalk(dst); err != nil {
		return true, err
	}
	g.s.Minutes = g.s.Minutes/r.Day*r.Day + 10*60 + 37
	g.s.Phase, g.s.Remaining = 0, 200
	g.frame = 37
	g.dir = r.At(1, 0)
	g.follow.reset(g.s.Player)
	if strings.HasSuffix(scene, "-f8") {
		g.toggleRiverCollision()
	}
	cam := g.townCamera()
	fmt.Printf("PASS: %s player reached %v; same daytime, camera origin=(%d,%d), F8=%t\n", scene, dst, cam.x, cam.y, g.debugCollision)
	return true, nil
}

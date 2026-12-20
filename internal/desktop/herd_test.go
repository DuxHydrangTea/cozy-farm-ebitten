package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func TestHerdShelterAndSlots(t *testing.T) {
	if shelterAt(0) != 1 || shelterAt(2) != .5 || shelterAt(6) != 0 || shelterAt(farm.Dusk+6) != 1 {
		t.Fatal("source-supported dusk/dawn shelter")
	}
	p := world.PenPos(farm.Chicken)
	if got := herdPlace(farm.Chicken, 0, 0, 0, 0); got != (world.Vec{X: p.X - 32, Y: p.Y + 31}) {
		t.Fatal("yard", got)
	}
	p = world.PenPos(farm.Duck)
	if got := herdPlace(farm.Duck, 2, 3, 1, 19); got != (world.Vec{X: p.X + 48, Y: p.Y + 30}) {
		t.Fatal("bank", got)
	}
	p = world.PenPos(farm.Bee)
	if got := herdPlace(farm.Bee, 19, 2, 1, 100); got != (world.Vec{X: p.X, Y: p.Y - 20}) {
		t.Fatal("hive", got)
	}
	if a, b := herdPlace(farm.Cow, 4, 0, 0, 19), herdPlace(farm.Cow, 4, 1, 0, 19); math.Abs((b.X-a.X)-32) > 1e-8 {
		t.Fatal("same-species slot ranks")
	}
}

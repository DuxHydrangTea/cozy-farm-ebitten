package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"fmt"
)

const (
	worldTree     = 0
	worldItem     = 1
	worldAnimal   = 2
	worldPond     = 3
	worldMerchant = 4
	worldFountain = 5
	worldStall0   = 6
	worldHouse0   = 11
)

func (g *Game) countWorld(role int, drawn bool) bool {
	if drawn && g.opt.RequireLocalWorld {
		g.worldDrawMask |= 1 << role
	}
	return drawn
}
func (g *Game) worldRoleCheck() error {
	need := []int{worldTree, worldItem}
	if g.opt.SmokeScene == "town-art" {
		need = append(need, worldFountain, worldMerchant)
		for j := 0; j < 5; j++ {
			need = append(need, worldStall0+j)
		}
	} else {
		need = append(need, worldAnimal, worldPond, worldHouse0+farm.Chicken, worldHouse0+farm.Cow, worldHouse0+farm.Sheep, worldHouse0+farm.Bee)
	}
	for _, r := range need {
		if g.worldDrawMask&(1<<r) == 0 {
			return fmt.Errorf("local %s renderer role %d was not drawn", g.opt.SmokeScene, r)
		}
	}
	return nil
}

package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/desktop/art/original_food"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const originalFoodPrefix = "original_food."

var originalFoodItems = [...]struct {
	item r.FarmItem
	key  string
}{
	{r.BreadItem, "bread_loaf"},
	{r.SaladItem, "salad_bowl"},
	{r.CookedFishItem, "cooked_fish_dish"},
	{r.FruitTartItem, "fruit_tart"},
}

func validateOriginalFood() error {
	if err := originalfood.Validate(); err != nil {
		return err
	}
	for _, row := range originalFoodItems {
		v, ok := r.FarmItemInfo(row.item)
		if !ok || v.IconKey != originalFoodPrefix+row.key {
			return fmt.Errorf("original food: item %d icon must be %s%s", row.item, originalFoodPrefix, row.key)
		}
		if _, err := originalfood.Load(row.key); err != nil {
			return err
		}
	}
	return nil
}

func (g *riverGame) loadOriginalFood() error {
	if g.art == nil {
		g.art = make(map[string]*e.Image, len(originalFoodItems))
	}
	if err := validateOriginalFood(); err != nil {
		return err
	}
	for _, row := range originalFoodItems {
		im, err := originalfood.Load(row.key)
		if err != nil {
			return err
		}
		g.art[originalFoodPrefix+row.key] = e.NewImageFromImage(im)
	}
	return nil
}

func (g *riverGame) originalFoodIcon(id r.FarmItem) *e.Image {
	for _, row := range originalFoodItems {
		if row.item == id {
			return g.art[originalFoodPrefix+row.key]
		}
	}
	return nil
}

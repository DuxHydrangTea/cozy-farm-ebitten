package river

import (
	c "cozyfarm.local/golang/content/river"
	"image"
)

// Stable terrain footprint of the boat-side lake pier. The east river
// crossing is a separate terrain feature. Max is exclusive in both spaces.
const dockWest, dockNorth = 142, 94

func dockCellBounds() image.Rectangle {
	return image.Rect(dockWest, dockNorth, dockWest+c.DockWidthCells, dockNorth+c.DockHeightCells)
}
func DockBounds() image.Rectangle {
	cells := dockCellBounds()
	return image.Rectangle{Min: cells.Min.Mul(Tile), Max: cells.Max.Mul(Tile)}
}

// Package penart draws the existing farm pens from optional local sheets.
// It never moves an animal, adds a collision cell, or copies any source art.
package penart

import (
	"image"
	"image/color"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
)

type Role uint8

const (
	Coop Role = iota
	Barn
	Shelter
	Hive
	Shore
	Ripple
	Deck
	Trough
	RoleCount
)

type AssetSpec struct {
	Role          Role
	Path          string
	Width, Height int
}

// The exact filenames, dimensions and crops come from farm_structure_art.odin,
// terrain_ground_art.odin and farm_feed_trough.odin. None are bundled.
var specs = [RoleCount]AssetSpec{
	{Coop, "Buildings/Buildings/Unique_Buildings/Coop/Coop_Base_Red.png", 240, 128},
	{Barn, "Buildings/Buildings/Unique_Buildings/Barn/Barn_Base_Blue.png", 128, 144},
	{Shelter, "Buildings/Buildings/Unique_Buildings/Shed/Shed_Green_Blue.png", 96, 112},
	{Hive, "Animals/Bee/Bee_Hive.png", 16, 16},
	{Shore, "Tiles/Water/Water_Tile_1.png", 48, 80},
	{Ripple, "Tiles/Water/Water_Middle_Anim_1.png", 128, 16},
	{Deck, "Tiles/Bridge/Bridge_Wood.png", 144, 64},
	{Trough, "Outdoor decoration/Water_Troughs.png", 96, 32},
}

func Specs() [RoleCount]AssetSpec { return specs }

type Report struct {
	Count int
	Roles [RoleCount]bool
}

func decode(root string, consume func(Role, image.Image)) (report Report) {
	if root == "" {
		return
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return
	}
	defer r.Close()
	for _, s := range specs {
		src := localart.ReadPNG(r, s.Path, s.Width, s.Height)
		if src == nil {
			continue
		}
		report.Roles[s.Role] = true
		report.Count++
		if consume != nil {
			if s.Role == Shore {
				src = shoreWithKey(src)
			}
			consume(s.Role, src)
		}
	}
	return
}

// Inspect uses only the allowlisted dimensions and CPU image decoder. It
// does not initialize a window or emit a screenshot, sprite hash, or file.
func Inspect(root string) Report { return decode(root, nil) }

func shoreWithKey(im image.Image) image.Image {
	dst := image.NewNRGBA(im.Bounds())
	key := color.NRGBA{R: 62, G: 137, B: 72, A: 255}
	for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y++ {
		for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			if c != key {
				dst.SetNRGBA(x, y, c)
			}
		}
	}
	return dst
}

type sprite struct {
	src                          image.Rectangle
	footX, footY, shiftX, shiftY float64
}

var sprites = [RoleCount]sprite{
	Coop:    {image.Rect(173, 9, 227, 115), 27, 106, 0, -8},
	Barn:    {image.Rect(13, 14, 115, 131), 51, 117, 0, -8},
	Shelter: {image.Rect(13, 6, 83, 99), 35, 93, 0, -8},
	Hive:    {image.Rect(3, 1, 14, 15), 5.5, 14, 0, -11},
	Trough:  {image.Rect(64, 0, 96, 16), 16, 14, -62, 27},
}

func houseRole(kind int) (Role, bool) {
	switch kind {
	case farm.Chicken:
		return Coop, true
	case farm.Cow:
		return Barn, true
	case farm.Sheep:
		return Shelter, true
	case farm.Bee:
		return Hive, true
	}
	return 0, false
}

// TroughNeeded matches the original read-only visual cue, not the feed
// command: daylight, unlocked cow/sheep, at least one hungry and none
// ready to collect (even if the bag has no room for their produce).
func TroughNeeded(s *farm.State, kind int) bool {
	if s == nil || s.Area != farm.Farm || (kind != farm.Cow && kind != farm.Sheep) ||
		!(s.Clock >= 0 && s.Clock < farm.Dusk) || s.Level < kind-1 {
		return false
	}
	hungry := false
	for _, a := range s.Animals {
		if a.Kind != kind {
			continue
		}
		if a.Progress >= 1 {
			return false
		}
		hungry = hungry || a.Feed <= 0
	}
	return hungry
}

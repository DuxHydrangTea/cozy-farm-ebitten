package desktop

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"sort"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/farm"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

var riverNames = [r.Count]string{"house", "shed", "well", "barn", "coop", "glass", "mill", "windmill", "stall", "rail", "gate", "path", "flowers", "bench", "lamp", "oak", "birch", "spruce", "rock", "weed"}

func (g *riverGame) loadRiver(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	g.art = map[string]*e.Image{}
	const building = "Buildings/Buildings/Unique_Buildings/"
	const dec = "Outdoor decoration/"
	for _, a := range []struct {
		key, name  string
		x, y, w, h int
	}{
		{"house", "Buildings/Buildings/Houses/Wood/House_1_Wood_Base_Red", 13, 1, 70, 114},
		{"shed", building + "Shed/Shed_Base_Red", 13, 6, 70, 92},
		{"well", dec + "Well", 0, 0, 32, 48}, {"barn", building + "Barn/Barn_Base_Red", 13, 14, 102, 116},
		{"coop", building + "Coop/Coop_Base_Red", 10, 8, 60, 116}, {"glass", building + "Greenhouse/GreenHouse_Wood", 10, 0, 76, 116},
		{"mill", building + "Blacksmith_House/Blacksmith_House_Red", 13, 1, 137, 121}, {"stall", building + "Stalls/Market_Stalls", 0, 0, 48, 48},
		{"windmill", building + "Windmill/Windmill", 0, 0, 64, 112}, {"sails", building + "Windmill/Windmill_Sail_Anim", 0, 0, 256, 80},
		{"boat", dec + "Boat", 0, 0, 48, 48}, {"dock", "Tiles/Wooden_Deck_Tiles", 0, 0, 48, 48},
		{"bench", dec + "Benches", 0, 0, 32, 32}, {"lamp", dec + "Lanter_Posts", 0, 0, 16, 48},
		{"oak", "Trees/Big_Oak_Tree", 75, 9, 41, 63}, {"birch", "Trees/Big_Birch_Tree", 33, 1, 30, 69}, {"spruce", "Trees/Big_Spruce_tree", 78, 3, 36, 69},
		{"flowers", dec + "Flowers", 0, 0, 160, 160}, {"details", dec + "Outdoor_Decor", 0, 0, 144, 416},
		{"rock", dec + "Outdoor_Decor", 80, 64, 16, 16}, {"weed", dec + "Outdoor_Decor", 32, 0, 16, 16},
		{"grass", "Tiles/Grass/Grass_3_Middle", 0, 0, 16, 16}, {"path", "Tiles/Grass/Path_Middle", 0, 0, 16, 16},
		{"edge", "Tiles/Grass/Grass_Tiles_3", 0, 80, 48, 48}, {"spots", "Tiles/Grass/Path_Decoration", 0, 0, 48, 16},
		{"dry", "Tiles/FarmLand/FarmLand_Tile_Squared_01", 0, 0, 16, 16}, {"wet", "Tiles/FarmLand/FarmLand_Tile_Squared_02", 0, 0, 16, 16},
		{"rail", dec + "Fences", 0, 0, 64, 64}, {"gate", dec + "Fences", 16, 0, 16, 16},
		{"water", "Tiles/Water/Water_Middle", 0, 0, 16, 16}, {"bank", "Tiles/Water/Water_Tile_3", 0, 0, 48, 48},
		{"bridge", "Tiles/Bridge/Bridge_Wood_1", 0, 12, 48, 48}, {"falls", "Tiles/Waterfall/Waterfall_1", 0, 0, 288, 80},
		{"cloud", "Weather effects/Clouds", 0, 0, 128, 128}, {"rain", "Weather effects/Rain_Drop", 0, 0, 16, 16},
	} {
		f, err := root.Open(a.name + ".png")
		if err != nil {
			return err
		}
		cfg, err := png.DecodeConfig(f)
		if err != nil || cfg.Width < a.x+a.w || cfg.Height < a.y+a.h || cfg.Width > 2048 || cfg.Height > 2048 {
			f.Close()
			return fmt.Errorf("sai kích thước: %s", a.name)
		}
		_, err = f.Seek(0, 0)
		if err != nil {
			f.Close()
			return err
		}
		im, err := png.Decode(f)
		f.Close()
		if err != nil {
			return err
		}
		src := e.NewImageFromImage(im)
		g.art[a.key] = src.SubImage(image.Rect(a.x, a.y, a.x+a.w, a.y+a.h)).(*e.Image)
	}
	var report actors.Report
	g.actors, report = actors.Load(path)
	var crops, animals int
	g.crop, crops = cropart.Load(path)
	g.animals, animals = animalart.Load(path)
	if report.PlayerLayers == 0 || report.NPCs < 2 || crops != 2 || animals < 5 {
		return fmt.Errorf("thiếu sprite nhân vật, cây hoặc vật nuôi: %+v %d %d", report, crops, animals)
	}
	return nil
}
func cutRiver(src *e.Image, x, y, w, h int) *e.Image {
	return src.SubImage(image.Rect(x, y, x+w, y+h).Add(src.Bounds().Min)).(*e.Image)
}
func blitRiver(dst, src *e.Image, x, y int, a float32) {
	var op e.DrawImageOptions
	op.GeoM.Translate(float64(x), float64(y))
	op.ColorScale.ScaleAlpha(a)
	dst.DrawImage(src, &op)
}
func riverEdge(p r.Cell, t r.Terrain) (int, int) {
	at := func(dr, dc int) bool {
		neighbor := r.Land(p.Add(dr, dc))
		return neighbor == t || neighbor == r.Bridge || t == r.Water && neighbor == r.Falls
	}
	x, y := 16, 16
	if !at(-1, 0) {
		y = 0
	} else if !at(1, 0) {
		y = 32
	}
	if !at(0, -1) {
		x = 0
	} else if !at(0, 1) {
		x = 32
	}
	return x, y
}
func (g *riverGame) ground(p r.Cell, x, y int) {
	a := g.art
	n := int(r.Hash(p.ID()))
	draw := func(src *e.Image) { blitRiver(g.view, src, x, y, 1) }
	draw(a["grass"])
	t := r.Land(p)
	switch t {
	case r.Road, r.Water:
		dx, dy := riverEdge(p, t)
		sheet, mid := "edge", "path"
		if t == r.Water {
			sheet, mid = "bank", "water"
		}
		if dx == 16 && dy == 16 {
			draw(a[mid])
			if t == r.Road && n%6 == 0 {
				draw(cutRiver(a["spots"], n/6%3*16, 0, 16, 16))
			}
		} else {
			draw(cutRiver(a[sheet], dx, dy, 16, 16))
		}
	case r.Dock:
		draw(a["water"])
		draw(cutRiver(a["dock"], 16, 16*(p.Row-94), 16, 16))
	case r.Bridge:
		draw(a["water"])
		draw(cutRiver(a["bridge"], 16, (p.Row-55)*16, 16, 16))
	case r.Falls:
		draw(a["water"])
		draw(cutRiver(a["falls"], (g.frame/8%6)*48+(p.Col-173)*16, p.Row*16, 16, 16))
	default:
		if n%7 == 1 {
			draw(cutRiver(a["details"], n/7%4*16, n/28%2*16, 16, 16))
		} else if n%61 == 5 {
			draw(cutRiver(a["flowers"], n/61%5*16, n/305%6*16, 16, 16))
		}
	}
	if f, ok := g.s.Fields[p.ID()]; ok {
		draw(a["dry"])
		blitRiver(g.view, a["wet"], x, y, float32(f.Moist/100))
		if f.Planted {
			g.crop.Draw(g.view, farm.CropWheat, f.Growth, f.Growth >= 1, float64(x+8), float64(y+8), 1)
		}
	}
}
func (g *riverGame) riverObject(o r.Object, ox, oy int, alpha float32) {
	a := g.art
	im := a[riverNames[o.Kind]]
	v := o.Anchor()
	x, y := int(v.X)-ox, int(v.Y)-oy+8
	switch o.Kind {
	case r.Fence:
		index := 0
		for bit, d := range []r.Cell{r.At(-1, 0), r.At(0, 1), r.At(1, 0), r.At(0, -1)} {
			i := g.s.Index(o.Foot.Add(d.Row, d.Col))
			if i >= 0 && (g.s.Objects[i].Kind == r.Fence || g.s.Objects[i].Kind == r.Gate) {
				index |= 1 << bit
			}
		}
		tile := [16]int{12, 8, 1, 13, 0, 4, 5, 9, 3, 15, 2, 14, 7, 11, 6, 10}[index]
		im = cutRiver(im, tile%4*16, tile/4*16, 16, 16)
	case r.Bloom:
		im = cutRiver(im, 16, 32, 16, 16)
	case r.Bench:
		x -= 8
	case r.Barn, r.Coop:
		y -= 64
		for p := range o.Cells {
			side := absRiver(p.Col-o.Foot.Col) == r.Catalog[o.Kind].Width/2
			if side || p.Row == o.Foot.Row && p.Col != o.Foot.Col {
				id := 1
				if side {
					id = 4
				}
				blitRiver(g.view, cutRiver(a["rail"], id%4*16, id/4*16, 16, 16), p.Col*16-ox, p.Row*16-oy, alpha)
			}
		}
	}
	blitRiver(g.view, im, x-im.Bounds().Dx()/2, y-im.Bounds().Dy(), alpha)
	if o.Kind == r.Windmill {
		blitRiver(g.view, cutRiver(a["sails"], (g.frame/10%4)*64, 0, 64, 80), x-32, y-112, alpha)
	}
	if o.Kind.Pen() {
		species := farm.Cow
		if o.Kind == r.Coop {
			species = farm.Chicken
		}
		for j, animal := range o.Herd {
			pos := g.s.AnimalPos(o, j, float64(g.frame%120)/120)
			g.animals.Draw(g.view, species, pos.X-float64(ox), pos.Y-float64(oy), 1, float64(g.frame)/60, animal.ID, true, g.s.Rain(), false)
		}
	}
}
func absRiver(x int) int { return max(-x, x) }
func (g *riverGame) Draw(screen *e.Image) {
	g.drawn = true
	ox, oy := g.origin()
	for row := oy / 16; row <= min(r.Rows-1, (oy+359)/16); row++ {
		for col := ox / 16; col <= min(r.Cols-1, (ox+639)/16); col++ {
			g.ground(r.At(row, col), col*16-ox, row*16-oy)
		}
	}
	dock := r.At(95, 148).Center()
	blitRiver(g.view, g.art["boat"], int(dock.X)-ox, int(dock.Y)-oy-29, 1)
	for j := 0; j < 3; j++ {
		p := r.At(94+j*2, 154+j*2).Center()
		t := float64(g.frame) / 60
		g.animals.Draw(g.view, farm.Duck, p.X-float64(ox)+16*math.Sin(t+float64(j)), p.Y-float64(oy), 1, t, j, true, 0, false)
	}
	type layer struct{ y, index int }
	layers := []layer{{int(g.s.Player.Y), -1}}
	for i, o := range g.s.Objects {
		v := o.Anchor()
		x, y := int(v.X)-ox, int(v.Y)-oy
		if x < -100 || x > 740 || y < -20 || y > 570 {
			continue
		}
		if o.Kind == r.Path || o.Kind == r.Bloom || o.Kind == r.Weed {
			g.riverObject(o, ox, oy, 1)
			continue
		}
		layers = append(layers, layer{int(v.Y) + 6, i})
	}
	// The visitor follows the lane and takes shelter near the house when rain arrives.
	visitor, facing, walking := g.s.Visitor(g.route, float64(g.frame%120)/120)
	nx, ny := visitor.X, visitor.Y
	layers = append(layers, layer{int(ny), -2})
	sort.SliceStable(layers, func(i, j int) bool { return layers[i].y < layers[j].y })
	for _, z := range layers {
		switch z.index {
		case -2:
			g.actors.DrawNPC(g.view, 0, nx-float64(ox), ny-float64(oy), 1, facing, walking, g.frame/12%6)
		case -1:
			face := farm.South
			if g.dir.Row < 0 {
				face = farm.North
			} else if g.dir.Col > 0 {
				face = farm.East
			} else if g.dir.Col < 0 {
				face = farm.West
			}
			g.actors.DrawPlayer(g.view, g.s.Player.X-float64(ox), g.s.Player.Y-float64(oy), 1, face, g.walk, float64(g.frame)/60)
		default:
			o := g.s.Objects[z.index]
			alpha := float32(1)
			if z.index == g.moving || o.Solid() && math.Abs(o.Anchor().X-g.s.Player.X) < float64(r.Catalog[o.Kind].Width*8+10) && o.Anchor().Y > g.s.Player.Y && o.Anchor().Y-g.s.Player.Y < 100 {
				alpha = .55
			}
			g.riverObject(o, ox, oy, alpha)
		}
	}
	clouds := g.s.Clouds()
	for i := 0; i < 6; i++ {
		blitRiver(g.view, cutRiver(g.art["cloud"], 0, 0, 64, 64), (g.frame/5+i*247)%780-75, i*73%360, float32(clouds*.4))
	}
	var op e.DrawImageOptions
	op.GeoM.Scale(2, 2)
	night := float32(math.Min(1, math.Max(0, math.Cos(g.s.Hour()*math.Pi/12)*2+.25)))
	dim := float32(clouds) * .18
	op.ColorScale.Scale(1-night*.56-dim, 1-night*.44-dim, 1-night*.20-dim, 1)
	screen.DrawImage(g.view, &op)
	for i := 0; i < int(g.s.Rain()*280); i++ {
		n := int(r.Hash(i))
		blitRiver(screen, g.art["rain"], (n+g.frame*2)%1300-16, (n/100+g.frame*8)%740-16, .92)
	}
	g.riverHUD(screen, ox, oy)
}

package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"sort"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

var riverNames = [r.Count]string{"house", "shed", "well", "barn", "coop", "glass", "mill", "windmill", "stall", "rail", "gate", "path", "flowers", "bench", "lamp", "oak", "birch", "spruce", "rock", "weed", "barrel", "pot", "hay", "straw", "sign", "picnic"}

func (g *riverGame) loadRiver(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	g.art = map[string]*e.Image{}
	g.artSourcePaths = map[string]string{}
	const building = "Buildings/Buildings/Unique_Buildings/"
	const dec = "Outdoor decoration/"
	const anim = dec + "Outdoor_Decor_Animations/"
	const wet = anim + "Water_Decor_Animations/"
	for _, a := range []struct {
		key, name  string
		x, y, w, h int
	}{
		{"sign", dec + "Signs", 0, 0, 16, 32}, {"picnic", "Tiles/Picnic_Blankets", 0, 0, 48, 48}, {"basket", dec + "Picnic_Basket", 0, 0, 16, 16},
		{"barrel", dec + "barrels", 0, 0, 16, 32}, {"pot", dec + "barrels", 16, 32, 16, 32}, {"hay", dec + "Hay_Bales", 0, 0, 16, 16}, {"straw", dec + "Scarecrows", 0, 0, 32, 32},
		{"young", "Trees/Medium_Oak_Tree", 32, 0, 32, 48}, {"fruit", "Trees/Big_Fruit_Tree", 34, 7, 27, 46},
		{"blades", anim + "Grass_Animations/Grass_1_Anim", 0, 0, 128, 16}, {"tuft", anim + "Grass_Animations/Grass_3_Anim", 0, 0, 128, 16}, {"daisy", anim + "Grass_Animations/Flower_Grass_1_Anim", 0, 0, 128, 16},
		{"reed", wet + "Water_Plants/Cattail_1_Anim", 0, 0, 128, 16}, {"lily", wet + "Water_Plants/Lillypad_Green_3_Anim", 0, 0, 128, 16}, {"lotus", wet + "Water_Plants/Lillypad_Red_4_Anim", 0, 0, 128, 16}, {"shoal", wet + "Water_Rocks/Rock_3_Water_Anim", 0, 0, 128, 16},
		{"ripples", "Tiles/Water/Water_Middle_Anim_1", 0, 0, 128, 16}, {"pebbles", "Tiles/Water/Water_Decoration", 0, 0, 48, 16}, {"paving", "Tiles/Pavement_Tiles", 0, 0, 32, 32},
		{"house", "Buildings/Buildings/Houses/Wood/House_1_Wood_Base_Red", 13, 1, 70, 114},
		{"shed", building + "Shed/Shed_Base_Red", 13, 6, 70, 92},
		{"well", dec + "Well", 0, 0, 32, 48}, {"barn", building + "Barn/Barn_Base_Red", 13, 14, 102, 116},
		{"coop", building + "Coop/Coop_Base_Red", 10, 8, 60, 116}, {"glass", building + "Greenhouse/GreenHouse_Wood", 10, 0, 76, 116},
		{"mill", building + "Blacksmith_House/Blacksmith_House_Red", 13, 1, 137, 121}, {"stall", building + "Stalls/Market_Stalls", 0, 0, 48, 48},
		{"windmill", building + "Windmill/Windmill", 0, 0, 64, 112}, {"sails", building + "Windmill/Windmill_Sail_Anim", 0, 0, 256, 80},
		{"boat", dec + "Boat", 0, 0, 48, 48}, {"dock", "Tiles/Wooden_Deck_Tiles", 0, 0, 80, 96},
		{"bench", dec + "Benches", 0, 0, 32, 32}, {"lamp", dec + "Lanter_Posts", 0, 0, 16, 48},
		{"oak", "Trees/Big_Oak_Tree", 75, 9, 41, 63}, {"birch", "Trees/Big_Birch_Tree", 33, 1, 30, 69}, {"spruce", "Trees/Big_Spruce_tree", 78, 3, 36, 69},
		{"flowers", dec + "Flowers", 0, 0, 160, 160}, {"details", dec + "Outdoor_Decor", 0, 0, 144, 416},
		{"rock", dec + "Outdoor_Decor", 48, 96, 16, 16}, {"weed", dec + "Outdoor_Decor", 32, 0, 16, 16},
		{"grass", "Tiles/Grass/Grass_3_Middle", 0, 0, 16, 16}, {"path", "Tiles/Grass/Path_Middle", 0, 0, 16, 16},
		{"edge", "Tiles/Grass/Grass_Tiles_3", 0, 80, 48, 80}, {"spots", "Tiles/Grass/Path_Decoration", 0, 0, 48, 16},
		{"splash", "Weather effects/Rain_Drop_Impact", 0, 0, 112, 16},
		{"oakLeaf", "Trees/Oak_Leaf_Particle", 0, 0, 16, 16},
		{"birchLeaf", "Trees/Birch_Leaf_Particle", 0, 0, 16, 16},
		{"needle", "Trees/Spruce_Needle_Particle", 0, 0, 16, 16},
		{"splinter", anim + "Break_Animations/Crate_Anim", 154, 18, 6, 7},
		{"chip", dec + "Outdoor_Decor", 19, 85, 11, 8},
		{"glint", "Player/Tools/Iron/Iron_Tools", 90, 16, 1, 1},
		{"wheat", "Crops/Crops", 80, 16, 32, 16},
		{"materials", "Icons/No Outline/Resources_Icons_NO_Outline", 0, 64, 16, 16},
		{"dirt", "Tiles/Grass/Grass_Tiles_1", 0, 80, 48, 80},
		{"dry", "Tiles/FarmLand/FarmLand_Tile", 0, 0, 112, 128}, {"wet", "Tiles/FarmLand/FarmLand_Wet_Tile", 0, 0, 112, 128},
		{"rail", dec + "Fences", 0, 0, 64, 64}, {"gate", dec + "Fences", 16, 0, 16, 16},
		{"water", "Tiles/Water/Water_Middle", 0, 0, 16, 16}, {"bank", "Tiles/Water/Water_Tile_3", 0, 0, 48, 80},
		{"bridge", "Tiles/Bridge/Bridge_Wood_1", 0, 12, 48, 48}, {"falls", "Tiles/Waterfall/Waterfall_3", 0, 0, 288, 80},
		{"cloud", "Weather effects/Clouds", 0, 0, 128, 128}, {"rain", "Weather effects/Rain_Drop", 0, 0, 16, 16},
	} {
		sourcePath := a.name + ".png"
		f, err := root.Open(sourcePath)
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
		// Keep the shaded meadow visible through the flat grass backing.
		if a.key == "dirt" || a.key == "dry" {
			layer := image.NewRGBA(im.Bounds())
			bg := im.At(a.x, a.y)
			for y := a.y; y < a.y+a.h; y++ {
				for x := a.x; x < a.x+a.w; x++ {
					c := im.At(x, y)
					if color.RGBAModel.Convert(c) != color.RGBAModel.Convert(bg) {
						layer.Set(x, y, c)
					}
				}
			}
			im = layer
		}
		src := e.NewImageFromImage(im)
		g.art[a.key] = src.SubImage(image.Rect(a.x, a.y, a.x+a.w, a.y+a.h)).(*e.Image)
		g.artSourcePaths[a.key] = sourcePath
		if a.key == "lamp" && cfg.Width >= 48 {
			g.art["lampDusk"] = cutRiver(src, 16, 0, 16, 48)
			g.art["lampNight"] = cutRiver(src, 32, 0, 16, 48)
		}
	}
	// No Outline sheet: ten 16px cells in a single row. Share one GPU texture.
	if sheet := localart.ReadPNG(root, "Icons/No Outline/Tool_Icons_NO_Outline.png", 160, 16); sheet != nil {
		tools := e.NewImageFromImage(sheet)
		for key, col := range map[string]int{"pickaxe": 2, "axe": 3, "hoe": 5, "wateringCan": 6} {
			g.art[key] = cutRiver(tools, col*16, 0, 16, 16)
		}
	}
	if sheet := localart.ReadPNG(root, "Icons/No Outline/Food_Icons_NO_Outline.png", 128, 192); sheet != nil {
		g.art["hotbarFood"] = e.NewImageFromImage(sheet)
	}
	var report actors.Report
	g.actors, report = actors.Load(path)
	var animals int
	g.crop, _ = cropart.LoadRiver(path)
	g.animals, animals = animalart.Load(path)
	if report.PlayerLayers == 0 || report.NPCs < 2 || animals < 5 {
		return fmt.Errorf("thiếu sprite nhân vật hoặc vật nuôi: %+v %d", report, animals)
	}
	return nil
}
func cutRiver(src *e.Image, x, y, w, h int) *e.Image {
	return src.SubImage(image.Rect(x, y, x+w, y+h).Add(src.Bounds().Min)).(*e.Image)
}
func blitRiver(dst, src *e.Image, x, y int, a float32) {
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(float64(x), float64(y))
	op.ColorScale.ScaleAlpha(a)
	dst.DrawImage(src, &op)
}
func (g *riverGame) riverObject(o r.Object, ox, oy int, alpha float32) {
	g.riverObjectWithLamp(o, ox, oy, alpha, "", nil)
}

func (g *riverGame) riverObjectWithLamp(o r.Object, ox, oy int, alpha float32, lampKey string, aimedRock *riverTilePart) {
	a := g.art
	key := riverNames[o.Kind]
	im := a[key]
	if o.Kind == r.Lamp && a[lampKey] != nil {
		im = a[lampKey]
	}
	v := o.Anchor()
	x, y := int(v.X)-ox, int(v.Y)-oy+8
	switch o.Kind {
	case r.Oak, r.Birch, r.Spruce:
		profile := o.TreeGround()
		im = a[profile.Key]
		x += profile.DrawDX
		y += profile.DrawDY
	case r.Gate:
		hinge := g.s.GateGroundAt(o.Foot)
		// Use only native pixels inside this gate cell: a shifted end cap
		// cannot paint a fictitious beam into a neighboring empty tile.
		cell := image.Rect(0, 0, r.Tile, r.Tile)
		target := cell.Intersect(cell.Add(hinge.DrawShift))
		src := target.Sub(hinge.DrawShift)
		img := cutRiver(a["rail"], hinge.Tile%4*r.Tile+src.Min.X, hinge.Tile/4*r.Tile+src.Min.Y, src.Dx(), src.Dy())
		blitRiver(g.view, img, x-r.Tile/2+target.Min.X, y-r.Tile+target.Min.Y, alpha)
		return
	case r.Fence:
		mask := riverRailMask(o.Foot, func(p r.Cell) bool {
			i := g.s.Index(p)
			return i >= 0 && (g.s.Objects[i].Kind == r.Fence || g.s.Objects[i].Kind == r.Gate)
		})
		tile := riverRailTiles[mask]
		im = cutRiver(a["rail"], tile%4*r.Tile, tile/4*r.Tile, r.Tile, r.Tile)
	case r.Bloom:
		im = cutRiver(im, int(r.Hash(o.Foot.ID())%4)*16, 32, 16, 16)
	case r.Bench:
		x -= 8
	case r.Barn, r.Coop:
		y -= 64
		if g.view == g.ghost {
			for p := range o.Cells {
				if id, ok := penRail(o, p); ok {
					blitRiver(g.view, cutRiver(a["rail"], id%4*16, id/4*16, 16, 16), p.Col*16-ox, p.Row*16-oy, alpha)
				}
			}
		}
	}
	blitRiver(g.view, im, x-im.Bounds().Dx()/2, y-im.Bounds().Dy(), alpha)
	if aimedRock != nil && o.Kind == r.Rock {
		*aimedRock = riverTilePart{key: key, bounds: im.Bounds()}
	}
	if o.Kind == r.House && a["basket"] != nil {
		// The bin is part of the porch art. No extra map cell or save ID;
		// dragging an existing house also moves the bin.
		blitRiver(g.view, a["basket"], x+8, y-16, alpha)
	}
	if o.Kind == r.Picnic {
		blitRiver(g.view, a["basket"], x-16, y-34, alpha)
	}
	if o.Kind == r.Windmill {
		blitRiver(g.view, cutRiver(a["sails"], (g.frame/10%4)*64, 0, 64, 80), x-32, y-112, alpha)
	}
}
func riverSpriteKey(o r.Object) string {
	switch o.Kind {
	case r.Oak, r.Birch, r.Spruce:
		return o.TreeGround().Key
	}
	return riverNames[o.Kind]
}

// Sort by contact with the ground, not the lower edge of the shadow.
func groundY(o r.Object) int {
	y := int(o.Anchor().Y)
	if o.Kind.Pen() {
		return y + 8 - 64
	}
	if o.Kind >= r.Oak && o.Kind <= r.Spruce {
		return y
	}
	if o.Kind == r.Bench {
		return y + 1
	}
	return y + 8
}

// Pen boundaries use the same north/east/south/west mask as standalone fences.
func railTile(p r.Cell, connected func(r.Cell) bool) int {
	return riverRailTiles[riverRailMask(p, connected)]
}

func penRail(o r.Object, p r.Cell) (int, bool) {
	spec := r.Catalog[o.Kind]
	back := o.Foot.Row - spec.Depth + 1
	onRail := func(q r.Cell) bool {
		return o.Covers(q) && (q.Row == back ||
			absRiver(q.Col-o.Foot.Col) == spec.Width/2 ||
			q.Row == o.Foot.Row && q.Col != o.Foot.Col)
	}
	if !onRail(p) {
		return 0, false
	}
	return railTile(p, onRail), true
}
func absRiver(x int) int { return max(-x, x) }
func (g *riverGame) Draw(screen *e.Image) {
	if p := g.cropReview; p != nil && p.capture != "" && !p.done {
		frame := e.NewImage(1280, 720)
		g.drawRiverFrame(frame)
		p.err = p.write(frame)
		p.done = true
		screen.DrawImage(frame, nil)
		frame.Deallocate()
		return
	}
	g.drawRiverFrame(screen)
}

// Night keeps ground and props at their normal ambience. The actor retains
// a little more color at dusk/full dark so the player can find their feet.
func riverPlayerDarkness(night float32) float32 {
	return night * (1 - .33*night)
}

func riverSceneTint(night, dim float32) (red, green, blue float32) {
	return 1 - night*.56 - dim, 1 - night*.44 - dim, 1 - night*.20 - dim
}

func (g *riverGame) drawRiverFrame(screen *e.Image) {
	g.drawn = true
	cam := g.cameraPixels()
	ox, oy := cam.x/2, cam.y/2
	base := g.view
	clouds := g.s.Clouds()
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Scale(2, 2)
	night := float32(math.Min(1, math.Max(0, math.Cos(g.s.Hour()*math.Pi/12)*2+.25)))
	lampKey := riverLampArtKey(night)
	dim := float32(clouds) * .18
	red, green, blue := riverSceneTint(night, dim)
	op.ColorScale.Scale(red, green, blue, 1)
	op.GeoM.Translate(-float64(cam.x%2), -float64(cam.y%2))
	// Debug source data lives in this Draw only: no off-screen re-resolution,
	// no cached previous aim, and no tracing work on unselected terrain.
	var tileTrace riverTileSourceTrace
	inspectTile := g.riverTileGridVisible() && g.aim.Valid()
	for row := oy / 16; row <= min(r.Rows-1, (oy+360)/16); row++ {
		for col := ox / 16; col <= min(r.Cols-1, (ox+640)/16); col++ {
			p := r.At(row, col)
			var trace *riverTileSourceTrace
			if inspectTile && p == g.aim {
				trace = &tileTrace
			}
			g.ground(p, col*16-ox, row*16-oy, trace)
		}
	}
	var soilTrace *riverTileSoilTrace
	if inspectTile {
		soilTrace = &tileTrace.soil
	}
	g.fields(ox, oy, soilTrace)
	// All freestanding sprites share one stable depth queue. Low vegetation
	// and pathways have already been painted below the feet.
	type layer struct {
		foot int
		draw func()
	}
	layers := make([]layer, 0, 128)
	add := func(y int, draw func()) { layers = append(layers, layer{y, draw}) }
	// Crop feet use the same stable depth queue as the player and props.
	for row := oy / 16; row <= min(r.Rows-1, (oy+360+64)/16); row++ {
		for col := max(0, (ox-32)/16); col <= min(r.Cols-1, (ox+640+32)/16); col++ {
			p := r.At(row, col)
			f := g.s.Fields[p.ID()]
			if f.Bare || !f.Planted {
				continue
			}
			x, y := float64(col*16-ox+8), float64(row*16-oy+8)
			add(row*16+12, func() {
				height, lean := g.cropPose(p)
				if !g.crop.DrawPose(g.view, f.Crop, f.Growth, f.Growth >= 1, x, y, 1, height, lean) {
					// If the owner's optional sheet is absent, leave a visible plant marker.
					if height <= 0 {
						return
					}
					h := (2 + 6*f.Growth) * height
					fill(g.view, x-1, y+4-h, 2, h, mint)
					if f.Growth >= 1 {
						fill(g.view, x-3, y+2-h, 6, 3, gold)
					}
				}
			})
		}
	}
	dock := r.At(95, 148).Center()
	add(int(dock.Y)+16, func() { blitRiver(g.view, g.art["boat"], int(dock.X)-ox, int(dock.Y)-oy-29, 1) })
	for j := 0; j < 3; j++ {
		p := r.At(94+j*2, 154+j*2).Center()
		add(int(p.Y), func() {
			t := float64(g.frame) / 60
			g.animals.Draw(g.view, farm.Duck, p.X-float64(ox)+16*math.Sin(t+float64(j)), p.Y-float64(oy), 1, t, j, true, 0, false)
		})
	}
	px, py := cam.px/2, cam.py/2
	var aimedRock *riverTilePart
	for i, o := range g.s.Objects {
		v := o.Anchor()
		x, y := int(v.X)-ox, int(v.Y)-oy
		if x < -100 || x > 740 || y < -20 || y > 570 {
			continue
		}
		if o.Kind == r.Picnic || o.Kind == r.Path || o.Kind == r.Bloom || o.Kind == r.Weed {
			g.riverObject(o, ox, oy, 1)
			continue
		}
		foot := groundY(o)
		alpha := float32(1)
		if i == g.moving || o.Solid() && math.Abs(v.X-g.s.Player.X) < float64(r.Catalog[o.Kind].Width*8+10) && foot > py && foot-py < g.art[riverSpriteKey(o)].Bounds().Dy() {
			alpha = .45
		}
		if inspectTile && o.Kind == r.Rock && o.Foot == g.aim && r.Land(o.Foot) < r.Water {
			// Only the aimed world object, not the generic ghost/FX draw,
			// can produce this part. Don't close over the stack terrain trace.
			part := new(riverTilePart)
			aimedRock = part
			add(foot, func() { g.riverObjectWithLamp(o, ox, oy, alpha, lampKey, part) })
		} else {
			add(foot, func() { g.riverObjectWithLamp(o, ox, oy, alpha, lampKey, nil) })
		}
		if !o.Kind.Pen() {
			continue
		}
		species := farm.Cow
		if o.Kind == r.Coop {
			species = farm.Chicken
		}
		for j, animal := range o.Herd {
			pos := g.s.AnimalPos(o, j, float64(g.frame%120)/120)
			add(int(pos.Y), func() {
				g.animals.Draw(g.view, species, pos.X-float64(ox), pos.Y-float64(oy), 1, float64(g.frame)/60, animal.ID, true, g.s.Rain(), false)
			})
		}
		for p := range o.Cells {
			id, ok := penRail(o, p)
			if !ok {
				continue
			}
			add((p.Row+1)*16, func() {
				blitRiver(g.view, cutRiver(g.art["rail"], id%4*16, id/4*16, 16, 16), p.Col*16-ox, p.Row*16-oy, alpha)
			})
		}
	}
	if visitor, facing, walking, present := g.riverVisitorPose(); present {
		add(int(visitor.Y), func() {
			g.actors.DrawNPC(g.view, 0, visitor.X-float64(ox), visitor.Y-float64(oy), 1, facing, walking, g.frame/12%6)
		})
	}
	add(py, func() {
		face := farm.South
		if g.dir.Row < 0 {
			face = farm.North
		} else if g.dir.Col > 0 {
			face = farm.East
		} else if g.dir.Col < 0 {
			face = farm.West
		}
		// Composite at the player's depth so foreground trees and fences
		// still occlude the actor. Keep the feet independent of scene rounding.
		screen.DrawImage(base, &op)
		g.view = g.foreground
		g.view.Clear()
		g.playerLayer.Clear()
		a := g.swing
		action := a != nil && g.actors.DrawAction(g.playerLayer, 32, 41, face, a.action, a.tick/poseTicks)
		if !action {
			g.actors.DrawPlayer(g.playerLayer, 32, 41, 1, face, g.walk, g.playerTime())
		}
		playerOp := op
		if night > 0 {
			r, g, b := riverSceneTint(riverPlayerDarkness(night), dim)
			playerOp.ColorScale.Reset()
			playerOp.ColorScale.Scale(r, g, b, 1)
		}
		playerOp.GeoM.Reset()
		playerOp.GeoM.Scale(2, 2)
		playerOp.GeoM.Translate(float64(cam.px-cam.x-64), float64(cam.py-cam.y-82))
		screen.DrawImage(g.playerLayer, &playerOp)
		if action {
			g.cropGesture(px-ox, py-oy, ox, oy, a)
		}
	})
	for _, fx := range g.effects {
		add((fx.cell.Row+1)*16, func() { g.drawEffect(fx, ox, oy) })
	}
	sort.SliceStable(layers, func(i, j int) bool { return layers[i].foot < layers[j].foot })
	for _, z := range layers {
		z.draw()
	}
	for i := 0; i < 6; i++ {
		blitRiver(g.view, cutRiver(g.art["cloud"], 0, 0, 64, 64), (g.frame/5+i*247)%780-75, i*73%360, float32(clouds*.4))
	}
	screen.DrawImage(g.view, &op)
	g.view = base
	for i := 0; i < int(g.s.Rain()*280); i++ {
		n := int(r.Hash(i))
		blitRiver(screen, g.art["rain"], (n+g.frame*2)%1300-16, (n/100+g.frame*8)%740-16, .92)
	}
	if g.cropReview != nil {
		g.drawCropReview(screen, ox, oy)
		return
	}
	if aimedRock != nil && aimedRock.key != "" {
		tileTrace.rock = riverTileRockTrace{part: *aimedRock}
	}
	g.drawRiverCollision(screen, cam)
	visitor := g.riverHUDAimedVisitor()
	topNotices := g.layoutRiverTopNotice(g.riverHUDText(visitor))
	reservedGrid := g.drawRiverTileGrid(screen, cam, &tileTrace, topNotices.gridY)
	g.riverHUD(screen, cam.x, cam.y, visitor, topNotices, reservedGrid)
	g.drawCropPicker(screen)
	g.drawRiverInventory(screen)
	g.drawFarmPanel(screen)
	g.drawRiverMap(screen)
	g.drawRiverWaypointHUD(screen)
	g.drawRiverSaveNotice(screen)
}

// Keep the transient sprites on the actor's depth layer. The flight ends
// at the selected tile even when the pointer targets a more distant plot.
func (g *riverGame) cropGesture(x, y, ox, oy int, a *toolSwing) {
	target := g.aim.Center()
	tx, ty := int(target.X)-ox, int(target.Y)-oy
	switch a.action {
	case actors.Sow:
		if a.tick < poseTicks || a.tick >= seedLanding {
			return
		}
		grain := cutRiver(g.art["wheat"], 4, 0, 3, 3)
		for i := -1; i <= 1; i++ {
			start := poseTicks + i + 1
			if a.tick < start {
				continue
			}
			t := float64(a.tick-start) / float64(seedLanding-start)
			sx, sy := x+5*g.dir.Col, y-6+4*g.dir.Row
			dx, dy := tx+4*i*g.dir.Row, ty+4*i*g.dir.Col
			xx := float64(sx) + float64(dx-sx)*t
			yy := float64(sy) + float64(dy-sy)*t - float64(28+8*i)*t*(1-t)
			blitRiver(g.view, grain, int(math.Round(xx))-1, int(math.Round(yy))-1, 1)
		}
	case actors.Harvest:
		if a.tick < 2*poseTicks {
			return
		}
		t := float64(a.tick-2*poseTicks) / float64(4*poseTicks)
		lift := 1 - (1-t)*(1-t)
		xx := float64(tx) + float64(x-tx)*lift + float64(12*g.dir.Col+16*g.dir.Row)*4*lift*(1-lift)
		yy := float64(ty) + float64(y-27-ty)*lift
		if a.crop == r.CropWheat {
			blitRiver(g.view, cutRiver(g.art["wheat"], 16, 0, 16, 16), int(math.Round(xx))-8, int(math.Round(yy))-8, float32(min(1, 4*(1-t))))
		} else if t <= .9 {
			g.crop.DrawIcon(g.view, a.crop, false, xx, yy, 1)
		}
	}
}

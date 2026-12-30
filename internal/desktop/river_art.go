package desktop

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// CheckRiverRenderDefinitions validates the native renderer contract without opening
// files, a GPU/window, a save, or consulting the process-global active registry.
func CheckRiverRenderDefinitions(reg *rivercontent.Registry) error {
	if _, err := riverRenderSources(reg); err != nil {
		return err
	}
	return validateOriginalFood()
}

type artSource struct {
	key, name  string
	x, y, w, h int
}

func riverRenderSources(reg *rivercontent.Registry) ([]artSource, error) {
	if reg == nil || len(reg.Objects.Objects) <= int(r.Bloom) {
		return nil, fmt.Errorf("missing River object definitions")
	}
	bank := reg.Terrain.Shore.Atlas
	d := reg.Terrain.Dock
	if d == nil {
		return nil, fmt.Errorf("missing resolved River dock definitions")
	}
	deckSize := dockAtlasExtent(d)
	boat := d.BoatSource
	const building = "Buildings/Buildings/Unique_Buildings/"
	const dec = "Outdoor decoration/"
	const anim = dec + "Outdoor_Decor_Animations/"
	const wet = anim + "Water_Decor_Animations/"
	sources := []artSource{
		{"basket", dec + "Picnic_Basket", 0, 0, 16, 16},
		{"blades", anim + "Grass_Animations/Grass_1_Anim", 0, 0, 128, 16}, {"tuft", anim + "Grass_Animations/Grass_3_Anim", 0, 0, 128, 16}, {"daisy", anim + "Grass_Animations/Flower_Grass_1_Anim", 0, 0, 128, 16},
		{"reed", wet + "Water_Plants/Cattail_1_Anim", 0, 0, 128, 16}, {"lily", wet + "Water_Plants/Lillypad_Green_3_Anim", 0, 0, 128, 16}, {"lotus", wet + "Water_Plants/Lillypad_Red_4_Anim", 0, 0, 128, 16}, {"shoal", wet + "Water_Rocks/Rock_3_Water_Anim", 0, 0, 128, 16},
		{"ripples", "Tiles/Water/Water_Middle_Anim_1", 0, 0, 128, 16}, {"pebbles", "Tiles/Water/Water_Decoration", 0, 0, 48, 16}, {"paving", "Tiles/Pavement_Tiles", 0, 0, 32, 32},
		{"sails", building + "Windmill/Windmill_Sail_Anim", 0, 0, 256, 80},
		{"boat", d.BoatAsset, boat[0], boat[1], boat[2], boat[3]}, {"dock", d.DeckAsset, 0, 0, deckSize.X, deckSize.Y},
		{"details", dec + "Outdoor_Decor", 0, 0, 144, 416},
		{"grass", "Tiles/Grass/Grass_3_Middle", 0, 0, 16, 16}, {"edge", "Tiles/Grass/Grass_Tiles_3", 0, 80, 48, 80}, {"spots", "Tiles/Grass/Path_Decoration", 0, 0, 48, 16},
		{"splash", "Weather effects/Rain_Drop_Impact", 0, 0, 112, 16},
		{"splinter", anim + "Break_Animations/Crate_Anim", 154, 18, 6, 7},
		{"chip", dec + "Outdoor_Decor", 19, 85, 11, 8},
		{"glint", "Player/Tools/Iron/Iron_Tools", 90, 16, 1, 1},
		{"wheat", "Crops/Crops", 80, 16, 32, 16},
		{"materials", "Icons/No Outline/Resources_Icons_NO_Outline", 0, 64, 16, 16},
		{surfaceStoneArt, dec + "Ores", 0, 0, 16, 16},
		{surfaceOreArt, dec + "Ores", 0, 16, 16, 16},
		{surfaceStoneIcon, "Icons/No Outline/Resources_Icons_NO_Outline", 0, 80, 16, 16},
		{surfaceOreIcon, "Icons/No Outline/Resources_Icons_NO_Outline", 0, 16, 16, 16},
		{"dirt", "Tiles/Grass/Grass_Tiles_1", 0, 80, 48, 80},
		{"dry", "Tiles/FarmLand/FarmLand_Tile", 0, 0, 112, 128}, {"wet", "Tiles/FarmLand/FarmLand_Wet_Tile", 0, 0, 112, 128},
		{"water", "Tiles/Water/Water_Middle", 0, 0, 16, 16}, {"bank", bank.Asset, bank.X, bank.Y, bank.Width, bank.Height},
		{"bridge", "Tiles/Bridge/Bridge_Wood_1", 0, 12, 48, 48}, {"falls", "Tiles/Waterfall/Waterfall_3", 0, 0, 288, 80},
		{"cloud", "Weather effects/Clouds", 0, 0, 128, 128}, {"rain", "Weather effects/Rain_Drop", 0, 0, 16, 16},
	}
	if rim := d.Rim; rim != nil {
		size := dockRimExtent(rim)
		sources = append(sources, artSource{"shore-dock-rim", rim.Asset, 0, 0, size.X, size.Y})
	}
	// GPU caches, overlays, and fixed simulation effects use internal keys;
	// authored textures must never silently replace an engine-owned texture.
	internal := map[string]bool{"pickaxe": true, "axe": true, "hoe": true, "wateringCan": true, "hotbarFood": true, "kitchen-stove": true, "town-world-cobble": true, "contactHoe": true, "contactPour": true, riverPenTrough: true, riverPenEggNest: true, "lampDusk": true, "lampNight": true}
	for i, a := range sources {
		if a.key != "bank" && a.key != "dock" && a.key != "boat" && a.key != "shore-dock-rim" {
			sources[i].name += ".png"
		}
		internal[a.key] = true
	}
	type minFrame struct {
		id   string
		w, h int
	}
	// Some simulation effects reuse authored textures in addition to object draws.
	// Validate their frames up front, not by an out-of-bounds cut during a play session.
	needed := []minFrame{{"flowers", 80, 80}, {"path", 16, 16}, {"hay", 1, 1}, {"leaf.oak", 1, 1}, {"leaf.birch", 1, 1}, {reg.Objects.Objects[r.Bloom].Sprite, 64, 48}}
	dimensions := map[string][2]int{}
	for _, sp := range reg.Objects.Sprites {
		if internal[sp.ID] || strings.HasPrefix(sp.ID, "shore-") {
			return nil, fmt.Errorf("object sprite %q collides with reserved desktop art key", sp.ID)
		}
		q := sp.Source
		dimensions[sp.ID] = [2]int{q[2], q[3]}
		sources = append(sources, artSource{sp.ID, sp.Path, q[0], q[1], q[2], q[3]})
	}
	for _, d := range needed {
		sz := dimensions[d.id]
		if sz[0] < d.w || sz[1] < d.h {
			return nil, fmt.Errorf("built-in River effect needs object sprite %q >= %dx%d, found %dx%d", d.id, d.w, d.h, sz[0], sz[1])
		}
	}
	return sources, nil
}

func (g *riverGame) loadRiver(path string) error {
	g.penPathCache = riverPenPathCache{}
	g.soilChunks.resetArt()
	g.grassBatch = riverGrassBatch{}
	g.wind.init(rivercontent.Active())
	sources, err := riverRenderSources(rivercontent.Active())
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	g.soilAtlas.clear()
	g.art = map[string]*e.Image{}
	if err := g.loadOriginalFood(); err != nil {
		return err
	}
	g.artSourcePaths = map[string]string{}
	var penRimSources riverPenRimSources
	for _, a := range sources {
		sourcePath := a.name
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
		if a.key == "blades" || a.key == "tuft" || a.key == "daisy" || a.key == "flowers" || a.key == r.ObjectSpecFor(r.Bloom).Sprite || a.key == r.ObjectSpecFor(r.Weed).Sprite {
			for sy := 0; sy+16 <= a.h; sy += 16 {
				for sx := 0; sx+16 <= a.w; sx += 16 {
					g.rememberBrush(a.key, im, image.Rect(a.x+sx, a.y+sy, a.x+sx+16, a.y+sy+16))
				}
			}
		}
		g.wind.remember(a.key, im, image.Rect(a.x, a.y, a.x+a.w, a.y+a.h))
		src := e.NewImageFromImage(im)
		g.art[a.key] = src.SubImage(image.Rect(a.x, a.y, a.x+a.w, a.y+a.h)).(*e.Image)
		if riverSoilLayerIndex(a.key) >= 0 {
			g.soilAtlas.install(a.key, g.art[a.key], im)
		}
		g.soilChunks.rememberArt(a.key, g.art[a.key], im, image.Rect(a.x, a.y, a.x+a.w, a.y+a.h))
		if a.key == "grass" {
			g.grassBatch.rememberArt(g.art[a.key], im)
		}
		g.artSourcePaths[a.key] = sourcePath
		penRimSources.remember(a.key, im, image.Rect(a.x, a.y, a.x+a.w, a.y+a.h))
		if a.key == "dock" {
			dock := rivercontent.Active().Terrain.Dock
			if len(dock.Trim) > 0 {
				if len(dock.TrimKeyColors) == 0 {
					g.dockTrim = g.art[a.key]
				} else {
					g.dockTrim = e.NewImageFromImage(keyDockMatte(im, image.Rect(0, 0, a.w, a.h), dock.TrimKeyColors))
				}
			}
		}
		if a.key == r.ObjectSpecFor(r.Lamp).Sprite && a.name == "Outdoor decoration/Lanter_Posts.png" && a.x == 0 && a.y == 0 && a.w == 16 && a.h == 48 && cfg.Width >= 48 && cfg.Height >= 48 && riverLampFramesValid(im) {
			g.art["lampDusk"] = cutRiver(src, 16, 0, 16, 48)
			g.art["lampNight"] = cutRiver(src, 32, 0, 16, 48)
		}
	}
	g.loadRiverPenRimAtlas(penRimSources)
	if !g.hiveBeeAtlas.bind(g.art["hive.bees"]) {
		return fmt.Errorf("sai kích thước hình ong: cần 64×32 hive.bees")
	}
	g.loadRiverPenDecor(root)
	if err := g.loadTownFrames(root, rivercontent.Active().Town.Frames); err != nil {
		return err
	}
	if err := g.loadYardAnimals(root, rivercontent.Active().TownAnimals); err != nil {
		return err
	}
	if err := g.loadTownLoops(root, &rivercontent.Active().Town); err != nil {
		return err
	}
	if err := g.loadTownBoundaryFrames(root, &rivercontent.Active().Town); err != nil {
		return err
	}
	if err := g.loadTownLocalArt(root, rivercontent.Active().Town.Art); err != nil {
		return err
	}
	g.collectionNatureReady = collectionNativeAssetsReady(root, &rivercontent.Active().Town)
	if err := g.loadTownFloors(root, &rivercontent.Active().Town); err != nil {
		return err
	}
	// Older slim installations retain the registered standard paving if the optional inset is absent.
	if in := rivercontent.Active().Town.PlazaInlay; in != nil {
		if tile := townInlayImage(root, in); tile != nil {
			g.art["town-world-cobble"] = e.NewImageFromImage(tile)
			g.artSourcePaths["town-world-cobble"] = in.Asset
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
	// Optional native UI crop, approved by Dot-On from the original atlas.
	// An absent optional art file does not invalidate older local packs.
	const stovePath = "Buildings/House_Decor/Kitchen_Furniture.png"
	if sheet := localart.ReadPNG(root, stovePath, 112, 96); sheet != nil {
		g.art["kitchen-stove"] = cutRiver(e.NewImageFromImage(sheet), 0, 0, 16, 32)
		g.artSourcePaths["kitchen-stove"] = stovePath
	}
	g.fishingSprites = actors.LoadFishing(path)
	var report actors.Report
	g.actors, report = actors.Load(path)
	g.cast, err = actors.LoadTownCast(path, &rivercontent.Active().TownLife)
	if err != nil {
		return err
	}
	var animals int
	g.crop, _ = cropart.LoadRiver(path)
	g.animals, animals = animalart.Load(path)
	if err := g.loadInteriorArt(root); err != nil {
		g.interiorArtError = err
		if g.s.InInterior() {
			return err
		}
	}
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
	spec := r.ObjectSpecFor(o.Kind)
	key := spec.Sprite
	if o.Kind == r.Hive {
		candidate := riverHiveSpriteKey(o)
		if a[candidate] != nil {
			key = candidate
		}
	}
	im := a[key]
	if o.Kind == r.Lamp && lampKey != "lamp" && a[lampKey] != nil {
		im = a[lampKey]
	}
	v := o.Anchor()
	x, y := int(v.X)-ox+spec.DrawShift[0], int(v.Y)-oy+r.Tile/2+spec.DrawShift[1]
	if o.IsCustomPen() {
		// Custom Foot is already the house anchor (old Standard A-64px).
		x, y = int(v.X)-ox, int(v.Y)-oy+r.Tile/2
	}
	if o.IsTree() {
		visual, treeImage := g.treeVisualFor(o)
		if treeImage == nil {
			return
		}
		dx, dy := visual.origin(o.Anchor(), ox, oy)
		// Ghosts/exports use the exact same stage and pivot, with no impact.
		live := g.view != g.ghost
		if live {
			snap := g.treeFXSnapshot(o)
			tip := g.treeFX.tip(g.s, snap, g.treeReduced(), g.treeRenderExport)
			if tip != 0 {
				riverTreeFXDrawBands(g.view, treeImage, dx, dy, 0, visual.pin, float64(tip), alpha)
				return
			}
			if !g.treeRenderExport && !g.treeReduced() && g.wind.drawPlant(g.view, treeImage, visual.key, dx, dy, dx+ox, dy+oy, alpha) {
				return
			}
		}
		blitRiver(g.view, treeImage, dx, dy, alpha)
		return
	}
	shape := r.ContentGroundKind(o.Kind)
	switch {
	case shape == "gate":
		hinge := g.s.GateGroundAt(o.Foot)
		// Use only native pixels inside this gate cell: a shifted end cap
		// cannot paint a fictitious beam into a neighboring empty tile.
		src, target := riverGateArtPlan(hinge)
		atlas := a[rivercontent.Active().Objects.Gate.Sprite]
		cols := atlas.Bounds().Dx() / r.Tile
		img := cutRiver(atlas, hinge.Tile%cols*r.Tile+src.Min.X, hinge.Tile/cols*r.Tile+src.Min.Y, src.Dx(), src.Dy())
		blitRiver(g.view, img, x-r.Tile/2+target.Min.X, y-r.Tile+target.Min.Y, alpha)
		return
	case shape == "fence":
		g.drawRiverFence(o.Foot, x-r.Tile/2, y-r.Tile, alpha)
		return
	case o.Kind == r.Bloom:
		im = cutRiver(im, int(r.Hash(o.Foot.ID())%4)*16, 32, 16, 16)
	}
	if o.Kind.Pen() && !o.IsCustomPen() && g.view == g.ghost {
		for p := range o.Cells {
			if id, ok := penRail(o, p); ok {
				blitRiver(g.view, g.railArt(id), p.Col*16-ox, p.Row*16-oy, alpha)
			}
		}
	}
	if (o.Kind == r.Bloom || o.Kind == r.Weed) && g.view != g.ghost {
		dx, dy := x-im.Bounds().Dx()/2, y-im.Bounds().Dy()
		g.nativeBrush(g.view, im, key, dx, dy, dx+ox, dy+oy, o.Kind == r.Bloom, alpha)
	} else {
		blitRiver(g.view, im, x-im.Bounds().Dx()/2, y-im.Bounds().Dy(), alpha)
	}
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
	if o.IsTree() {
		return o.TreeGround().Key
	}
	return r.ObjectSpecFor(o.Kind).Sprite
}

// Sort by contact with the ground, not the lower edge of the shadow.
func groundY(o r.Object) int {
	if o.IsCustomPen() {
		return int(o.Anchor().Y) + r.Tile/2
	}
	return int(o.Anchor().Y) + r.ObjectSpecFor(o.Kind).SortY
}

func (g *riverGame) railArt(tile int) *e.Image {
	sheet := g.art[rivercontent.Active().Objects.Fence.Sprite]
	cols := sheet.Bounds().Dx() / r.Tile
	return cutRiver(sheet, tile%cols*r.Tile, tile/cols*r.Tile, r.Tile, r.Tile)
}

func railTile(p r.Cell, connected func(r.Cell) bool) int {
	return r.FenceTile(riverRailMask(p, connected))
}
func penRail(o r.Object, p r.Cell) (int, bool) {
	onRail := func(q r.Cell) bool { return r.PenRailPresent(o, q) }
	if !onRail(p) {
		return 0, false
	}
	return railTile(p, onRail), true
}
func absRiver(x int) int { return max(-x, x) }
func (g *riverGame) Draw(screen *e.Image) {
	g.drawRequestedFarmJPEG()
	if t := &g.footBrush; t.n != 0 && (t.owner != g.s || g.s == nil || t.town != g.s.InTown()) {
		t.n = 0
	}
	if p := g.cropReview; p != nil && p.capture != "" && !p.done {
		frame := e.NewImage(1280, 720)
		g.drawRiverFrame(frame)
		g.drawOriginalDiscoveryFX(frame)
		g.drawRiverRealtimeStatus(frame)
		p.err = p.write(frame)
		p.done = true
		screen.DrawImage(frame, nil)
		frame.Deallocate()
		return
	}
	g.drawRiverFrame(screen)
	g.drawOriginalDiscoveryFX(screen)
	g.drawRiverRealtimeStatus(screen)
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
	g.wind.begin(g.frame, g.s.Rain())
	g.drawn = true
	if g.s.InInterior() {
		g.drawInteriorFrame(screen)
		return
	}
	if g.s.InTown() {
		g.drawTownFrame(screen)
		return
	}
	cam := g.cameraPixels()
	ox, oy := cam.x/2, cam.y/2
	tileTrace := g.drawFarmScene(screen, cam, 640, 360, 2, false)
	if g.cropReview != nil {
		g.drawCropReview(screen, ox, oy)
		return
	}
	g.drawRiverCollision(screen, cam)
	visitor := g.riverHUDAimedVisitor()
	topNotices := g.layoutRiverTopNotice(g.riverHUDText(visitor))
	reservedGrid := g.drawRiverTileGrid(screen, cam, &tileTrace, topNotices.gridY)
	g.riverHUD(screen, cam.x, cam.y, visitor, topNotices, reservedGrid)
	g.drawMiningFeel(screen, cam)
	g.drawCropPicker(screen)
	g.drawRiverInventory(screen)
	g.drawFarmPanel(screen)
	g.drawSiloPanel(screen)
	g.drawHivePanel(screen)
	g.drawWarehousePanel(screen)
	g.drawResidentOrders(screen)
	g.drawRiverMap(screen)
	g.drawRiverWaypointHUD(screen)
	g.drawFishingHUD(screen)
	g.drawFishingPanel(screen)
	g.drawCollectionPanel(screen)
	g.drawRiverSaveNotice(screen)
}

// drawFarmScene is the shared actual terrain/soil/actor/building pipeline.
// Export renders the entire map in one depth queue at native scale; only
// viewport UI, aim guides, cutaway alpha and transient tool FX are omitted.
func (g *riverGame) drawFarmScene(screen *e.Image, cam riverCamera, width, height int, scale float64, export bool) riverTileSourceTrace {
	return g.drawFarmSceneCropQueue(screen, cam, width, height, scale, export, false)
}

// forceLegacyCrops is an internal exact A/B oracle, not a gameplay setting.
// Full-map exports always keep the original closure queue.
func (g *riverGame) drawFarmSceneCropQueue(screen *e.Image, cam riverCamera, width, height int, scale float64, export, forceLegacyCrops bool) riverTileSourceTrace {
	previousTreeExport := g.treeRenderExport
	g.treeRenderExport = export
	defer func() { g.treeRenderExport = previousTreeExport }()
	ox, oy := cam.x/2, cam.y/2
	base := g.view
	// The inset camera exposes only in-map cells in the playable region.
	// Clear the backing when a HUD-covered strip lies outside the map,
	// so reused textures cannot leave a previous world's pixels there.
	if !export && (ox < 0 || oy < 0 || ox+width > r.Cols*r.Tile || oy+height > r.Rows*r.Tile) {
		base.Fill(mocLaBack)
	}
	clouds := g.s.Clouds()
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Scale(scale, scale)
	night := float32(math.Min(1, math.Max(0, math.Cos(g.s.Hour()*math.Pi/12)*2+.25)))
	lampKey := riverLampArtKey(night)
	dim := float32(clouds) * .18
	red, green, blue := riverSceneTint(night, dim)
	op.ColorScale.Scale(red, green, blue, 1)
	op.GeoM.Translate(-float64(cam.x%2)*scale/2, -float64(cam.y%2)*scale/2)
	lampLighting := riverLampLighting{screen: screen, scene: op, night: night, dim: dim}
	// Debug source data lives in this Draw only: no off-screen re-resolution,
	// no cached previous aim, and no tracing work on unselected terrain.
	var tileTrace riverTileSourceTrace
	inspectTile := !export && g.riverTileGridVisible() && g.aim.Valid()
	var customPenStatus map[int]r.PenRenderStatus
	var penPathPlans map[int]penPathPlan
	var penRoadJoins map[r.Cell]bool
	if forceLegacyCrops || export {
		customPenStatus = g.customPenRenderStatus()
		penPathPlans = g.penPathPlans(customPenStatus)
		penRoadJoins = g.penRoadJoins(customPenStatus, penPathPlans)
	} else {
		customPenStatus, penPathPlans, penRoadJoins = g.penSceneGeometry()
	}
	g.drawRiverGroundPass(ox, oy, width, height, inspectTile, &tileTrace, penRoadJoins)
	// The lower wood overhang crosses into water cells. All animated water and
	// shoreline detail must already have been drawn before laying down the pilings.
	var dockTrace *riverTileSourceTrace
	if inspectTile {
		dockTrace = &tileTrace
	}
	g.drawLakeDockTrim(ox, oy, dockTrace)
	var soilTrace *riverTileSoilTrace
	if inspectTile {
		soilTrace = &tileTrace.soil
	}
	g.drawRiverPenGroundInView(ox, oy, width, height, penPathPlans)
	g.drawCustomPenGroundInView(customPenStatus, ox, oy, width, height, penPathPlans)
	g.fieldsInView(ox, oy, width, height, soilTrace)
	if !export {
		g.drawFishingStand(base, ox, oy)
	}
	// All freestanding sprites share one stable depth queue. Low vegetation
	// and pathways have already been painted below the feet.
	legacyDepth := export || forceLegacyCrops || ox < 0 || oy < -riverFarmTopOverscan || width < 0 || height < 0 || width > 640 || height > 360
	var layers []riverFarmDepthLayer
	if legacyDepth {
		layers = make([]riverFarmDepthLayer, 0, 128)
	} else {
		layers = g.farmDepthScratch[:0]
		// Detach during use and clear every captured reference, including panic.
		g.farmDepthScratch = nil
		defer func() {
			clear(layers)
			if cap(layers) <= riverFarmDepthScratchMax {
				g.farmDepthScratch = layers[:0]
			}
		}()
	}
	add := func(y int, draw func()) { layers = append(layers, riverFarmDepthLayer{foot: y, draw: draw}) }
	// Crop feet still use the exact same world depth as player and props.
	// Normal viewport rows are already sorted, so collect value snapshots
	// once and merge them with the stable noncrop queue during drawing.
	var crops []riverFarmCropLayer
	if legacyDepth {
		// Preserve the old enqueue/sort path for full JPEG and odd viewports.
		for row := max(0, oy/16); row <= min(r.Rows-1, (oy+height+64)/16); row++ {
			for col := max(0, (ox-32)/16); col <= min(r.Cols-1, (ox+width+32)/16); col++ {
				p := r.At(row, col)
				f := g.s.Fields[p.ID()]
				if f.Bare || !f.Planted {
					continue
				}
				c := riverFarmCropLayer{p, f}
				add(c.foot(), func() { g.drawFarmCropLayer(c, ox, oy, export) })
			}
		}
	} else {
		if g.farmCropScratch == nil {
			g.farmCropScratch = make([]riverFarmCropLayer, 0, riverFarmCropScratchMax)
		}
		crops = collectRiverFarmCrops(g.farmCropScratch[:0], g.s.Fields, ox, oy, width, height)
		// Keep only the bounded value buffer. There is no held plot reference.
		defer func() { clear(crops); g.farmCropScratch = crops[:0] }()
	}
	gate := r.FarmTownGate()
	add(int(gate.Center().Y)+townSignOffsetY, func() { g.drawTownTravelSign(g.view, gate, ox, oy) })
	boatPos := dockBoatTopLeft(r.DockBounds(), rivercontent.Active().Terrain.Dock)
	boat := g.art["boat"]
	add(boatPos.Y+boat.Bounds().Dy()-1, func() { blitRiver(g.view, boat, boatPos.X-ox, boatPos.Y-oy, 1) })
	for j := 0; j < 3; j++ {
		p, motion := riverLakeDuckPose(j, g.frame)
		add(int(p.Y), func() {
			g.animals.DrawMotion(g.view, farm.Duck, p.X-float64(ox), p.Y-float64(oy), 1, float64(g.frame)/60, j, motion, 0, false)
		})
	}
	px, py := cam.px/2, cam.py/2
	var aimedRock *riverTilePart
	for i, o := range g.s.Objects {
		v := o.Anchor()
		x, y := int(v.X)-ox, int(v.Y)-oy
		if x < -100 || x > width+100 || y < -20 || y > height+210 {
			// A Custom pasture may extend far beyond its house. Do not
			// clip its inhabitants just because the house is offscreen.
			if o.IsCustomPen() {
				g.queueCustomPenEntities(i, o, customPenStatus[i], ox, oy, width, height, add)
			}
			continue
		}
		if o.Kind == r.Picnic || o.Kind == r.Path || o.Kind == r.Bloom || o.Kind == r.Weed {
			g.riverObject(o, ox, oy, 1)
			continue
		}
		foot := groundY(o)
		if o.IsTree() && g.wind.active() && !export {
			visual, im := g.treeVisualFor(o)
			if im != nil {
				wx, wy := visual.origin(o.Anchor(), 0, 0)
				if leaf, ok := g.wind.leafFrom(visual.key, g.wind.farmLeaf(o), im, wx, wy, ox, oy); ok {
					g.wind.offer(leaf)
				}
			}
		}
		alpha := float32(1)
		sprite := g.art[riverSpriteKey(o)]
		if o.IsTree() {
			_, sprite = g.treeVisualFor(o)
		}
		if !export && (i == g.moving || sprite != nil && o.Solid() && math.Abs(v.X-g.s.Player.X) < float64(o.FootprintSpec().Width*8+10) && foot > py && foot-py < sprite.Bounds().Dy()) {
			alpha = .45
		}
		// Capture the value only after visibility culling. Capturing the range
		// variable itself makes every Object escape, even when it is culled.
		if inspectTile && o.Kind == r.Rock && o.Foot == g.aim && r.Land(o.Foot) < r.Water {
			// Only the aimed world object, not the generic ghost/FX draw,
			// can produce this part. Don't close over the stack terrain trace.
			part := new(riverTilePart)
			aimedRock = part
			drawObject := o
			add(foot, func() { g.riverObjectWithLamp(drawObject, ox, oy, alpha, lampKey, part) })
		} else if legacyDepth {
			drawObject := o
			add(foot, func() { g.drawLitFarmObject(drawObject, ox, oy, alpha, lampKey, lampLighting) })
		} else {
			// The state/objects cannot change during this synchronous Draw;
			// keep index + alpha, not an escaping Object copy and callback.
			layers = append(layers, riverFarmDepthLayer{foot: foot, object: i + 1, alpha: alpha})
		}
		if !o.Kind.Pen() {
			continue
		}
		if o.IsCustomPen() {
			g.queueCustomPenEntities(i, o, customPenStatus[i], ox, oy, width, height, add)
			// Integrated rail art and old pen-relative decorative props
			// belong to Standard only. Standalone fences/gates already
			// participate in the shared world depth queue.
			continue
		}
		g.queueRiverPenProps(i, o, ox, oy, alpha, lampKey, lampLighting, add)
		g.queueRiverLivestock(i, o, ox, oy, width, height, add)
		for p := range o.Cells {
			id, ok := penRail(o, p)
			if !ok {
				continue
			}
			add((p.Row+1)*16, func() {
				blitRiver(g.view, g.railArt(id), p.Col*16-ox, p.Row*16-oy, alpha)
			})
		}
	}
	for n := range g.s.SurfaceResources {
		v := n.Anchor.Center()
		x, y := int(v.X)-ox, int(v.Y)-oy
		if x < -16 || x > g.view.Bounds().Dx()+16 || y < -16 || y > g.view.Bounds().Dy()+16 {
			continue
		}
		if im := g.art[surfaceRockArt(n.Item)]; im != nil {
			add(int(v.Y)+r.Tile/2, func() {
				blitRiver(g.view, im, x-im.Bounds().Dx()/2+g.miningRecoil(n), y+r.Tile/2-im.Bounds().Dy(), 1)
			})
		}
	}
	for _, leaf := range g.wind.leaves[:g.wind.n] {
		add(leaf.depth, func() { g.drawWindLeaf(g.view, leaf, ox, oy) })
	}
	if visitor, present := g.riverVisitorAnimation(); present {
		add(int(visitor.Position.Y), func() {
			g.actors.DrawNPC(g.view, 0, visitor.Position.X-float64(ox), visitor.Position.Y-float64(oy), 1, visitor.Facing, visitor.Walking, visitor.Column)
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
		action := !export && a != nil && g.actors.DrawAction(g.playerLayer, 32, 41, face, a.action, a.tick/poseTicks)
		if !action && (export || !g.drawFishingPose(g.playerLayer, face)) {
			g.actors.DrawPlayer(g.playerLayer, 32, 41, 1, face, g.walk, g.playerTime())
		}
		if !export {
			g.drawFishingLine(g.playerLayer)
		}
		playerOp := op
		if night > 0 {
			r, g, b := riverSceneTint(riverPlayerDarkness(night), dim)
			playerOp.ColorScale.Reset()
			playerOp.ColorScale.Scale(r, g, b, 1)
		}
		playerOp.GeoM.Reset()
		playerOp.GeoM.Scale(scale, scale)
		playerOp.GeoM.Translate(float64(cam.px-cam.x-64)*scale/2, float64(cam.py-cam.y-82)*scale/2)
		screen.DrawImage(g.playerLayer, &playerOp)
		if action && !g.mmoPoseOnly {
			g.cropGesture(px-ox, py-oy, ox, oy, a)
		}
	})
	for _, drop := range g.s.WoodDrops {
		x, y := int(math.Round(drop.Pos.X))-ox, int(math.Round(drop.Pos.Y))-oy
		if x < -16 || x > g.view.Bounds().Dx()+16 || y < -16 || y > g.view.Bounds().Dy()+16 {
			continue
		}
		add(int(math.Round(drop.Pos.Y)), func() { blitRiver(g.view, g.art["materials"], x-8, y-10-drop.Height(), 1) })
	}
	if !export {
		g.treeFX.queueOn(g.s, func() *e.Image { return g.view }, g.art, ox, oy, g.treeReduced(), export, add)
		g.hiveBees.visit(g.s, ox, oy, width, height, g.treeReduced(), export, func(p riverHiveBeePose) {
			add(p.depth, func() { g.hiveBeeAtlas.draw(g.view, p, ox, oy) })
		})
		for _, fx := range g.effects {
			add((fx.cell.Row+1)*16, func() { g.drawEffect(fx, ox, oy) })
		}
	}
	drawRiverFarmDepthObjects(crops, layers, func(c riverFarmCropLayer) { g.drawFarmCropLayer(c, ox, oy, export) },
		func(i int, alpha float32) { g.drawLitFarmObject(g.s.Objects[i], ox, oy, alpha, lampKey, lampLighting) })
	if export {
		// Same existing cloud sprite/tint, one world-sized deterministic plane.
		// Camera-local transient leaves are omitted rather than tiled.
		count := 6 * farmJPEGWidth * farmJPEGHeight / (640 * 360)
		for i := 0; i < count; i++ {
			seed := uint64(r.Hash(i + 401))
			x := int((seed+uint64(max(0, g.frame/5)))%uint64(farmJPEGWidth+128)) - 64 - ox
			y := int((seed/101+uint64(i*73))%uint64(farmJPEGHeight+64)) - 32 - oy
			if x >= -64 && y >= -64 && x < width && y < height {
				blitRiver(g.view, cutRiver(g.art["cloud"], 0, 0, 64, 64), x, y, float32(clouds*.4))
			}
		}
	} else {
		for i := 0; i < 6; i++ {
			blitRiver(g.view, cutRiver(g.art["cloud"], 0, 0, 64, 64), (g.frame/5+i*247)%780-75, i*73%360, float32(clouds*.4))
		}
	}
	screen.DrawImage(g.view, &op)
	g.view = base
	if export {
		// Native-scale rain: same art and approximate density per world area.
		// Use stable world positions and one frozen frame, not camera copies.
		// The rain atlas contains thin one-pixel diagonals. Half-scale
		// nearest filtering can erase them completely. Preserve its original
		// pixels and match the ordinary *display* pixel density instead.
		count := int(g.s.Rain() * 280 * float64(farmJPEGWidth*farmJPEGHeight) / float64(1280*720))
		for i := 0; i < count; i++ {
			n := uint64(r.Hash(i))
			x := int((n/7+uint64(max(0, g.frame)))%uint64(farmJPEGWidth+16)) - 8 - ox
			y := int((n/100+uint64(max(0, g.frame*4)))%uint64(farmJPEGHeight+10)) - 5 - oy
			if x < -16 || y < -16 || x >= width || y >= height {
				continue
			}
			blitRiver(screen, g.art["rain"], x, y, .92)
		}
	} else {
		for i := 0; i < int(g.s.Rain()*280); i++ {
			n := int(r.Hash(i))
			blitRiver(screen, g.art["rain"], (n+g.frame*2)%1300-16, (n/100+g.frame*8)%740-16, .92)
		}
	}
	if aimedRock != nil && aimedRock.key != "" {
		tileTrace.rock = riverTileRockTrace{part: *aimedRock}
	}
	return tileTrace
}

// Keep the transient sprites on the actor's depth layer. The flight ends
// at the selected tile even when the pointer targets a more distant plot.
func (g *riverGame) cropGesture(x, y, ox, oy int, a *toolSwing) {
	g.cropGestureAt(x, y, ox, oy, a, g.aim, g.dir)
}

func (g *riverGame) cropGestureAt(x, y, ox, oy int, a *toolSwing, cell, dir r.Cell) {
	target := cell.Center()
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
			sx, sy := x+5*dir.Col, y-6+4*dir.Row
			dx, dy := tx+4*i*dir.Row, ty+4*i*dir.Col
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
		xx := float64(tx) + float64(x-tx)*lift + float64(12*dir.Col+16*dir.Row)*4*lift*(1-lift)
		yy := float64(ty) + float64(y-27-ty)*lift
		if a.crop == r.CropWheat {
			blitRiver(g.view, cutRiver(g.art["wheat"], 16, 0, 16, 16), int(math.Round(xx))-8, int(math.Round(yy))-8, float32(min(1, 4*(1-t))))
		} else if t <= .9 {
			g.crop.DrawIcon(g.view, a.crop, false, xx, yy, 1)
		}
	}
}

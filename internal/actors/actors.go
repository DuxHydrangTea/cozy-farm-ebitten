// Package actors draws optional, locally installed character art. No artwork is
// embedded, downloaded, copied or discovered automatically. The supplied root
// is the assets directory itself; an empty root is the procedural-only mode.
package actors

import (
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
)

const (
	cell    = 64
	strips  = 6 // three idle directions and three walking directions
	columns = 6
	maxFile = 16 << 20
)

type spec struct {
	name string
	w, h int
}

const pw, ph = 576, 3584

const toolRows = 12
const actionRows = toolRows + 6

var tools = spec{"Player/Tools/Iron/Iron_Tools.png", columns * cell, toolRows * cell}
var playerClip = image.Rect(0, 0, columns*cell, (strips+actionRows)*cell)
var player = spec{"Player/Player_Base/Player_Base_animations.png", pw, ph}

// Layer ordering is character_player.odin's; trousers and shirt are required.
var clothes = [...]string{
	"Player/Legs/Farmer_Pants/Farmer_Pants_1_Blue.png",
	"Player/Feet/Shoes_1_Brown.png",
	"Player/Chest/OG_Shirt/Shirt_1_Green.png",
	"Player/Hands/Hands_1_Bare.png",
	"Player/Head/Hair_1/Hair_1_Brown.png",
}
var villagers = [...]spec{
	{"NPCs (Premade)/Chef_Chloe.png", 384, 448}, {"NPCs (Premade)/Lumberjack_Jack.png", 384, 640},
	{"NPCs (Premade)/Farmer_Buba.png", 384, 832}, {"NPCs (Premade)/Farmer_Bob.png", 384, 832},
	{"NPCs (Premade)/Miner_Mike.png", 384, 640}, {"NPCs (Premade)/Fisherman_Fin.png", 576, 832},
	{"NPCs (Premade)/Bartender_Katy.png", 384, 448},
}

// Report contains counts only; never log private filenames or paths.
type Report struct{ PlayerLayers, NPCs int }
type source struct {
	player *image.RGBA
	npc    [len(villagers)]*image.RGBA
}

var used = image.Rect(0, 0, columns*cell, strips*cell)

// readClip rejects invalid dimensions before allocating the full decoded image.
// Pack tool poses followed by two bare-handed gestures.
func readClip(root *os.Root, s spec) *image.RGBA {
	f, e := root.Open(s.name)
	if e != nil {
		return nil
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxFile {
		return nil
	}
	config, e := png.DecodeConfig(io.LimitReader(f, maxFile))
	if e != nil || config.Width != s.w || config.Height != s.h {
		return nil
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return nil
	}
	p, e := png.Decode(io.LimitReader(f, maxFile))
	if e != nil || p.Bounds() != image.Rect(0, 0, s.w, s.h) {
		return nil
	}
	bounds := used
	if s.h == ph {
		bounds = playerClip
	} else if s == tools {
		bounds = p.Bounds()
	}
	clip := image.NewRGBA(bounds)
	if s.h == ph {
		draw.Draw(clip, used, p, image.Point{}, draw.Src)
		// Reuse the arm sweep without the axe, then the two-handed lift.
		for action, row := range [...]int{32, 35, 38, 41, 32, 26} {
			y := (strips + 3*action) * cell
			draw.Draw(clip, image.Rect(0, y, bounds.Max.X, y+3*cell), p, image.Pt(0, row*cell), draw.Src)
		}
	} else {
		draw.Draw(clip, bounds, p, image.Point{}, draw.Src)
	}
	return clip
}

func loadCPU(rootPath string) (source, Report) {
	var out source
	var stats Report
	if rootPath == "" {
		return out, stats
	}
	root, e := os.OpenRoot(rootPath)
	if e != nil {
		return out, stats
	}
	defer root.Close()
	if body := readClip(root, player); body != nil {
		gear := readClip(root, tools)
		count := 1
		ok := true
		for i, name := range clothes {
			layer := readClip(root, spec{name, pw, ph})
			if layer == nil {
				if i == 0 || i == 2 {
					ok = false
					break
				}
				continue
			}
			draw.Draw(body, playerClip, layer, image.Point{}, draw.Over)
			if i == 2 && gear != nil {
				for row := 0; row < toolRows; row++ {
					area := image.Rect(0, (strips+row)*cell, columns*cell, (strips+row+1)*cell)
					src := image.Pt(0, row*cell)
					if row%3 == 2 {
						// On the back view the handle passes behind the player.
						draw.Draw(gear, area.Sub(image.Pt(0, strips*cell)), body, area.Min, draw.Over)
					}
					draw.Draw(body, area, gear, src, draw.Over)
				}
			}
			count++
		}
		if ok {
			out.player = body
			stats.PlayerLayers = count
		}
	}
	for id, s := range villagers {
		if out.npc[id] = readClip(root, s); out.npc[id] != nil {
			stats.NPCs++
		}
	}
	return out, stats
}

type sheet struct {
	im     *ebiten.Image
	frames [][columns]*ebiten.Image
}
type Sprites struct {
	player sheet
	npc    [len(villagers)]sheet
}

var npcNativeFrame = image.Rect(16, 8, 48, 41)

func upload(src *image.RGBA, npc bool) (s sheet) {
	if src == nil {
		return
	}
	s.im = ebiten.NewImageFromImage(src)
	s.frames = make([][columns]*ebiten.Image, src.Bounds().Dy()/cell)
	for r := range s.frames {
		for c := 0; c < columns; c++ {
			rect := image.Rect(0, 0, 64, 64)
			if npc {
				rect = npcNativeFrame
			}
			rect = rect.Add(image.Pt(c*cell, r*cell))
			s.frames[r][c] = s.im.SubImage(rect).(*ebiten.Image)
		}
	}
	return
}

// Load reads only known asset filenames under the chosen directory. Each NPC
// fails independently; a player missing body, pants or shirt stays procedural.
func Load(rootPath string) (*Sprites, Report) {
	a, report := loadCPU(rootPath)
	sprites := new(Sprites)
	sprites.player = upload(a.player, false)
	for i := range a.npc {
		sprites.npc[i] = upload(a.npc[i], true)
	}
	return sprites, report
}

// Close releases parent GPU images; subimages share that storage.
func (s *Sprites) Close() {
	if s == nil {
		return
	}
	if s.player.im != nil {
		s.player.im.Deallocate()
	}
	for i := range s.npc {
		if s.npc[i].im != nil {
			s.npc[i].im.Deallocate()
		}
	}
	*s = Sprites{}
}

type frame struct {
	row, col int
	mirror   bool
}

func playerFrame(facing int, walk bool, elapsed float64) frame {
	var f frame
	switch facing {
	case farm.East:
		f.row = 1
	case farm.West:
		f.row, f.mirror = 1, true
	case farm.North:
		f.row = 2
	}
	rate := 3.
	if walk {
		f.row += 3
		rate = 9
	}
	if elapsed >= 0 && elapsed < 1e6 {
		f.col = int(elapsed*rate) % columns
	}
	return f
}
func npcFrame(facing string, moving bool, col int) frame {
	f := frame{col: max(0, min(col, columns-1))}
	switch facing {
	case "east":
		f.row = 1
	case "west":
		f.row, f.mirror = 1, true
	case "north":
		f.row = 2
	}
	if moving {
		f.row += 3
	}
	return f
}
func MerchantColumn(clock float64, index int) int {
	if math.IsNaN(clock) {
		clock = 0
	}
	return (int(max(0., min(clock, 600.))*4) + max(0, index)%columns) % columns
}
func (s *sheet) draw(dst *ebiten.Image, footX, footY, zoom float64, f frame, ax, ay float64) bool {
	return s.drawOpacity(dst, footX, footY, zoom, f, ax, ay, 1)
}
func (s *sheet) drawOpacity(dst *ebiten.Image, footX, footY, zoom float64, f frame, ax, ay, opacity float64) bool {
	if dst == nil || s.im == nil || !(zoom > 0 && zoom <= 16) || math.IsNaN(footX) || math.IsNaN(footY) || math.IsInf(footX, 0) || math.IsInf(footY, 0) {
		return false
	}
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	op.ColorScale.ScaleAlpha(float32(min(1, max(0, opacity))))
	op.GeoM.Translate(-ax, -ay)
	if f.mirror {
		op.GeoM.Scale(-zoom, zoom)
	} else {
		op.GeoM.Scale(zoom, zoom)
	}
	op.GeoM.Translate(footX, footY)
	dst.DrawImage(s.frames[f.row][f.col], &op)
	return true
}

// DrawPlayer draws a foot-anchored actor without mutating game state. False
// means the caller should draw the existing procedural actor.
func (s *Sprites) DrawPlayer(dst *ebiten.Image, x, y, zoom float64, facing int, walking bool, elapsed float64) bool {
	return s != nil && s.player.draw(dst, x, y, zoom, playerFrame(facing, walking, elapsed), 32, 41)
}

type Action int

const (
	Chop Action = iota
	Mine
	Till
	Water
	Sow
	Harvest
)

func (s *Sprites) DrawAction(dst *ebiten.Image, x, y float64, facing int, action Action, col int) bool {
	f := playerFrame(facing, false, 0)
	f.row += strips + 3*int(action)
	f.col = col
	return s != nil && action >= Chop && action <= Harvest && col >= 0 && col < columns && s.player.draw(dst, x, y, 1, f, 32, 41)
}

// DrawNPC uses the existing NPC path/state clock pose, not render delta. IDs:
// Mira, Theo, Seeds, Animals, Tools, Market, Recipes. The cropped NPC source
// is 32x33 at (16,8) within each 64x64 cell, keeping the same (32,41) feet.
func (s *Sprites) DrawNPC(dst *ebiten.Image, id int, x, y, zoom float64, facing string, moving bool, col int) bool {
	return s != nil && id >= 0 && id < len(s.npc) && s.npc[id].draw(dst, x, y, zoom, npcFrame(facing, moving, col), 16, 33)
}

// DrawNPCOpacity fades a resident only while walking through their authored doorway.
func (s *Sprites) DrawNPCOpacity(dst *ebiten.Image, id int, x, y, zoom float64, facing string, moving bool, col int, opacity float64) bool {
	return s != nil && id >= 0 && id < len(s.npc) && opacity > 0 && s.npc[id].drawOpacity(dst, x, y, zoom, npcFrame(facing, moving, col), 16, 33, opacity)
}

// Inspect applies the same bounded decoder and clothing validation as Load, but
// never opens a window or uploads a texture. Reports only anonymous counts.
func Inspect(rootPath string) Report {
	_, report := loadCPU(rootPath)
	return report
}

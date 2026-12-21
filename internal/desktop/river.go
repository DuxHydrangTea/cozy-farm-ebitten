package desktop

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

type riverGame struct {
	hoveredHUD, pressedHUD, armedHUD            int
	mouseWorld                                  bool
	stride, idle                                float64
	route                                       []r.Cell
	ui                                          *Game
	s                                           *r.State
	path                                        string
	check, drawn, walk, build, help, pointer    bool
	art                                         map[string]*e.Image
	actors                                      *actors.Sprites
	animals                                     *animalart.Art
	crop                                        *cropart.Art
	view, ghost                                 *e.Image
	frame, held, moving, mouseX, mouseY, notice int
	msg                                         string
	dir, aim                                    r.Cell
	preview                                     r.Object
	problem                                     string
	kind                                        r.Kind
	tool                                        r.Tool
}

func RunRiver(root, path string, check bool) error {
	var s *r.State
	if path == "" {
		s = r.New()
	} else {
		var err error
		s, err = save.OpenRiver(path)
		if err != nil {
			return err
		}
	}
	font := goregular.TTF
	if f, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", "segoeui.ttf")); err == nil {
		font = f
	}
	face, err := text.NewGoTextFaceSource(bytes.NewReader(font))
	if err != nil {
		return err
	}
	g := &riverGame{s: s, ui: &Game{font: face}, path: path, check: check, dir: r.At(1, 0), moving: -1, kind: r.Fence, tool: r.Sow, view: e.NewImage(640, 360)}
	g.route = s.VisitorRoute()
	if err = g.loadRiver(root); err != nil {
		return err
	}
	title := "Cozy Farm   •   Nông trại bên suối"
	if path == "" {
		title += "   •   Xem thử, không lưu"
	}
	e.SetWindowTitle(title)
	e.SetWindowSize(1280, 720)
	e.SetWindowResizingMode(e.WindowResizingModeEnabled)
	e.SetWindowClosingHandled(true)
	g.say("Chọn công cụ rồi nhấp vào ô đất gần bạn để làm vườn")
	return e.RunGame(g)
}
func (g *riverGame) Layout(int, int) (int, int) { return 1280, 720 }
func (g *riverGame) say(msg string)             { g.msg = msg; g.notice = 195 }

// Round once in world space. The camera and the player's feet must agree
// even when the simulation moves by a fractional pixel each tick.
func (g *riverGame) playerPixel() (int, int) {
	return int(math.Round(g.s.Player.X)), int(math.Round(g.s.Player.Y))
}
func (g *riverGame) origin() (int, int) {
	x, y := g.playerPixel()
	return max(0, min(r.Cols*16-640, x-320)), max(0, min(r.Rows*16-360, y-180))
}
func (g *riverGame) animateStep(before world.Vec) {
	distance := math.Sqrt(world.Dist2(before, g.s.Player))
	g.walk = distance > 0
	if !g.walk {
		g.stride = 0
		g.idle = math.Mod(g.idle+1.0/60, 2)
		return
	}
	g.idle = 0
	// Six frames per cycle, six ticks per frame at regular walking speed.
	g.stride = math.Mod(g.stride+distance, 63)
}
func (g *riverGame) playerTime() float64 {
	if !g.walk {
		return g.idle
	}
	// Start on the ground-contact pose, frame 2. DrawPlayer samples at 9 fps.
	return (2 + g.stride/10.5) / 9
}

type riverInput struct {
	dx, dy                                                           float64
	use, down, cancel, act, build, buy, craft, move, remove, upgrade bool
	cycle, number                                                    int
}

func riverControls() riverInput {
	key := e.IsKeyPressed
	tap := inpututil.IsKeyJustPressed
	axis := func(a, b bool) float64 {
		if a == b {
			return 0
		}
		if a {
			return 1
		}
		return -1
	}
	x := riverInput{dx: axis(key(e.KeyD) || key(e.KeyArrowRight), key(e.KeyA) || key(e.KeyArrowLeft)), dy: axis(key(e.KeyS) || key(e.KeyArrowDown), key(e.KeyW) || key(e.KeyArrowUp)),
		use: tap(e.KeySpace), down: key(e.KeySpace),
		cancel: tap(e.KeyEscape) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight), act: tap(e.KeyE), build: tap(e.KeyB), buy: tap(e.KeyP), craft: tap(e.KeyC), move: tap(e.KeyM), remove: tap(e.KeyR), upgrade: tap(e.KeyU)}
	for i, k := range []e.Key{e.Key1, e.Key2, e.Key3, e.Key4, e.Key5} {
		if tap(k) {
			x.number = i + 1
		}
	}
	_, wheel := e.Wheel()
	x.cycle = int(axis(tap(e.KeyX) || wheel < 0, tap(e.KeyZ) || wheel > 0))
	for _, id := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		hit := func(b e.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
		a := e.StandardGamepadButtonRightBottom
		x.use = x.use || hit(a)
		x.down = x.down || e.IsStandardGamepadButtonPressed(id, a)
		x.cancel = x.cancel || hit(e.StandardGamepadButtonRightRight)
		x.act = x.act || hit(e.StandardGamepadButtonRightLeft)
		x.build = x.build || hit(e.StandardGamepadButtonRightTop)
		x.cycle += int(axis(hit(e.StandardGamepadButtonFrontTopRight), hit(e.StandardGamepadButtonFrontTopLeft)))
		x.move = x.move || hit(e.StandardGamepadButtonLeftTop)
		x.remove = x.remove || hit(e.StandardGamepadButtonLeftBottom)
		x.buy = x.buy || hit(e.StandardGamepadButtonLeftRight)
		x.craft = x.craft || hit(e.StandardGamepadButtonLeftLeft)
		x.upgrade = x.upgrade || hit(e.StandardGamepadButtonCenterLeft)
		if v := e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickHorizontal); math.Abs(v) > .24 {
			x.dx = v
		}
		if v := e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickVertical); math.Abs(v) > .24 {
			x.dy = v
		}
		break
	}
	return x
}
func (g *riverGame) charge() int { return min(g.s.Level, g.held/24) }
func (g *riverGame) Update() error {
	g.frame++
	g.notice--
	if g.frame%120 == 0 {
		g.s.Advance(1)
	}
	if g.check {
		return g.probe()
	}
	tap := inpututil.IsKeyJustPressed
	in := riverControls()
	mx, my := e.CursorPosition()
	left := e.MouseButtonLeft
	over, cmd := g.routeMouse(&in, mx, my, inpututil.IsMouseButtonJustPressed(left), e.IsMouseButtonPressed(left), inpututil.IsMouseButtonJustReleased(left))
	saveNow := tap(e.KeyF5) || cmd == rhSave
	if g.path == "" {
		if e.IsWindowBeingClosed() {
			return e.Termination
		}
		if saveNow {
			g.say("Bản xem thử không lưu tiến độ")
		}
	} else if e.IsWindowBeingClosed() || saveNow || g.frame%3600 == 0 {
		if err := save.SaveRiver(g.path, g.s); err != nil {
			g.say("Lỗi lưu: " + err.Error())
		} else if e.IsWindowBeingClosed() {
			return e.Termination
		} else if saveNow {
			g.say("Đã lưu nông trại")
		}
	}
	if tap(e.KeyF1) || cmd == rhHelp {
		g.help = !g.help
		g.mouseWorld = false
		g.pressedHUD = 0
		g.armedHUD = 0
		g.held = 0
	}
	g.hoveredHUD = g.hitHUD(mx, my)
	if g.help {
		g.animateStep(g.s.Player)
		if in.cancel {
			g.help = false
		}
		return nil
	}
	if over {
		g.pointer = false
	} else if mx != g.mouseX || my != g.mouseY || inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		g.pointer = true
	}
	g.mouseX, g.mouseY = mx, my
	if (in.dx != 0 || in.dy != 0) && !e.IsMouseButtonPressed(e.MouseButtonLeft) && g.held == 0 || tap(e.KeySpace) || in.use && !inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		g.pointer = false
	}
	return g.stepRiver(in, mx, my, e.IsKeyPressed(e.KeyShift))
}
func (g *riverGame) stepRiver(in riverInput, mx, my int, run bool) error {
	if in.cancel || in.build || in.cycle != 0 {
		g.armedHUD = 0
	}
	if in.cancel {
		g.animateStep(g.s.Player)
		switch {
		case g.held > 0:
			g.held = 0
		case g.moving >= 0:
			g.moving = -1
		default:
			g.build = false
		}
		g.say("Đã hủy")
		return nil
	}
	if in.build && g.held == 0 && g.moving < 0 {
		g.build = !g.build
		g.notice = 0
	}
	if g.held == 0 && g.moving < 0 {
		if g.build {
			idx := slices.Index(r.Buildable, g.kind)
			n := len(r.Buildable)
			g.kind = r.Buildable[(idx+in.cycle+n)%n]
		} else {
			g.tool = (g.tool + r.Tool(in.cycle) + 5) % 5
			if in.number > 0 {
				g.tool = r.Tool(in.number - 1)
			}
		}
	}
	if in.upgrade && g.held == 0 {
		g.say(g.s.Upgrade())
	}
	before := g.s.Player
	if in.dx != 0 || in.dy != 0 {
		speed := 1.75
		if run {
			speed = 2.9
		}
		if g.held > 0 {
			speed = .7
		}
		scale := speed / math.Hypot(in.dx, in.dy)
		g.s.Move(in.dx*scale, in.dy*scale)
		g.dir = riverDirection(in.dx, in.dy)
	}
	g.animateStep(before)
	p := r.Locate(g.s.Player)
	g.aim = p.Add(g.dir.Row, g.dir.Col)
	subR, subC := 0, 0
	if g.pointer {
		x, y := g.origin()
		v := world.Vec{X: float64(mx/2 + x), Y: float64(my/2 + y)}
		if world.Dist2(v, g.s.Player) <= 64*64 {
			g.aim = r.Locate(v)
			g.dir = riverDirection(v.X-g.s.Player.X, v.Y-g.s.Player.Y)
			subR, subC = int(v.Y)%16/4, int(v.X)%16/4
		} else {
			g.aim = r.At(-10, -10)
		}
	}
	if g.build {
		g.construction(in, subR, subC)
		return nil
	}
	if in.act && g.held == 0 {
		g.say(g.s.Interact(g.aim))
		return nil
	}
	if in.use && g.held == 0 {
		g.held = 1
	}
	if g.held > 0 {
		if in.down {
			g.held++
		} else {
			if g.s.Use(g.tool, g.aim, g.dir, g.charge()) == 0 {
				g.say("Kiểm tra mục tiêu hoặc lượng nước")
			} else {
				g.notice = 0
			}
			g.held = 0
		}
	}
	return nil
}
func riverDirection(x, y float64) r.Cell {
	if math.Abs(x) > math.Abs(y) {
		if x < 0 {
			return r.At(0, -1)
		}
		return r.At(0, 1)
	}
	if y < 0 {
		return r.At(-1, 0)
	}
	return r.At(1, 0)
}
func (g *riverGame) construction(in riverInput, sr, sc int) {
	s := g.s
	i := s.Index(g.aim)
	if g.moving < 0 {
		if in.buy || in.craft {
			g.say(s.Acquire(g.kind, in.craft))
		}
		if in.move && i >= 0 && !s.Objects[i].Kind.Natural() {
			g.moving = i
			g.say("Đến vị trí mới • Space đặt • Esc hủy")
		}
		if g.moving < 0 && in.remove && s.Remove(i) {
			g.route = s.VisitorRoute()
			g.say("Đã thu hồi")
		}
	}
	k := g.kind
	if g.moving >= 0 {
		k = s.Objects[g.moving].Kind
	}
	o := r.Object{Kind: k, Foot: g.aim}
	if k.Decor() {
		o.SubRow = sr
		o.SubCol = sc
	}
	g.preview = o
	g.problem = s.Place(o, g.moving, in.use)
	if in.use {
		if g.problem == "" {
			g.route = s.VisitorRoute()
			g.moving = -1
			g.say("Đã đặt " + r.Catalog[k].Name)
		} else {
			g.say(g.problem)
		}
	}
}

// Native smoke uses only a fresh temporary save and never exports artwork.
func (g *riverGame) probe() error {
	if !g.drawn {
		g.frame--
		return nil
	}
	g.drawn = false
	switch g.frame {
	case 1:
		g.build = true
		g.kind = r.Barn
		g.s.Stock[r.Barn] = 1
		g.aim = r.At(53, 92)
		g.construction(riverInput{}, 0, 0)
	case 2:
		g.kind = r.Fence
		g.build = true
		g.aim = r.At(55, 92)
		g.construction(riverInput{use: true}, 0, 0)
		if g.problem != "" {
			return fmt.Errorf("placement: %s", g.problem)
		}
	case 4:
		g.build = false
		g.s.Player = r.At(58, 94).Center()
		g.aim = r.At(59, 94)
		g.tool = r.Pour
		g.held = 12
	case 6:
		g.held = 0
		if g.s.Use(g.tool, g.aim, g.dir, 0) != 1 {
			return fmt.Errorf("watering")
		}
		g.s.Phase = 3
		g.s.Remaining = 45
	case 8:
		g.s.Player = r.At(56, 170).Center()
	case 9:
		g.s.Player = r.At(95, 145).Center()
		g.aim = r.At(56, 171)
	case 10:
		g.s.Player = r.At(56, 170).Center()
		g.help = true
	case 11:
		g.help = false
		g.s.Player = r.At(56, 170).Center()
	case 36:
		if !g.walk || g.s.Player.X != r.At(56, 170).Center().X+42 {
			return fmt.Errorf("walking across bridge")
		}
		if err := save.SaveRiver(g.path, g.s); err != nil {
			return err
		}
		loaded, err := save.OpenRiver(g.path)
		if err != nil {
			return err
		}
		if loaded.Can != 19 || loaded.Index(r.At(55, 92)) < 0 {
			return fmt.Errorf("river save mismatch")
		}
		fmt.Println("PASS: River native draw, fence, watering, rain, bridge walk, help, save/reopen")
		return e.Termination
	default:
		if g.frame >= 12 {
			return g.stepRiver(riverInput{dx: 1}, 0, 0, false)
		}
	}
	return nil
}

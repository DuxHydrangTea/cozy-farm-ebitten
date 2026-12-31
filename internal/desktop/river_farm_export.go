package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	farmJPEGWidth    = r.Cols * r.Tile
	farmJPEGHeight   = r.Rows * r.Tile
	farmJPEGQuality  = 95
	farmJPEGCooldown = 500 * time.Millisecond
)

// The request is presentation-only and owns no save/revision. Draw captures
// one paused frame; encoding/file delivery works on detached CPU pixels.
type farmJPEGExport struct {
	phase   farmJPEGPhase
	readyAt time.Time // monotonic completion debounce; presentation only
	shown   bool
	result  chan farmJPEGResult
	message string
	failed  bool
}
type farmJPEGPhase uint8

const (
	farmJPEGIdle farmJPEGPhase = iota
	farmJPEGQueued
	farmJPEGEncoding
)

type farmJPEGResult struct {
	name string
	err  error
}

var riverMapJPEGBox = box{714, 70, 307, 40}

func (g *riverGame) canFarmJPEG() bool {
	scene := g.renderState()
	return scene != nil && !scene.InTown() && !scene.InInterior() && g.mapOpen && g.cropReview == nil
}
func (g *riverGame) farmJPEGReadyAt(now time.Time) bool {
	return g.canFarmJPEG() && g.farmJPEG.phase == farmJPEGIdle && !now.Before(g.farmJPEG.readyAt)
}
func (g *riverGame) farmJPEGReady() bool { return g.farmJPEGReadyAt(time.Now()) }
func (g *riverGame) requestFarmJPEG()    { g.requestFarmJPEGAt(time.Now()) }
func (g *riverGame) requestFarmJPEGAt(now time.Time) {
	if !g.farmJPEGReadyAt(now) {
		return
	}
	g.farmJPEG = farmJPEGExport{phase: farmJPEGQueued, message: "Đang dựng toàn nông trại…"}
}
func (g *riverGame) cancelQueuedFarmJPEG() {
	if g.farmJPEG.phase == farmJPEGQueued {
		g.farmJPEG = farmJPEGExport{message: "Đã hủy chụp ảnh."}
	}
}
func (g *riverGame) pollFarmJPEG() { g.pollFarmJPEGAt(time.Now()) }
func (g *riverGame) pollFarmJPEGAt(now time.Time) {
	p := &g.farmJPEG
	if p.phase != farmJPEGEncoding || p.result == nil {
		return
	}
	select {
	case out := <-p.result:
		// Start cooldown when the completion is observed by the UI, not
		// when the worker encoded bytes. Browser callbacks may have been
		// queued during a blocking render/encode. Reject their stale edges.
		*p = farmJPEGExport{readyAt: now.Add(farmJPEGCooldown)}
		if out.err != nil {
			p.failed = true
			p.message = "Không xuất được JPEG: " + out.err.Error()
		} else {
			p.message = out.name
		}
	default:
	}
}
func (g *riverGame) drawRequestedFarmJPEG() {
	p := &g.farmJPEG
	if p.phase != farmJPEGQueued {
		return
	}
	if !g.canFarmJPEG() {
		g.cancelQueuedFarmJPEG()
		return
	}
	// Allow the map to draw the pending status before the potentially
	// expensive single GPU readback.
	if !p.shown {
		p.shown = true
		return
	}
	pixels, err := g.captureFarmJPEGFrame()
	if err != nil {
		*p = farmJPEGExport{failed: true, readyAt: time.Now().Add(farmJPEGCooldown), message: "Không chụp được: " + err.Error()}
		return
	}
	p.phase = farmJPEGEncoding
	p.message = "Đang mã hóa JPEG…"
	done := make(chan farmJPEGResult, 1)
	p.result = done
	go func() {
		data, err := encodeFarmJPEG(pixels)
		if err != nil {
			done <- farmJPEGResult{err: err}
			return
		}
		name, err := deliverFarmJPEG(data, time.Now())
		done <- farmJPEGResult{name: name, err: err}
	}()
}

// Clone all wind-owned maps and the config collections before rendering.
// The old renderer state is restored by identity after capture, including
// existing leaf positions; no map or slice aliases the temporary wind.
func cloneFarmJPEGWind(w riverWind) riverWind {
	w.reg = maps.Clone(w.reg)
	w.townKeys = maps.Clone(w.townKeys)
	w.speciesLeaf = maps.Clone(w.speciesLeaf)
	w.shapes = maps.Clone(w.shapes)
	if w.cfg != nil {
		cfg := *w.cfg
		cfg.Town = maps.Clone(cfg.Town)
		cfg.Leaves.Allowed = slices.Clone(cfg.Leaves.Allowed)
		w.cfg = &cfg
	}
	return w
}

// The normal renderer and capture use the same terrain, soil, sprites and
// stable world-depth queue. Three unmanaged native textures avoid atlas
// packing churn and are disposed immediately after readback. Only render
// targets and frame-local wind are swapped; no copying the live game,
// no change to the player's follow/camera, clock, Save revision or world.
func (g *riverGame) captureFarmJPEGFrame() (pixels *image.RGBA, err error) {
	scene := g.renderState()
	if !g.canFarmJPEG() {
		return nil, fmt.Errorf("chỉ chụp khi mở bản đồ nông trại")
	}
	limit := e.MaxImageSize()
	if limit > 0 && (farmJPEGWidth > limit || farmJPEGHeight > limit) {
		return nil, fmt.Errorf("thiết bị giới hạn ảnh %d px", limit)
	}
	oldView, oldForeground, oldPlayer, oldWind := g.view, g.foreground, g.playerLayer, g.wind
	oldArt, oldShore := g.art, g.shoreArtGeneration
	oldBrush, oldFoot, oldHeadings := g.brushShapes, g.footBrush, g.animalHeadings
	oldRoute, oldEffects := g.route, g.effects
	var screen, view, foreground, player *e.Image
	defer func() {
		g.view, g.foreground, g.playerLayer, g.wind = oldView, oldForeground, oldPlayer, oldWind
		// Export can encounter shoreline stamps never seen by the live
		// camera. Keep any additional cached layers private to this capture.
		for key, im := range g.art {
			if im != nil && oldArt[key] != im {
				im.Deallocate()
			}
		}
		g.art, g.shoreArtGeneration = oldArt, oldShore
		g.brushShapes, g.footBrush, g.animalHeadings = oldBrush, oldFoot, oldHeadings
		g.route, g.effects = oldRoute, oldEffects
		for _, im := range []*e.Image{screen, view, foreground, player} {
			if im != nil {
				im.Deallocate()
			}
		}
		if v := recover(); v != nil {
			pixels = nil
			err = fmt.Errorf("kết xuất ảnh quá lớn hoặc không được hỗ trợ: %v", v)
		}
	}()
	options := &e.NewImageOptions{Unmanaged: true}
	bounds := image.Rect(0, 0, farmJPEGWidth, farmJPEGHeight)
	screen = e.NewImageWithOptions(bounds, options)
	view = e.NewImageWithOptions(bounds, options)
	foreground = e.NewImageWithOptions(bounds, options)
	player = e.NewImageWithOptions(image.Rect(0, 0, 64, 64), options)
	g.view, g.foreground, g.playerLayer = view, foreground, player
	g.art = maps.Clone(oldArt)
	// Never deallocate a live cache generation when resolving a stamp
	// during this short, isolated full-map draw.
	// Do not reuse a possibly stale generation's scratch shore textures.
	for _, pair := range shoreKeys {
		for _, key := range pair {
			delete(g.art, key)
		}
	}
	g.shoreArtGeneration = nil
	g.wind = cloneFarmJPEGWind(oldWind)
	g.brushShapes = maps.Clone(oldBrush)
	g.animalHeadings.pen = maps.Clone(oldHeadings.pen)
	g.route = slices.Clone(oldRoute)
	g.effects = slices.Clone(oldEffects)
	g.wind.begin(g.frame, scene.Rain())
	cam := riverCamera{px: 2 * int(math.Round(scene.Player.X)), py: 2 * int(math.Round(scene.Player.Y))}
	g.drawFarmScene(screen, cam, farmJPEGWidth, farmJPEGHeight, 1, true)
	pixels = image.NewRGBA(bounds)
	screen.ReadPixels(pixels.Pix)
	return pixels, nil
}
func encodeFarmJPEG(pixels *image.RGBA) ([]byte, error) {
	if pixels == nil || pixels.Bounds() != image.Rect(0, 0, farmJPEGWidth, farmJPEGHeight) {
		return nil, fmt.Errorf("khung ảnh không đúng %d × %d", farmJPEGWidth, farmJPEGHeight)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, pixels, &jpeg.Options{Quality: farmJPEGQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func farmJPEGFilename(now time.Time) string {
	return "cozy-farm-" + now.Format("20060102-150405.000000000") + ".jpg"
}

const farmJPEGStatusX, farmJPEGStatusWidth = 450, 230

func farmJPEGStatusText(ui *Game, text string, size float64) string {
	if ui.measure(text, size) <= farmJPEGStatusWidth {
		return text
	}
	suffix := "…"
	if strings.HasSuffix(text, ".jpg") {
		suffix = "…jpg"
	}
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		short := string(runes) + suffix
		if ui.measure(short, size) <= farmJPEGStatusWidth {
			return short
		}
	}
	return suffix
}

func (g *riverGame) drawFarmJPEGButton(dst *e.Image) {
	if !g.canFarmJPEG() {
		return
	}
	p := &g.farmJPEG
	b := riverMapJPEGBox
	bg := paper
	if !g.farmJPEGReady() {
		bg = invField
	} else if g.mapPin.pointer == riverMapPointerJPEG {
		bg = honey
	}
	bevel(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bg)
	label := "Chụp toàn nông trại"
	if p.phase == farmJPEGQueued {
		label = "Đang dựng ảnh…"
	}
	if p.phase == farmJPEGEncoding {
		label = "Đang mã hóa JPEG…"
	}
	if p.phase == farmJPEGIdle && !g.farmJPEGReady() {
		label = "Chờ một chút…"
	}
	// Both pointer and keyboard/controller actions are visible.
	g.ui.fitLabel(dst, float64(b.x+12), float64(b.y+7), float64(b.w-24), label+" · J/R3", 17, bark)
	if p.message != "" && p.phase == farmJPEGIdle {
		ink := bark
		head, detail := p.message, ""
		if p.failed {
			ink = rgb{154, 45, 35, 255}
			head = "Không xuất được JPEG"
			if i := strings.Index(p.message, ": "); i >= 0 {
				detail = p.message[i+2:]
			}
		}
		if strings.HasPrefix(p.message, "Đã lưu: ") {
			head = "Đã lưu · Downloads/CozyFarm"
			detail = p.message[len("Đã lưu: "):]
			if i := strings.LastIndexAny(detail, "/\\"); i >= 0 {
				detail = detail[i+1:]
			}
		} else if strings.HasPrefix(p.message, "Đã gửi tải JPEG: ") {
			head = "Đã gửi tải JPEG"
			detail = strings.TrimPrefix(p.message, "Đã gửi tải JPEG: ")
		}
		// Own header space between the existing title and export button.
		// Never cover map pin instructions, map legend or either control.
		g.ui.label(dst, farmJPEGStatusX, 68, farmJPEGStatusText(g.ui, head, 14), 14, ink)
		if detail != "" {
			g.ui.label(dst, farmJPEGStatusX, 88, farmJPEGStatusText(g.ui, detail, 13), 13, ink)
		}
	}
}

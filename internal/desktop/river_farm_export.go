package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"maps"
	"math"
	"strings"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	farmJPEGWidth   = r.Cols * r.Tile
	farmJPEGHeight  = r.Rows * r.Tile
	farmJPEGQuality = 95
)

// The request is presentation-only and owns no save/revision. Draw captures
// one paused frame; encoding/file delivery works on detached CPU pixels.
type farmJPEGExport struct {
	phase   farmJPEGPhase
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
	return g.s != nil && !g.s.InTown() && !g.s.InInterior() && g.mapOpen && g.cropReview == nil
}
func (g *riverGame) requestFarmJPEG() {
	if !g.canFarmJPEG() || g.farmJPEG.phase != farmJPEGIdle {
		return
	}
	g.farmJPEG = farmJPEGExport{phase: farmJPEGQueued, message: "Đang dựng toàn nông trại…"}
}
func (g *riverGame) cancelQueuedFarmJPEG() {
	if g.farmJPEG.phase == farmJPEGQueued {
		g.farmJPEG = farmJPEGExport{message: "Đã hủy chụp ảnh."}
	}
}
func (g *riverGame) pollFarmJPEG() {
	p := &g.farmJPEG
	if p.phase != farmJPEGEncoding || p.result == nil {
		return
	}
	select {
	case out := <-p.result:
		*p = farmJPEGExport{}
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
		*p = farmJPEGExport{failed: true, message: "Không chụp được: " + err.Error()}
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

// The normal renderer and capture use the same terrain, soil, sprites and
// stable world-depth queue. Three unmanaged native textures avoid atlas
// packing churn and are disposed immediately after readback. Only render
// targets and frame-local wind are swapped; no copying the live game,
// no change to the player's follow/camera, clock, Save revision or world.
func (g *riverGame) captureFarmJPEGFrame() (pixels *image.RGBA, err error) {
	if !g.canFarmJPEG() {
		return nil, fmt.Errorf("chỉ chụp khi mở bản đồ nông trại")
	}
	limit := e.MaxImageSize()
	if limit > 0 && (farmJPEGWidth > limit || farmJPEGHeight > limit) {
		return nil, fmt.Errorf("thiết bị giới hạn ảnh %d px", limit)
	}
	oldView, oldForeground, oldPlayer, oldWind := g.view, g.foreground, g.playerLayer, g.wind
	oldArt, oldShore := g.art, g.shoreArtGeneration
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
	g.shoreArtGeneration = nil
	g.wind.begin(g.frame, g.s.Rain())
	cam := riverCamera{px: 2 * int(math.Round(g.s.Player.X)), py: 2 * int(math.Round(g.s.Player.Y))}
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

func (g *riverGame) drawFarmJPEGButton(dst *e.Image) {
	if !g.canFarmJPEG() {
		return
	}
	p := &g.farmJPEG
	b := riverMapJPEGBox
	bg := paper
	if p.phase != farmJPEGIdle {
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
	g.ui.fitLabel(dst, float64(b.x+12), float64(b.y+7), float64(b.w-24), label, 17, bark)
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
		g.ui.fitLabel(dst, 450, 68, 252, head, 15, ink)
		if detail != "" {
			g.ui.fitLabel(dst, 450, 88, 252, detail, 13, ink)
		}
	}
}

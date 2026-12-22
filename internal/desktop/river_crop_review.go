package desktop

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const riverReviewRows = 4
const riverReviewGap = 4

var riverReviewGrowth = [...]float64{0, .26, .52, .78, 1}
var riverReviewTitles = [...]string{"Vừa gieo", "Nảy mầm", "Cây non", "Đang lớn", "Thu hoạch"}

type riverCropReview struct {
	page, pages int
	capture     string
	first       r.Cell
	rows        []r.Crop
	done        bool
	err         error
}

func RunRiverCropReview(root string, page int, capture string) error {
	return runRiverGame(root, "", false, &riverCropReview{page: page, capture: capture})
}

func (p *riverCropReview) plant(s *r.State) error {
	crops := r.Crops()
	// Keep all four orchard species in a single shot, while leaving the
	// selector and persisted numeric IDs in their original order.
	slices.SortStableFunc(crops, func(a, b r.Crop) int {
		if a.Orchard() == b.Orchard() {
			return 0
		}
		if a.Orchard() {
			return 1
		}
		return -1
	})

	p.pages = (len(crops) + riverReviewRows - 1) / riverReviewRows
	if p.page < 1 || p.page > p.pages {
		return fmt.Errorf("crop review page must be 1–%d", p.pages)
	}
	p.rows = crops[(p.page-1)*riverReviewRows : min(p.page*riverReviewRows, len(crops))]
	p.first = riverReviewSite(s)
	if !p.first.Valid() {
		return fmt.Errorf("crop review: no clear patch in the Riverside test farm")
	}
	// Clear occluding scenery in this disposable review state only. The map,
	// live farms, background trees, and the underlying terrain stay unchanged.
	wood := s.Wood
	for i := len(s.Objects) - 1; i >= 0; i-- {
		o := s.Objects[i]
		dr, dc := o.Foot.Row-p.first.Row, o.Foot.Col-p.first.Col
		if o.Kind.Natural() && dr >= -2 && dr <= riverReviewRows*riverReviewGap &&
			dc >= -3 && dc <= (len(riverReviewGrowth)-1)*riverReviewGap+3 {
			s.Remove(i)
		}
	}
	s.Wood = wood
	s.Minutes = 12 * 60
	for i, k := range p.rows {
		s.SelectedCrop = k
		// This review runs in a fresh, disposable farm. Supply its demo seeds
		// via the real shop, never by modifying a user's save or inventory.
		s.Coins += r.SeedPrice(k) * len(riverReviewGrowth)
		if !s.BuySeeds(k, len(riverReviewGrowth)) {
			return fmt.Errorf("crop review: cannot stock %s", k.Name())
		}
		for j, growth := range riverReviewGrowth {
			q := p.cell(i, j)
			s.Fields[q.ID()] = r.Plot{Moist: 90}
			if s.Use(r.Sow, q, r.At(0, 1), 0) != 1 {
				return fmt.Errorf("sow failed: %s (%d/%d)", k.Name(), i, j)
			}
			plot := s.Fields[q.ID()]
			if !plot.Planted || plot.Crop != k {
				return fmt.Errorf("sow selected wrong crop: %s", k.Name())
			}
			plot.Growth = growth
			s.Fields[q.ID()] = plot
		}
	}
	s.SelectedCrop = r.CropWheat
	return nil
}

func riverReviewSite(s *r.State) r.Cell {
	// Find empty planting spots; paths between the spaced plots are allowed.
	// Test sprite clearance above the feet to keep scenery from masking a stage.
	for distance := 0; distance < 100; distance++ {
		for row := 20; row < 89; row++ {
			for col := 20; col < 145; col++ {
				if absRiver(row-58)+absRiver(col-72) != distance {
					continue
				}
				good := true
				for i := 0; i < riverReviewRows && good; i++ {
					for j := range riverReviewGrowth {
						q := r.At(row+i*riverReviewGap, col+j*riverReviewGap)
						if r.Land(q) != r.Grass || s.Index(q) >= 0 || s.Index(q.Add(-1, 0)) >= 0 ||
							s.Index(q.Add(1, 0)) >= 0 || r.Locate(s.Player) == q {
							good = false
							break
						}
					}
				}
				if good {
					return r.At(row, col)
				}
			}
		}
	}
	return r.At(-1, -1)
}

func (p *riverCropReview) cell(row, col int) r.Cell {
	return p.first.Add(row*riverReviewGap, col*riverReviewGap)
}
func (p *riverCropReview) origin() (int, int) {
	return p.first.Col*16 + 8 - 224, p.first.Row*16 + 8 - 117
}

func (g *riverGame) updateCropReview() error {
	p := g.cropReview
	if p.done || e.IsWindowBeingClosed() || inpututil.IsKeyJustPressed(e.KeyEscape) {
		return e.Termination
	}
	if p.capture != "" {
		return nil
	}
	delta := 0
	if inpututil.IsKeyJustPressed(e.KeyPageUp) {
		delta = -1
	}
	if inpututil.IsKeyJustPressed(e.KeyPageDown) {
		delta = 1
	}
	page := max(1, min(p.pages, p.page+delta))
	if page != p.page {
		s := r.New()
		p.page = page
		if err := p.plant(s); err != nil {
			return err
		}
		g.s = s
		g.route = s.VisitorRoute()
	}
	return nil
}

func (p *riverCropReview) write(img *e.Image) error {
	pixel := image.NewRGBA(img.Bounds())
	img.ReadPixels(pixel.Pix)
	f, err := os.OpenFile(p.capture, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = png.Encode(f, pixel)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (g *riverGame) drawCropReview(dst *e.Image, ox, oy int) {
	p := g.cropReview
	bevel(dst, 22, 16, 1236, 73, paper)
	g.ui.label(dst, 46, 23, "Ruộng thử Riverside", 25, bark)
	g.ui.label(dst, 46, 54, "Mỗi giống một hàng 5 ô • Các giai đoạn từ trái sang phải", 16, bark)
	g.ui.fitLabel(dst, 940, 36, 283, fmt.Sprintf("Trang %d / %d", p.page, p.pages), 22, bark)
	for col, title := range riverReviewTitles {
		x := float64((p.cell(0, col).Col*16 + 8 - ox) * 2)
		bevel(dst, x-61, 95, 122, 30, paper)
		g.ui.fitLabel(dst, x-53, 101, 108, title, 15, bark)
	}
	for row, crop := range p.rows {
		q := p.cell(row, 0)
		y := float64((q.Row*16 + 8 - oy) * 2)
		bevel(dst, 22, y-13, 242, 35, paper)
		g.ui.fitLabel(dst, 36, y-7, 214, crop.Name(), 18, bark)
		for col := range riverReviewGrowth {
			q := p.cell(row, col)
			x := float64((q.Col*16 + 8 - ox) * 2)
			// Cells have a little breathing room for the orchard canopy. The guide
			// marker goes under the roots, not on top of the plant or soil sprite.
			fill(dst, x-2, y+22, 4, 4, gold)
		}
	}
	bevel(dst, 22, 671, 1236, 33, paper)
	g.ui.label(dst, 45, 675, "Bản xem thử • Không thay đổi bản lưu", 16, bark)
	if p.capture == "" {
		g.ui.label(dst, 897, 675, "PgUp / PgDn: đổi trang • Esc: thoát", 16, bark)
	} else {
		g.ui.label(dst, 897, 675, fmt.Sprintf("%d giống có trong bộ asset", len(r.Crops())), 16, bark)
	}
}

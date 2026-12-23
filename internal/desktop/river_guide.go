package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverGuidePhase byte

const (
	guideSow riverGuidePhase = iota
	guideWater
	guideGrow
	guideReap
	guideShip
	guideDawn
	guideDone
)

type riverGuideCue struct {
	phase        riverGuidePhase
	step         int
	title, first string
	second       string
}

var riverGuideBox = box{22, 151, 354, 119}
var riverGuideHide = riverControl{rhGuide, box{269, 157, 96, 38}, "Ẩn", "F3"}
var riverGuideHelp = riverControl{rhGuide, box{686, 570, 185, 42}, "Chỉ dẫn", "F3"}

func (g *riverGame) riverGuideVisible() bool {
	return g.guideOpen && !g.mapOpen && !g.help && !g.build && !g.inv.open && !g.cropPicker && !g.farmPanel.open && g.cropReview == nil
}

// The card reacts to actual fields and the shipping ledger. Skipping a lesson
// never disables a tool and no tutorial flag is serialized into the farm.
func (g *riverGame) guideCue() riverGuideCue {
	s := g.s
	if s.Economy != nil {
		if g.guidePaid || s.Economy.LastPayment > 0 || s.Economy.LatestReceipt != nil {
			return riverGuideCue{guideDone, 5, "Chuyến hàng đầu tiên đã xong", "Mở Nông vụ để mua giống hoặc chế biến.", "Đến cửa chuồng để chăm vật nuôi."}
		}
		if value := s.ShipmentValue(); value > 0 {
			return riverGuideCue{guideDawn, 5, "Chờ chuyến hàng 06:00", fmt.Sprintf("Dự kiến nhận %d xu.", value), "Có thể ngủ tại cửa nhà (E)."}
		}
		for item, qty := range s.Economy.Bag {
			if qty > 0 && item.Price() > 0 {
				return riverGuideCue{guideShip, 5, "Giao nông sản", "Mở Nông vụ (F2) → Giao hàng.", "Chọn món rồi bấm Gửi 1 hoặc Gửi tất cả."}
			}
		}
	}
	var tilled, planted, watered bool
	progress := 0.
	for id, f := range s.Fields {
		if f.Bare {
			continue
		}
		if !f.Planted {
			tilled = tilled || s.CanCultivate(r.From(id))
			continue
		}
		planted = true
		watered = watered || f.Moist >= 96
		progress = max(progress, f.Growth)
	}
	if progress >= 1 {
		return riverGuideCue{guideReap, 4, "Thu hoạch cây đã chín", "Chọn Thu hoạch (4) rồi nhấp vào cây.", "Nông sản vào túi; túi đầy thì cây vẫn còn."}
	}
	if planted && !watered && progress < .02 {
		if s.Can == 0 {
			return riverGuideCue{guideWater, 2, "Châm nước vào bình", "Đến cạnh giếng, hướng vào giếng rồi bấm E.", "Quay lại chọn Tưới (3) và nhấp vào cây."}
		}
		return riverGuideCue{guideWater, 2, "Tưới cho cây mới gieo", "Chọn Tưới (3) rồi nhấp vào ô có cây.", "Đất đủ ẩm giúp cây lớn nhanh hơn."}
	}
	if planted {
		return riverGuideCue{guideGrow, 3, "Theo dõi cây lớn", "Rê chuột vào cây để xem tiến độ và độ ẩm.", "Tranh thủ dọn cỏ hoặc chăm chuồng."}
	}
	switch {
	case s.BagQty(r.SeedItem(s.SelectedCrop)) == 0:
		return riverGuideCue{guideSow, 1, "Chọn hoặc mua hạt giống", "Chọn G để đổi giống nếu còn hạt khác.", "F2 → Hạt giống → Chỉ đường ra phố để mua thêm."}
	case !tilled:
		return riverGuideCue{guideSow, 1, "Chuẩn bị một ô đất", "Chọn Cuốc (1) rồi nhấp vào ô cỏ trống.", "Chừa một ô quanh công trình."}
	default:
		return riverGuideCue{guideSow, 1, "Gieo hạt đầu tiên", "Chọn Gieo (2) rồi nhấp ô đất nâu đã cuốc.", "Đứng gần luống; bấm G nếu muốn đổi giống."}
	}
}

func riverGuideToggleTap() bool {
	if inpututil.IsKeyJustPressed(e.KeyF3) {
		return true
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonFrontBottomRight) {
			return true
		}
	}
	return false
}

func (g *riverGame) toggleRiverGuide() {
	g.help = false
	g.guideOpen = !g.guideOpen
}

func (g *riverGame) drawRiverGuide(dst *e.Image) {
	if !g.riverGuideVisible() {
		return
	}
	b, cue := riverGuideBox, g.guideCue()
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(dst, x+3, y+3, w, h, rgb{17, 28, 21, 145})
	fill(dst, x, y, w, h, deep)
	border(dst, x, y, w, h, 2, farmGreen)
	fill(dst, x, y, 4, h, farmAmber)
	head := fmt.Sprintf("LÀM QUEN  ·  %d / 5", cue.step)
	if cue.phase == guideDone {
		head = "LÀM QUEN  ·  HOÀN TẤT"
	}
	g.ui.fitLabel(dst, x+15, y+12, 222, head, 15, farmAmber)
	g.ui.fitLabel(dst, x+15, y+42, w-27, cue.title, 19, farmCream)
	g.ui.fitLabel(dst, x+15, y+69, w-27, cue.first, 15, paper)
	g.ui.fitLabel(dst, x+15, y+91, w-27, cue.second, 14, mint)
	g.riverButton(dst, riverGuideHide)
}

func guideAvoidCard(b box) box {
	a := riverGuideBox
	if b.x < a.x+a.w && b.x+b.w > a.x && b.y < a.y+a.h && b.y+b.h > a.y {
		b.y = a.y + a.h + 9
	}
	return b
}

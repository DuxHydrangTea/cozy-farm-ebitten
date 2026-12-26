package desktop

import (
	"fmt"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestRiverPanelCopyShapesWithBundledNoto(t *testing.T) {
	source, err := riverSessionFace(webFont)
	if err != nil {
		t.Fatal(err)
	}
	ui := &Game{font: source, riverMetrics: &riverTextMetrics{}}
	// Both before/after directions and actual units are represented. Values
	// are deliberately different so reversal or loss of a unit is visible.
	interior := func(op r.InteriorOperation, before, after int) string {
		return interiorQuoteSummary(r.InteriorQuote{Request: r.InteriorRequest{Operation: op}, Price: 60, StockBefore: before, StockAfter: after})
	}
	cases := []struct {
		name, got, want string
		size, width     float64
	}{
		{"trade-buy-wallet", fmt.Sprintf(riverTownTradeWalletCopy, 42, 32), "Ví: 42 sang 32 xu", 20, 601},
		{"trade-sell-wallet", fmt.Sprintf(riverTownTradeWalletCopy, 42, 52), "Ví: 42 sang 52 xu", 20, 601},
		{"trade-buy-bag", fmt.Sprintf(riverTownTradeBagCopy, 2, 7), "Trong túi: 2 sang 7", 20, 601},
		{"trade-sell-bag", fmt.Sprintf(riverTownTradeBagCopy, 7, 2), "Trong túi: 7 sang 2", 20, 601},
		{"trade-keys", riverTownTradeConfirmHint, "Trái/phải hoặc D-pad: chọn nút · Enter / A: chọn · Esc / B: hủy", 15, 601},
		{"shipping", fmt.Sprintf(riverShippingQuantityCopy, 99, 52, 5, 52), "Trong túi: 99 sang 52 · Trong giỏ: 5 sang 52", 18, 552},
		{"forge-level", riverForgeLevelCopy, "Đang có / cần để nâng cấp · Cấp 0 lên 1", 17, 625},
		{"forge-keys", riverForgeConfirmHint, "Trái/phải chọn · Enter xem/đồng ý · Esc quay lại", 16, 627},
		{"interior-buy", interior(r.InteriorBuy, 1, 2), "Mua 1 món · 60 xu · kho 1 sang 2", 23, 600},
		{"interior-place", interior(r.InteriorPlace, 2, 1), "Đặt 1 món · kho 2 sang 1", 23, 600},
		{"interior-reclaim", interior(r.InteriorReclaim, 1, 2), "Thu hồi về kho · 1 sang 2", 23, 600},
		{"stall-material", fmt.Sprintf(riverStallMaterialCopy, 120, 90, 160), "Mang theo: 120 còn 90 vật liệu · Sau bán: 160 xu", 16, 480},
		{"instant-workshop", riverWorkshopOutputCue, "ra", 17, 27},
		{"timed-workshop", fmt.Sprintf(riverTimedRecipeCopy, 2, "Táo", 1, "Nước ép táo", 45), "2 Táo cho 1 Nước ép táo · 45 phút game", 17, 535},
		{"timed-schedule", processingSchedule(r.ProcessingJob{StartMinute: 11 * 60, ReadyMinute: 11*60 + 45}), "Bắt đầu Ngày 1 · 11:00 · Xong Ngày 1 · 11:45", 15, 535},
		{"greenhouse", fmt.Sprintf(riverGreenhouseSeedCopy, r.GreenhouseSeedOutput), "1 nông sản cho 2 hạt cùng giống · 0 xu", 15, 349},
		{"seed-picker", riverCropPickerPageHint, "Cuộn / PgUp · PgDn / D-pad lên/xuống qua trang", 15, 1058},
		{"resident-confirm", riverResidentConfirmHint, "Lên/xuống / Tab chọn · Enter xác nhận · Esc quay lại", 17, 940},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("%q != %q", tc.got, tc.want)
			}
			for _, scale := range []float64{0.75, 1} {
				size, limit := tc.size*scale, tc.width*scale
				w := ui.measure(tc.got, size)
				if w > limit {
					t.Fatalf("%.2fx %.2f > %.2f px: %q", scale, w, limit, tc.got)
				}
				glyphs := text.AppendLazyGlyphs(nil, tc.got, ui.labelFace(size), nil)
				if len(glyphs) == 0 {
					t.Fatal("no shaped glyphs")
				}
				for _, glyph := range glyphs {
					if glyph.GID == 0 {
						t.Fatalf("%.2fx missing glyph at byte %d: %q", scale, glyph.StartIndexInBytes, tc.got)
					}
				}
				t.Logf("%.2fx %.2f / %.2f px", scale, w, limit)
			}
		})
	}
}

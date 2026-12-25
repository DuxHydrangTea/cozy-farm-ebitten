package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestGardenPreviewCopyUsesRealQuoteAndCancel(t *testing.T) {
	var donationCopies, claimCopies []gardenPreviewCopy
	newScene := func(scene string) *riverGame {
		t.Helper()
		g := farmCheckGame()
		t.Cleanup(g.closeGardenBoard)
		if err := g.prepareRiverFarmQAScene(scene); err != nil {
			t.Fatal(err)
		}
		return g
	}
	click := func(g *riverGame, id int) {
		t.Helper()
		if err := g.gardenQAClick(id); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func(g *riverGame) []byte {
		t.Helper()
		b, err := json.Marshal(g.s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	assertCancel := func(g *riverGame) {
		t.Helper()
		b := snapshot(g)
		click(g, gardenCancel)
		if g.gardenPreviewing() || !bytes.Equal(b, snapshot(g)) {
			t.Fatal("cancel altered persistent state")
		}
	}
	donation := func(g *riverGame, expected string, finished bool) {
		t.Helper()
		if g.gardenBoard.donate == nil {
			t.Fatal("no actual donation quote")
		}
		before := snapshot(g)
		q := g.gardenBoard.donate.Quote()
		p := gardenDonatePreviewCopy(q)
		if p.result != expected || p.guidance != "Xác nhận mới trừ vật liệu; hủy không mất gì." || !strings.Contains(p.heading, "chưa trừ đồ") {
			t.Fatal(p)
		}
		whole := strings.Join([]string{p.heading, p.action, p.result, p.completion, p.warning, p.guidance}, " ")
		if strings.Count(whole, "không hoàn lại") != 1 || strings.Contains(whole, "Đã góp") || strings.Contains(whole, "Đã đóng góp") || ((p.completion != "") != finished) {
			t.Fatal("misleading preview copy", p)
		}
		if finished && (!strings.HasPrefix(p.completion, "Nếu xác nhận:") || !strings.Contains(p.completion, gardenDayTime(q.After.ReadyMinute))) {
			t.Fatal(p.completion)
		}
		if !bytes.Equal(before, snapshot(g)) {
			t.Fatal("copy mutated actual state")
		}
		donationCopies = append(donationCopies, p)
		assertCancel(g)
	}
	g := newScene("garden-preview")
	donation(g, "Sau xác nhận: góp 2/20 · còn 28", false)
	g = newScene("garden-partial")
	click(g, gardenPlus)
	click(g, gardenPreview)
	donation(g, "Sau xác nhận: góp 3/20 · còn 27", false)
	g = newScene("garden-funding")
	click(g, gardenMax)
	click(g, gardenPreview)
	donation(g, "Sau xác nhận: góp 20/20 · còn 10", false)
	g = newScene("garden-funding")
	for i := 0; i < 3; i++ {
		if err := g.gardenQADonate(i, true); err != nil {
			t.Fatal(err)
		}
	}
	click(g, gardenLine+3)
	click(g, gardenMax)
	click(g, gardenPreview)
	donation(g, "Sau xác nhận: góp 120/120 · còn 80", true)
	g = newScene("garden-claim-preview")
	q := g.gardenBoard.claim.Quote()
	before := snapshot(g)
	p := gardenClaimPreviewCopy(q)
	if p.action != fmt.Sprintf("Sau xác nhận: nhận %d %s", q.Before.SeedReward.Quantity, q.Before.SeedReward.Item.Name()) ||
		p.result != fmt.Sprintf("Lần kế tiếp sau khi nhận: ngày %d · 06:00", q.After.NextClaimDawnDay+1) ||
		p.guidance != "Xác nhận mới nhận hạt; hủy vẫn giữ phần hạt ở vườn." ||
		!strings.Contains(p.heading, "chưa thay đổi túi") || p.warning != "" || strings.Contains(p.action, "Đã nhận") || strings.Contains(p.action, "+") {
		t.Fatal(p)
	}
	if !bytes.Equal(before, snapshot(g)) {
		t.Fatal("claim copy altered state")
	}
	claimCopies = append(claimCopies, p)
	assertCancel(g)
	if !g.s.CommunityGardenView().ClaimReady {
		t.Fatal("cancel consumed the waiting reward")
	}
	g = newScene("garden-full")
	before = snapshot(g)
	g.gardenActivate(gardenClaim)
	if g.gardenPreviewing() || !bytes.Equal(before, snapshot(g)) || g.s.CommunityGardenView().ClaimDisabled != r.GardenBagFull {
		t.Fatal("full bag fabricated preview/reward")
	}
	// With a nearly full bag the genuine quote still opens, and its text remains projected.
	g.s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: (r.BagSlots - 1) * r.StackLimit}
	click(g, gardenClaim)
	p = gardenClaimPreviewCopy(g.gardenBoard.claim.Quote())
	if !strings.HasPrefix(p.action, "Sau xác nhận: nhận ") || p.guidance == "" {
		t.Fatal(p)
	}
	claimCopies = append(claimCopies, p)
	assertCancel(g)

	notoBytes, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	noto, err := text.NewGoTextFaceSource(bytes.NewReader(notoBytes))
	if err != nil {
		t.Fatal(err)
	}
	type line struct {
		str                   string
		size, width, y, nextY float64
	}
	for _, font := range []*text.GoTextFaceSource{riverMetricsTestFont(t), noto} {
		u := &Game{font: font, riverMetrics: &riverTextMetrics{}}
		verify := func(lines []line) {
			t.Helper()
			for _, l := range lines {
				if l.str == "" {
					continue
				}
				w, h := text.Measure(l.str, u.labelFace(l.size), 0)
				if w > l.width || l.y+h+2 > l.nextY {
					t.Fatalf("preview text overflows base layout: %q %.1fx%.1f vs %.1f", l.str, w, h, l.width)
				}
				for _, screen := range [][2]int{{960, 600}, {1280, 720}} {
					scale := math.Min(float64(screen[0])/1280, float64(screen[1])/720)
					if l.size*scale < 13 || ((l.width-w)*scale) < 2 {
						t.Fatal("unreadable preview", screen, l.str, l.size*scale)
					}
				}
			}
		}
		for _, p := range donationCopies {
			verify([]line{{p.heading, 27, 992, 166, 221}, {p.action, 24, 736, 221, 260}, {p.result, 21, 736, 260, 348}, {p.completion, 22, 992, 348, 392}, {p.warning, 20, 992, 392, 515}, {p.guidance, 18, 968, 594, 624}})
		}
		for _, p := range claimCopies {
			verify([]line{{p.heading, 26, 992, 166, 239}, {p.action, 24, 744, 239, 284}, {p.result, 21, 744, 284, 515}, {p.guidance, 18, 968, 594, 624}})
		}
	}
}

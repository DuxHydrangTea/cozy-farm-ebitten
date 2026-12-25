package desktop

import (
	"bytes"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"os"
	"strings"
	"testing"
)

func TestAffinityPortraitNoticeWrapPreservesReceipt(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("affinity-talk"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.msg, "+1 thiện cảm") {
		t.Fatal(g.msg)
	}
	notoBytes, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	noto, err := text.NewGoTextFaceSource(bytes.NewReader(notoBytes))
	if err != nil {
		t.Fatal(err)
	}
	for _, font := range []*text.GoTextFaceSource{riverMetricsTestFont(t), noto} {
		u := &Game{font: font, riverMetrics: &riverTextMetrics{}}
		for _, msg := range []string{g.msg, g.msg + " · Mẩu chuyện mới!", "Chị Hoa: Trời mưa rồi, nhớ giữ ấm nhé. Chậu bên sạp cây vừa lên hai lá. Lát nữa tôi ghé nhà kính hỏi cô Liên xem đã sang chậu được chưa."} {
			lines := townPortraitNoticeLayout(u, msg)
			if len(lines) > 3 || len(lines) == 0 {
				t.Fatal(lines)
			}
			var got []string
			for _, l := range lines {
				got = append(got, l.text)
				if l.y < 0 || l.y+20 > 66 {
					t.Fatal("vertical overflow", l)
				}
				if u.measure(l.text, l.size) > townPortraitNoticeWidth+1 {
					t.Fatal("horizontal overflow before fit", l, u.measure(l.text, l.size))
				}
				for _, scale := range []float64{.75, 1} {
					if (588-82-townPortraitNoticeWidth)*scale < 20 || l.size*scale < 12 {
						t.Fatal("margin/font", l, scale)
					}
				}
			}
			want := strings.Join(strings.Fields(strings.Replace(msg, " · +", " +", 1)), " ")
			if strings.Join(got, " ") != want {
				t.Fatal("notice lost text", got, want)
			}
			if strings.Contains(msg, " · +") && !lines[len(lines)-1].receipt {
				t.Fatal("receipt not isolated")
			}
		}
	}
}

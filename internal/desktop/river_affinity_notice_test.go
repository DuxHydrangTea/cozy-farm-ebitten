package desktop

import (
	"bytes"
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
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
	messages := []string{g.msg, g.msg + " · Mẩu chuyện mới!"}
	for _, npc := range rc.Active().Town.Residents {
		if _, ok := r.AffinityProfile(npc.ID); !ok {
			continue
		}
		base := []string{"Đã làm quen " + npc.Name + " · " + npc.Line, npc.Name + ": Trời mưa rồi, nhớ giữ ấm nhé. " + npc.Line, npc.Name + ": Chào buổi tối! " + npc.Line}
		for _, routine := range rc.Active().TownLife.Routines {
			if routine.ResidentID == npc.ID {
				for _, line := range routine.Lines {
					base = append(base, npc.Name+": "+line)
				}
			}
		}
		for _, line := range base {
			messages = append(messages, line, line+" · +1 thiện cảm", line+" · +1 thiện cảm · Mẩu chuyện mới!")
		}
	}
	if len(messages) < 80 {
		t.Fatal("insufficient authored notice coverage", len(messages))
	}
	for _, font := range []*text.GoTextFaceSource{riverMetricsTestFont(t), noto} {
		u := &Game{font: font, riverMetrics: &riverTextMetrics{}}
		for _, msg := range messages {
			lines := townPortraitNoticeLayout(u, msg)
			if len(lines) > 4 || len(lines) == 0 {
				t.Fatal(lines)
			}
			height := townPortraitNoticeHeight(len(lines))
			panel := box{373, 705 - int(height), 588, int(height)}
			for _, b := range townWorldButtons() {
				if cropOverlap(panel, b) != 0 {
					t.Fatal("notice overlaps HUD", panel, b)
				}
			}
			var got []string
			for _, l := range lines {
				got = append(got, l.text)
				if l.y < 0 || l.y+20 > height {
					t.Fatal("vertical overflow", l)
				}
				if u.measure(l.text, l.size) > townPortraitNoticeWidth+1 {
					t.Fatal("horizontal overflow before fit", l, u.measure(l.text, l.size))
				}
				for _, scale := range []float64{.75, 1} {
					if (588-82-townPortraitNoticeWidth)*scale < 20 || l.size < 16 || l.size*scale < 12 {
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

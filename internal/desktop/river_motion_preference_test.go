package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestRiverMotionGateFreshInput(t *testing.T) {
	for _, view := range [][2]int{{960, 600}, {1280, 720}} {
		var gate riverMotionGate
		in := riverMotionInput{active: true, focused: true, viewport: view}
		w := func(edit func(*riverMotionInput), want bool) {
			t.Helper()
			x := in
			if edit != nil {
				edit(&x)
			}
			if got := gate.step(x); got != want {
				t.Fatalf("input=%+v got=%t want=%t", x, got, want)
			}
		}
		w(func(x *riverMotionInput) { x.toggleTap, x.toggleDown = true, true }, false) // opening held
		w(nil, false)
		w(func(x *riverMotionInput) { x.toggleTap, x.toggleDown = true, true }, true)
		w(func(x *riverMotionInput) { x.toggleDown = true }, false)
		w(nil, false)
		w(func(x *riverMotionInput) { x.hit, x.press, x.down = true, true, true }, false)
		w(func(x *riverMotionInput) { x.hit, x.release = true, true }, true)
		w(nil, false)
		w(func(x *riverMotionInput) { x.hit, x.press, x.down = true, true, true }, false)
		w(func(x *riverMotionInput) { x.down = true }, false) // drag outside
		w(func(x *riverMotionInput) { x.hit, x.release = true, true }, false)
		w(nil, false)
		w(func(x *riverMotionInput) { x.hit, x.press, x.down = true, true, true }, false)
		w(func(x *riverMotionInput) { x.focused = false; x.down = true }, false)
		w(func(x *riverMotionInput) { x.hit, x.release = true, true }, false)
		w(nil, false)
		w(func(x *riverMotionInput) { x.hit, x.press, x.down = true, true, true }, false)
		w(func(x *riverMotionInput) {
			x.viewport = [2]int{view[0] + 1, view[1] + 1}
			x.hit, x.release = true, true
		}, false)
		w(nil, false)
		w(func(x *riverMotionInput) { x.hit, x.press, x.down = true, true, true }, false)
		w(func(x *riverMotionInput) { x.blocked = true; x.hit, x.release = true, true }, false)
		w(nil, false)
		w(func(x *riverMotionInput) {
			x.toggleTap, x.toggleDown, x.press, x.down, x.hit = true, true, true, true, true
		}, false)
		w(func(x *riverMotionInput) { x.hit, x.release = true, true }, false)
		w(nil, false)
		w(func(x *riverMotionInput) { x.toggleTap, x.toggleDown = true, true }, true)
		w(func(x *riverMotionInput) { x.active = false; x.toggleDown = true }, false)
		w(func(x *riverMotionInput) { x.toggleTap, x.toggleDown = true, true }, false)
	}
}

func TestRiverMotionNativeAndBrowserPreference(t *testing.T) {
	base := t.TempDir()
	q := newNativeRiverMotionPreference(base, false)
	q.toggle()
	if !q.reduced || q.write != nil {
		t.Fatal("preview not session-only")
	}
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Fatal("preview wrote")
	}
	p := newNativeRiverMotionPreference(base, true)
	if p.reduced || p.write == nil {
		t.Fatal("default native preference")
	}
	p.toggle()
	if again := newNativeRiverMotionPreference(base, true); !again.reduced {
		t.Fatal("native reload failed")
	}
	p.toggle()
	if again := newNativeRiverMotionPreference(base, true); again.reduced {
		t.Fatal("native off reload failed")
	}
	if _, err := os.Stat(filepath.Join(base, "CozyFarmGolang", "river-v1.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("native setting touched progress")
	}
	var saved string
	browser := func(fallback bool, raw string, found bool) riverMotionPreference {
		return loadRiverBrowserMotion(fallback,
			func() (string, bool, error) { return raw, found, nil },
			func(v string) error { saved = v; return nil })
	}
	b := browser(true, "", false)
	if !b.reduced {
		t.Fatal("OS reduced default ignored")
	}
	b.toggle()
	if b.reduced || saved != "false" {
		t.Fatal("explicit browser off")
	}
	if got := browser(true, saved, true); got.reduced {
		t.Fatal("stored false lost to OS preference")
	}
	b = browser(false, "true", true)
	if !b.reduced {
		t.Fatal("stored true lost")
	}
	b = browser(true, "invalid", true)
	if !b.reduced || b.write != nil {
		t.Fatal("malformed setting not protected")
	}
	b = loadRiverBrowserMotion(true, func() (string, bool, error) { return "", false, errors.New("blocked") }, nil)
	if !b.reduced || b.write != nil {
		t.Fatal("blocked storage fallback")
	}
	b = loadRiverBrowserMotion(false, func() (string, bool, error) { return "", false, nil }, func(string) error { return errors.New("blocked") })
	b.toggle()
	if !b.reduced || b.status != "Không lưu được tùy chọn · chỉ áp dụng trong phiên." {
		t.Fatal("failed browser writes should leave session choice")
	}
}

func TestRiverMotionToggleSettlesOnlyPresentation(t *testing.T) {
	g := farmCheckGame()
	g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}}
	g.timedFeel.ready = map[timedReadyKey]int{{"station", 2}: 20}
	g.timedFeel.lastSequence = 7
	g.miningFeel.impact = riverMiningImpact{id: "node", age: 1}
	g.miningFeel.sequence = 9
	g.miningFeel.receipt[0] = riverMiningReceipt{count: 3, age: 4}
	g.forge.receipts[0] = riverForgeReceipt{sequence: 8, age: 5, spark: true}
	g.originalFX = riverOriginalFX{owner: g.s, discoveryLife: 20, discoveryScope: "farm", steamAge: 3}
	g.residentOrders.feel.lastSequence = 11
	g.residentOrders.feel.deliveryOffer = "order"
	g.kitchenPanel.flash, g.marketPanel.flash = 20, 20
	g.affinityPanel.flash, g.gardenBoard.flash = 20, 20
	g.gardenCeremonyFlash = 25
	g.kitchenPanel.message, g.marketPanel.message = "receipt", "receipt"
	g.s.Economy.Bag[r.EggItem] = 4
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	p := riverMotionPreference{}
	for _, want := range []bool{true, false} {
		p.toggle()
		g.applyRiverMotion(&p)
		after, err := json.Marshal(g.s)
		if err != nil || string(before) != string(after) || g.ui.reduced != want {
			t.Fatal("toggle changed world or wrong choice", err)
		}
		if len(g.timedFeel.ready) != 0 || g.timedFeel.lastSequence != 7 || g.originalFX.discoveryLife != 0 || g.originalFX.steamAge != 0 ||
			g.miningFeel.impact.id != "" || g.miningFeel.sequence != 9 || g.miningFeel.receipt[0].count != 3 ||
			g.forge.receipts[0].spark || g.forge.receipts[0].sequence != 8 || !g.forge.receipts[0].visible() ||
			g.residentOrders.feel.deliveryOffer != "" || g.residentOrders.feel.lastSequence != 11 ||
			g.kitchenPanel.flash != 0 || g.marketPanel.flash != 0 || g.affinityPanel.flash != 0 || g.gardenBoard.flash != 0 || g.gardenCeremonyFlash != 0 ||
			g.kitchenPanel.message != "receipt" || g.marketPanel.message != "receipt" {
			t.Fatal("old motion replay or lost genuine receipt")
		}
	}
}

func TestRiverMotionHelpGeometry(t *testing.T) {
	data, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	noto, err := text.NewGoTextFaceSource(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, face := range []*text.GoTextFaceSource{riverMetricsTestFont(t), noto} {
		u := &Game{font: face, riverMetrics: &riverTextMetrics{}}
		for _, b := range []box{riverMotionFarmHelp, riverMotionTownHelp, riverMotionInteriorHelp} {
			for _, label := range []string{"Giảm chuyển động: Bật", "Giảm chuyển động: Tắt"} {
				sz := 19.
				if w := u.measure(label, sz); w > float64(b.w-16) {
					sz *= float64(b.w-16) / w
				}
				if sz < 16 || sz*.75 < 12 {
					t.Fatal("motion label too small", b, label, sz)
				}
			}
		}
		if 246+u.measure("Nông trại bên suối", 32) > float64(riverMotionFarmHelp.x-6) || riverMotionFarmHelp.x+riverMotionFarmHelp.w > 764 {
			t.Fatal("farm help title/toggle/status overlap", u.measure("Nông trại bên suối", 32))
		}
		if 284+u.measure("Sổ tay phố chợ", 30) > float64(riverMotionTownHelp.x-6) || cropOverlap(riverMotionTownHelp, townBookClose.b) != 0 {
			t.Fatal("town help title/toggle/close overlap")
		}
		if cropOverlap(riverMotionFarmHelp, riverBack.b) != 0 || cropOverlap(riverMotionFarmHelp, riverGuideHelp.b) != 0 {
			t.Fatal("farm toggle overlaps existing help controls")
		}
	}
}

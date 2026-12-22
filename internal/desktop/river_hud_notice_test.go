package desktop

import "testing"

func TestRiverTopNoticeKeepsSingleGeometryAndSeparatesConcurrentLayers(t *testing.T) {
	const world = "Chuyến hàng 06:00 · Đã nhận 10 xu"
	g := &riverGame{}
	single := riverTopNoticeLayout{text: world, worldY: 21, gridY: 74}
	for _, n := range []riverSaveNotice{{}, {text: "expired", ticks: 0}, {ticks: 10}} {
		g.saveNotice = n
		if got := g.layoutRiverTopNotice(world); got != single {
			t.Fatalf("single HUD geometry changed: %+v", got)
		}
	}
	g.saveNotice = riverSaveNotice{text: "Đã lưu nông trại", ticks: 195}
	if got := g.layoutRiverTopNotice(""); got.text != "" || got.gridY != 74 {
		t.Fatalf("save alone moved the F6 strip: %+v", got)
	}
	both := g.layoutRiverTopNotice(world)
	if both.text != world || both.worldY != 63 || both.gridY != 116 ||
		both.worldY < riverSaveToastY+riverSaveToastH+8 || both.gridY < both.worldY+riverWorldNoticeH+8 {
		t.Fatalf("notices/atlas need distinct rows at full size: %+v", both)
	}
	g.saveNotice = riverSaveNotice{text: "Bản lưu đã đổi.", failed: true}
	g.saveConflict = true
	if got := g.layoutRiverTopNotice(world); got != both {
		t.Fatalf("sticky notice must also reserve a row: %+v", got)
	}
	g.saveExit.open = true
	if g.riverSaveToastVisible() || g.layoutRiverTopNotice(world) != single {
		t.Fatal("safe exit, not a shifted toast, must take priority")
	}
}

func TestRiverTopNoticeLeavesPausedHeadersAndPendingStateAlone(t *testing.T) {
	for name, open := range map[string]func(*riverGame){
		"help":  func(g *riverGame) { g.help = true },
		"bag":   func(g *riverGame) { g.inv.open = true },
		"map":   func(g *riverGame) { g.mapOpen = true },
		"farm":  func(g *riverGame) { g.farmPanel.open = true },
		"seeds": func(g *riverGame) { g.cropPicker = true },
	} {
		t.Run(name, func(t *testing.T) {
			g := &riverGame{msg: "Giao hàng", notice: 147, saveNotice: riverSaveNotice{text: "Đã lưu nông trại", ticks: 120}}
			open(g)
			if got := g.layoutRiverTopNotice(g.msg); got.text != "" || got.gridY != 74 ||
				g.msg != "Giao hàng" || g.notice != 147 || g.saveNotice.ticks != 120 || !g.riverSaveToastVisible() {
				t.Fatalf("paused render changed notification state: %+v", got)
			}
			g.saveNotice.ticks = 0
			if got := g.layoutRiverTopNotice(g.msg); got.text != g.msg || got.worldY != 21 {
				t.Fatalf("omitting the underneath strip was not limited to a concurrent toast: %+v", got)
			}
		})
	}
}

func TestRiverCropCardAvoidsOnlyAnIntersectingDisplacedInspector(t *testing.T) {
	card := box{666, 154, 280, 145}
	displaced := box{340, 116, 600, 52}
	moved := farmCropCardAvoidGrid(card, displaced)
	if moved.x != card.x || moved.y != 174 || moved.w != card.w || moved.h != card.h {
		t.Fatalf("crop card did not clear shifted F6 strip: %+v", moved)
	}
	for _, b := range []box{{940, 154, 280, 145}, {666, 168, 280, 145}, {666, 200, 280, 145}} {
		if got := farmCropCardAvoidGrid(b, displaced); got != b {
			t.Fatalf("nonintersecting crop card moved: %+v to %+v", b, got)
		}
	}
	if got := farmCropCardAvoidGrid(card, box{}); got != card {
		t.Fatal("empty reservation changed default crop geometry")
	}
}

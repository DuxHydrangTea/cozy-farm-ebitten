package desktop

import (
	"cozyfarm.local/golang/internal/bedtime"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
)

type restView struct {
	pointer, painted, wait, invalid bool
	at                              world.Vec
	day                             int
	shown                           bedtime.Report
}

func bedReach(s *farm.State, pointer bool) bool {
	r := 75.
	if pointer {
		r = 100
	}
	return s.Area == farm.Farm && world.Dist2(s.Player, world.BedPos) <= r*r
}
func (g *Game) restStart(point bool) {
	if !bedReach(&g.state, point) {
		g.note(g.tr("Stand closer to the farmhouse.", "Hãy đến gần nhà nông hơn."))
		return
	}
	if g.state.Clock < farm.Dusk {
		g.note(g.tr("Come back after dusk to sleep.", "Hãy về nhà sau hoàng hôn để ngủ."))
		return
	}
	report := bedtime.Forecast(&g.state)
	if !report.Required {
		g.restFinish(point)
		return
	}
	g.bed = restView{pointer: point, at: g.state.Player, day: g.state.Day, wait: true}
	g.enter(sleep)
}
func (g *Game) restFinish(pointer bool) {
	prev := g.state.Day
	if !g.state.SleepAtBed(pointer) {
		g.note(g.tr("Cannot sleep here or advance another day.", "Không thể ngủ ở đây hoặc sang ngày mới."))
		return
	}
	g.bed = restView{}
	g.enter(playing)
	if g.opt.Demo || g.opt.Smoke {
		g.note(fmt.Sprintf(g.tr("Day %d. Good morning! Demo progress stays in this session.", "Ngày %d. Chào buổi sáng! Chơi thử không lưu."), g.state.Day))
		return
	}
	if g.opt.Save == nil {
		g.note(fmt.Sprintf(g.tr("Day %d. Good morning! Progress was not saved.", "Ngày %d. Chào buổi sáng! Tiến trình chưa được lưu."), g.state.Day))
		return
	}
	if e := g.opt.Save(g.state); e != nil {
		g.note(fmt.Sprintf(g.tr("Day %d. Morning save failed: %v", "Ngày %d. Không lưu được buổi sáng: %v"), g.state.Day, e))
		return
	}
	if farm.Season(prev) != farm.Season(g.state.Day) {
		g.note(fmt.Sprintf(g.tr("%s begins. Progress saved.", "Bắt đầu %s. Đã lưu tiến trình."), g.restSeason(g.state.Day)))
		return
	}
	g.note(fmt.Sprintf(g.tr("Day %d. Good morning! Progress saved.", "Ngày %d. Chào buổi sáng! Đã lưu tiến trình."), g.state.Day))
}
func (g *Game) restSeason(day int) string {
	return g.tr([4]string{"Spring", "Summer", "Autumn", "Winter"}[farm.Season(day)], [4]string{"Xuân", "Hạ", "Thu", "Đông"}[farm.Season(day)])
}
func (g *Game) restButtons() (box, box) {
	x, y := (g.w-654)/2, (g.h-420)/2
	return box{x + 25, y + 348, 285, 43}, box{x + 332, y + 348, 296, 43}
}
func (g *Game) restClear() {
	if g.menu != sleep {
		return
	}
	g.pressedButton = 0
	g.bed.wait = true
	g.bed.painted = false
	// A pointer reach is valid only for its original, uninterrupted review.
	if g.bed.pointer {
		g.bed.invalid = true
		g.bed.pointer = false
	}
}
func (g *Game) restPaint() bedtime.Report {
	r := bedtime.Forecast(&g.state)
	g.bed.shown = r
	g.bed.painted = true
	return r
}
func (g *Game) restInput(i input) error {
	b := &g.bed
	if i.back || i.pause {
		g.bed = restView{}
		g.enter(playing)
		return nil
	}
	if b.wait {
		if !i.confirm && !i.padHeld && !i.mouseHold && !i.click && !i.ok && !i.interact {
			b.wait = false
		}
		return nil
	}
	if i.nav || i.up || i.down || i.roll != 0 || i.slot >= 0 {
		g.pressedButton = 0
		return nil
	}
	keyboard := i.interact || i.ok
	if keyboard && (i.mouseHold || i.click || i.release) {
		g.pressedButton = 0
		return nil
	}
	if !b.painted {
		return nil
	}
	hit := 0
	if i.click || i.release {
		stay, rest := g.restButtons()
		if stay.contains(i.mx, i.my) {
			hit = 1
		} else if rest.contains(i.mx, i.my) && !b.shown.Final && !b.invalid {
			hit = 2
		}
		if !g.clickButton(i, hit) {
			return nil
		}
		if hit == 1 {
			g.bed = restView{}
			g.enter(playing)
			return nil
		}
	}
	if keyboard || hit == 2 {
		if b.invalid || b.day != g.state.Day || b.at != g.state.Player || !bedReach(&g.state, b.pointer) || g.state.Clock < farm.Dusk {
			g.bed = restView{}
			g.enter(playing)
			g.note(g.tr("The bedtime review changed. Approach the farmhouse again.", "Tình trạng đã đổi. Hãy đến nhà nông lần nữa."))
			return nil
		}
		r := bedtime.Forecast(&g.state)
		if b.shown != r {
			g.restClear()
			return nil
		}
		if !r.Final {
			g.restFinish(b.pointer)
		}
	}
	return nil
}
func (g *Game) restForecastLines(r bedtime.Report) []string {
	out := make([]string, 0, 10)
	if r.Final {
		out = append(out, fmt.Sprintf(g.tr("Day %d is the final day. There is no next morning.", "Ngày %d là ngày cuối. Không còn buổi sáng tiếp theo."), r.Day))
	} else {
		out = append(out, fmt.Sprintf(g.tr("Today: day %d    /    Tomorrow: day %d, %s, %s", "Hôm nay: ngày %d    /    Ngày mai: ngày %d, %s, %s"), r.Day, r.NextDay, g.restSeason(r.NextDay), g.weatherName(studioSky(r.NextDay, 0))))
	}
	out = append(out, fmt.Sprintf(g.tr("Ripe plots: %d    /    Bag room to harvest: %d", "Ô chín: %d    /    Túi còn chỗ thu: %d"), r.Plots, r.Harvestable))
	eta := func(item, n int) string {
		if n < 0 {
			return g.tr("none pending", "chưa có")
		}
		return fmt.Sprintf(g.tr("%s in %d daylight sec", "%s sau %d giây ban ngày"), g.item(item), n)
	}
	if !r.Final {
		out = append(out, g.tr("Next crop: ", "Cây sắp chín: ")+eta(r.NextCrop, r.CropSeconds))
	}
	out = append(out, fmt.Sprintf(g.tr("Ready animal products: %d    /    Bag room to collect: %d", "Sản phẩm sẵn: %d    /    Túi còn chỗ thu: %d"), r.Animals, r.Collectible))
	if !r.Final {
		out = append(out, g.tr("Next product: ", "Sản phẩm kế: ")+eta(r.NextProduct, r.AnimalSeconds))
	}
	if r.Due > 0 {
		out = append(out, fmt.Sprintf(g.tr("Due tonight: %d deliveries    /    Jointly deliverable: %d", "Đơn đến hạn tối nay: %d    /    Có thể giao cùng lúc: %d"), r.Due, r.Deliverable))
		if r.FirstNeighbor >= 0 {
			out = append(out, fmt.Sprintf(g.tr("Start with %s. Deliver before you sleep.", "Hãy gặp %s trước và giao đơn trước khi ngủ."), [2]string{"Mira", "Theo"}[r.FirstNeighbor]))
		}
	} else {
		out = append(out, g.tr("No accepted orders expire tonight.", "Không có đơn đã nhận nào hết hạn tối nay."))
	}
	if r.CourierCoins > 0 {
		out = append(out, fmt.Sprintf(g.tr("Optional Courier ready: %d coins. The request changes at dawn.", "Đơn chợ tùy chọn: đủ hàng, %d xu. Đơn đổi vào sáng mai."), r.CourierCoins))
	}
	if r.Festival {
		out = append(out, g.tr("Tomorrow: festival at the Town fountain.", "Ngày mai có lễ hội tại đài phun nước thị trấn."))
	}
	if r.Final {
		out = append(out, g.tr("You can still harvest ready produce. Unfinished work cannot grow tonight.", "Vẫn thu được đồ đã sẵn. Cây và vật nuôi không tiến triển đêm nay."))
	} else {
		out = append(out, g.tr("Ripe crops and ready animal products will wait overnight.", "Cây chín và sản phẩm đã sẵn sẽ không mất qua đêm."))
	}
	return out
}
func (g *Game) restDraw(s *ebiten.Image) {
	r := g.restPaint()
	x, y := float64(g.w-654)/2, float64(g.h-420)/2
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{25, 32, 25, 172})
	fill(s, x, y, 654, 420, cream)
	border(s, x, y, 654, 420, 3, deep)
	g.label(s, x+26, y+19, g.tr("BEFORE YOU REST", "TRƯỚC KHI NGỦ"), 22, deep)
	lines := g.restForecastLines(r)
	for j, line := range lines {
		c := deep
		if j == 0 {
			c = wood
		}
		g.fitLabel(s, x+27, y+61+float64(j)*25, 600, line, 15, c)
	}
	a, b := g.restButtons()
	for j, q := range []box{a, b} {
		fg, bg := cream, deep
		txt := g.tr("Keep playing   Esc / B", "Chơi tiếp   Esc / B")
		if j == 1 {
			bg, fg = maize, deep
			txt = g.tr("Sleep   E / Enter / A", "Đi ngủ   E / Enter / A")
			if r.Final || g.bed.invalid {
				bg = trackDark
				txt = g.tr("Cannot sleep", "Không thể đi ngủ")
			}
		}
		fill(s, float64(q.x), float64(q.y), float64(q.w), float64(q.h), bg)
		g.fitLabel(s, float64(q.x+12), float64(q.y+11), float64(q.w-24), txt, 16, fg)
	}
}
func (g *Game) setupRestSmoke(scene string) bool {
	if scene != "bedtime" && scene != "bedtime-final" {
		return false
	}
	g.state.Day = 6
	g.state.Level = 2
	g.state.Player = world.BedPos.Add(world.Vec{Y: 35})
	g.state.Clock = 505
	if scene == "bedtime-final" {
		g.state.Day = farm.LastDay
	}
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.state.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: .62, Fertilized: true}
	g.state.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	g.state.Animals[1] = farm.Animal{Kind: farm.Duck, Progress: .55, Feed: 12}
	g.restStart(false)
	return true
}

// Package guide is immutable/read-only presentation data for the original
// three-chapter Vietnamese guide and four-category control reference.
package guide

import (
	"cozyfarm.local/golang/internal/bag"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/planner"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/trade"
	"fmt"
)

type Chapter int

const (
	FirstDay Chapter = iota
	TownWorkshop
	SaveProfile
	ChapterCount
)

var ChapterNames = [...]string{"Ngày đầu", "Chợ và xưởng", "Lưu và hồ sơ"}

type Context struct{ Pad, Demo, CanSave, CanReload, CanRecover, CanSaveOptions bool }

var seedNames = [...]string{"", "hạt lúa mì", "hạt quả mọng", "hạt dưa", "hạt bí ngô", "hạt củ cải tuyết", "hạt hướng dương", "hạt mận trăng"}
var produceNames = [...]string{"", "lúa mì", "quả mọng", "dưa", "bí ngô", "củ cải tuyết", "hướng dương", "mận trăng"}
var penNames = [...]string{"", "chuồng gà", "chuồng vịt", "chuồng bò", "chuồng cừu", "tổ ong"}

type seedTiming int

const (
	normal seedTiming = iota
	needsAmendment
	tooLate
)

func seedClock(g *farm.State, c int) seedTiming {
	if g.Day != farm.LastDay || c == 0 {
		return normal
	}
	cost := float32(farm.Rule(c).Seconds) / (1 + .04*float32(g.Level))
	if planner.Maturity(g.Day, float32(g.Clock), cost).Day == g.Day {
		return normal
	}
	if g.Inv[farm.Fertilizer] > 0 && planner.Maturity(g.Day, float32(g.Clock), cost/1.45).Day == g.Day {
		return needsAmendment
	}
	return tooLate
}
func seedFocus(g *farm.State, chest bool) int {
	stock := &g.Inv
	if chest {
		stock = &g.Stash
	}
	fits := func(c int) bool {
		return c >= 1 && c <= farm.CropMoonPlum && stock[farm.Rule(c).Seed] > 0 && farm.CanPlant(c, g.Day, g.Level) && seedClock(g, c) != tooLate
	}
	if !chest {
		if c := farm.SeedCrop(g.SelectedItem()); fits(c) {
			return c
		}
	}
	for c := farm.CropWheat; c <= farm.CropMoonPlum; c++ {
		if fits(c) {
			return c
		}
	}
	return 0
}
func equipSeed(g *farm.State, c int, pad, recovery bool) string {
	item, name := farm.Rule(c).Seed, seedNames[c]
	prefix := ""
	if recovery {
		prefix = "Hạt cứu hộ: "
	}
	if item == g.SelectedItem() {
		if pad {
			return prefix + "Đã chọn " + name + ". Bấm A ở ô trống."
		}
		return prefix + "Đã chọn " + name + ". Nhấn E ở ô trống."
	}
	if slot := bag.BoundSlot(g, item); slot >= 1 {
		if pad {
			return prefix + fmt.Sprintf("Dùng LB/RB chọn ô %d (%s), rồi bấm A.", slot+1, name)
		}
		return prefix + fmt.Sprintf("Nhấn %d chọn %s, rồi E ở ô trống.", slot+1, name)
	}
	if pad {
		return prefix + "Y mở túi, chọn " + name + ", rồi bấm A."
	}
	return prefix + "Mở túi (I), chọn " + name + ", rồi nhấn Enter."
}

// Copying the farm runs the authoritative food and reservation rules without
// spending anything or guessing whether an already-ready animal gets fed.
func feedAdvice(g *farm.State) (species, count int) {
	for b := farm.Chicken; b <= farm.Bee; b++ {
		sim := *g
		sim.WorkPen(b, farm.Hands, true)
		n := 0
		for i, a := range g.Animals {
			if a.Kind == b && a.Progress < 1 && a.Feed <= 0 && sim.Animals[i].Feed > 0 {
				n++
			}
		}
		if n > 0 {
			return b, n
		}
	}
	return 0, 0
}
func First(g *farm.State, c Context) [6]string {
	calendar, report := planner.Calendar(g), navigation.Inspect(g)
	day := fmt.Sprintf("Ngày %d · Hồ sơ Go riêng.", g.Day)
	if c.Demo {
		day = fmt.Sprintf("Ngày %d · Chơi thử, không lưu tiến trình vào hồ sơ Go.", g.Day)
	}
	seed, stored := seedFocus(g, false), seedFocus(g, true)
	useRecovery := seed == 0 && stored == 0 && calendar.RecoveryAvailable && seedClock(g, farm.CropWheat) != tooLate
	sow := "Chưa có hạt giống gieo được trong mùa này."
	switch {
	case calendar.Free == 0:
		if report.Collectible > 0 {
			sow = "Ruộng đã kín. Thu hoạch cây chín trước khi gieo tiếp."
		} else if report.Ready > 0 {
			sow = "Ruộng kín, túi đầy. Chừa chỗ để thu hoạch."
		} else if g.Day == farm.LastDay {
			sow = "Ruộng kín. Chỉ cây chín trước tối mới thu được."
		} else {
			sow = "Ruộng đã kín. Đợi cây lớn rồi thu hoạch."
		}
	case seed != 0 || stored != 0 || useRecovery:
		switch {
		case g.Area == farm.Town:
			sow = "Về trại qua cổng Tây trước khi gieo hoặc mở rương."
		case seed != 0:
			sow = equipSeed(g, seed, c.Pad, false)
		case stored != 0:
			sow = fmt.Sprintf("Rương cạnh nhà còn %d %s có thể lấy.", g.Stash[farm.Rule(stored).Seed], seedNames[stored])
		default:
			sow = equipSeed(g, farm.CropWheat, c.Pad, true)
		}
	case g.Day == farm.LastDay && seedClock(g, farm.CropWheat) == tooLate:
		sow = "Ngày cuối: không còn đủ nắng để gieo lúa mì mới."
	}
	ctx := "Gieo, thu hoạch rồi bán phần dư để dành xu mua hạt."
	hungry := 0
	for _, a := range g.Animals {
		if a.Kind == farm.Chicken {
			ctx = "Chừa một ít lúa mì để cho gà ăn."
		}
		if a.Kind > 0 && a.Feed <= 0 && a.Progress < 1 && a.Progress <= .999 {
			hungry++
		}
	}
	if g.Day == farm.LastDay {
		f := seed
		if f == 0 {
			f = stored
		}
		if f == 0 && useRecovery {
			f = farm.CropWheat
		}
		ctx = "Ngày cuối: ưu tiên thu hoạch cây đã chín."
		if g.Clock >= farm.Dusk {
			ctx = "Cây chưa chín sẽ không lớn thêm."
		} else if seedClock(g, f) == needsAmendment {
			ctx = "Giờ này phải gieo và bón ngay thì cây mới kịp chín."
		}
	}
	beast, feed := 0, 0
	if hungry > 0 {
		beast, feed = feedAdvice(g)
	}
	fit := orders.CoFit(g)
	due := 0
	for _, b := range g.Quests {
		for _, q := range b {
			if q.Status == quests.Active && q.PlayableDeadline() == g.Day {
				due++
			}
		}
	}
	next := "Mở bản đồ (M) để ghim nơi muốn đến."
	if c.Pad {
		next = "Bấm X mở bản đồ và ghim nơi muốn đến."
	}
	switch {
	case g.Clock >= farm.Dusk:
		switch {
		case fit.NPCReady > 0:
			next = "Có đơn giao được tối nay. Hãy giao trước khi ngủ."
		case due > 0:
			next = "Có đơn đến hạn tối nay. Kiểm tra trước khi về nhà."
		case g.Day == farm.LastDay:
			next = "Trời đã tối. Hôm nay là ngày cuối, không có sáng mai."
		default:
			next = "Trời đã tối. Về giường trong nhà để sang ngày mới."
		}
	case fit.NPCReady > 0:
		if c.Pad {
			next = "Có đơn giao được. Bấm X mở bản đồ tìm người nhận."
		} else {
			next = "Có đơn giao được. Nhấn M mở bản đồ tìm người nhận."
		}
	case report.Collectible > 0:
		next = "Có cây đã chín. Ghé ô đất để thu hoạch."
		if g.Area == farm.Town {
			next = "Có cây đã chín. Về trại qua cổng Tây để thu hoạch."
		}
	case report.AnimalCollectible > 0:
		next = "Có sản phẩm sẵn. Ghé chuồng hoặc tổ ong."
		if g.Area == farm.Town {
			next = "Về trại qua cổng Tây để lấy sản phẩm đã sẵn sàng."
		}
	case report.Ready > 0 || report.AnimalReady > 0:
		next = "Túi chật. Chừa chỗ trước khi thu hoạch hoặc lấy sản phẩm."
	case feed > 0:
		next = "Có vật nuôi đang đói. Chọn tay không để dùng thức ăn dư."
	case useRecovery:
		next = "Hết hạt và tiền: có thể gieo một ô lúa mì cứu trợ."
	case calendar.Free > 0 && seed == 0 && stored == 0 && seedClock(g, farm.CropWheat) != tooLate && g.Coins >= farm.Rule(farm.CropWheat).Price:
		next = "Ghé quầy hạt giống. Lúa mì gieo được quanh năm."
	case g.Day == 1 && g.Area == farm.Farm && calendar.Free > 0:
		next = "Bắt đầu ở ô đất trống gần nhà."
	}
	counts := fmt.Sprintf("%d ô trống, %d ô đã chín.", calendar.Free, report.Ready)
	if hungry > 0 {
		counts = fmt.Sprintf("%d ô trống, %d ô chín, %d vật nuôi đang đói.", calendar.Free, report.Ready, hungry)
	}
	priority := "Chờ thu hoạch để có chỗ cho vụ sau."
	switch {
	case report.Collectible > 0:
		for i, st := range report.Plots {
			if st == navigation.Ripe {
				name := produceNames[g.Plots[i].Crop]
				priority = fmt.Sprintf("Đến ô %d thu hoạch %s; túi còn chỗ.", i+1, name)
				if g.Area == farm.Town {
					priority = fmt.Sprintf("Về trại thu hoạch %s; túi còn chỗ.", name)
				}
				break
			}
		}
	case report.AnimalCollectible > 0:
		for i, st := range report.Pens {
			if st.Collectible > 0 {
				priority = "Đến " + penNames[i] + " lấy sản phẩm; túi còn chỗ."
				break
			}
		}
	case report.Ready > 0 || report.AnimalReady > 0:
		priority = "Có đồ sẵn; hãy chừa chỗ trong túi trước khi thu."
		if report.AnimalReady > 0 && g.Inv[farm.Fertilizer] >= farm.InventoryLimit {
			priority = "Túi đầy phân bón; hãy chừa chỗ trước khi lấy sản phẩm."
		}
	case feed > 0:
		if g.Area == farm.Town {
			priority = fmt.Sprintf("Về trại đến %s; có đủ thức ăn cho %d con.", penNames[beast], feed)
		} else if c.Pad {
			priority = fmt.Sprintf("Tay không, bấm A ở %s; thức ăn đủ cho %d con.", penNames[beast], feed)
		} else {
			priority = fmt.Sprintf("Tay không, nhấn E ở %s; thức ăn đủ cho %d con.", penNames[beast], feed)
		}
	case g.Clock >= farm.Dusk && g.Day == farm.LastDay:
		priority = "Hết nắng ngày cuối. Bạn vẫn có thể đi dạo."
		if c.CanSave && !c.Demo {
			priority = "Hết nắng ngày cuối. F5 vẫn có thể lưu thủ công."
		}
	case g.Clock >= farm.Dusk:
		priority = "Về nhà ngủ để cây tiếp tục lớn sáng mai."
	case calendar.Free > 0:
		switch {
		case seed != 0:
			priority = fmt.Sprintf("Túi còn %d %s có thể gieo.", g.Inv[farm.Rule(seed).Seed], seedNames[seed])
			if seedClock(g, seed) == needsAmendment {
				priority = "Gieo và bón ngay để cây kịp chín trước tối."
			}
		case stored != 0:
			if c.Pad {
				priority = "LB+B mở rương cạnh nhà để lấy hạt."
			} else {
				priority = "B mở rương cạnh nhà để lấy hạt."
			}
		case useRecovery:
			priority = "Chọn hạt lúa mì để gieo hạt cứu hộ."
		default:
			priority = "Xem mùa và giờ thu hoạch trong Lịch mùa vụ."
		}
	}
	return [6]string{day, sow, ctx, next, counts, priority}
}

func Market(g *farm.State) [5]string {
	wheat := farm.MarketQuote(farm.Wheat, g.Day)
	buy, sell := 0, 0
	for _, o := range trade.Rows(g, trade.Seeds, true) {
		if o.Key == "buy-seed" && o.Item == farm.WheatSeed && o.Reason == "" {
			buy = o.Count
			break
		}
	}
	for _, o := range trade.Rows(g, trade.Market, true) {
		if o.Key == "sell" && o.Item == farm.Wheat && o.Reason == "" {
			sell = o.Count
			break
		}
	}
	upgrade, recipe, starter := 0, 0, 0
	if materials, _, ok := trade.NextDeedMaterials(g.Level); ok {
		for _, m := range materials {
			if m.Item == farm.Wheat {
				upgrade += m.Amount
			}
		}
	}
	for _, item := range []int{farm.Bread, farm.Cheese, farm.WoolCake, farm.BerryTart, farm.SunflowerCrunch, farm.MoonPreserve} {
		if m, ok := trade.StandardMaterialsFor(item, g.Level); ok {
			for _, i := range m {
				if i.Item == farm.Wheat {
					recipe = max(recipe, i.Amount)
				}
			}
		}
	}
	if g.Level == 0 {
		starter = 1
	}
	keep := upgrade + recipe + starter
	forecast := "Ngày cuối cùng: không có giá sáng mai."
	if g.Day < farm.LastDay {
		next := farm.MarketQuote(farm.Wheat, g.Day+1)
		forecast = fmt.Sprintf("Dự báo sáng mai: lúa mì %d xu/phần (%+d).", next, next-wheat)
	}
	craft := "Xưởng làm bánh quả mọng, bánh giòn và mứt mận khi đủ nguyên liệu."
	switch {
	case g.Level < 1:
		craft = "Cấp 1 mở bánh quả mọng ở xưởng: 2 quả mọng + 1 trứng."
	case g.Level < 3:
		craft = "Cấp 3 mở bánh giòn: hướng dương, trứng và lúa mì."
	case g.Level < 4:
		craft = "Cấp 4 mở mứt mận trăng: 1 mận trăng + 1 bí ngô."
	}
	return [5]string{fmt.Sprintf("Hạt lúa mì: %d xu. Hôm nay bán lúa mì: %d xu/phần.", farm.Rule(farm.CropWheat).Price, wheat), fmt.Sprintf("Bật lô (Shift/X hoặc Y): mua tối đa %d hạt, bán %d phần.", buy, sell), fmt.Sprintf("Có thể giữ %d phần để mở đất, nấu hoặc cho ăn; dư %d.", keep, max(0, g.Inv[farm.Wheat]-keep)), forecast, craft}
}
func Saves(c Context) [5]string {
	if c.Demo {
		return [5]string{"Chơi thử: không đọc hoặc ghi tiến trình.", "F5 và F9 không lưu hoặc tải tiến trình trong bản chơi thử.", "F12 chỉ hiện thông tin, không đọc tệp tiến trình.", "F4 đổi tùy chọn tạm thời, không ghi tệp.", "Muốn lưu tiến trình Go, khởi động bằng --play."}
	}
	saving, load := "F5 không khả dụng trong lượt này.", "F9 không khả dụng trong lượt này."
	if c.CanSave {
		saving = "F5 lưu vào hồ sơ Go đang chơi."
	}
	if c.CanReload {
		load = "F9 tải lại bản Go đã lưu; có thể mất việc chưa lưu."
	}
	health := "F12 mở tình trạng hồ sơ Go."
	if c.CanRecover {
		health += " Xem bản dự phòng và xác nhận trước khi khôi phục."
	}
	options := "F4 mở tùy chọn."
	if c.CanSaveOptions {
		options += " Lưu tùy chọn không lưu tiến trình."
	} else {
		options += " Tùy chọn chỉ tạm thời trong lượt này."
	}
	return [5]string{"Hồ sơ Go riêng, không sửa bản lưu Odin.", saving, load, health, options}
}
func Content(ch Chapter, g *farm.State, c Context) (out []string) {
	if g == nil {
		return nil
	}
	switch ch {
	case FirstDay:
		v := First(g, c)
		return v[:]
	case TownWorkshop:
		v := Market(g)
		return v[:]
	case SaveProfile:
		v := Saves(c)
		return v[:]
	}
	return nil
}

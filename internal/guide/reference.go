package guide

import "strings"

// Row text is scoped to an actual input action in the Go port. A dash denotes
// no direct binding, not an emulated or future controller command.
type Row struct{ En, VI, Keys, Pad, Scope, ScopeVI string }
type Category int

const (
	Explore Category = iota
	Farming
	Town
	SavesOptions
	CategoryCount
)

var ControlNames = [...][2]string{{"Explore", "Khám phá"}, {"Farm", "Nông trại"}, {"Town", "Phố chợ"}, {"Save & options", "Lưu và tùy chọn"}}
var sections = [CategoryCount][]Row{
	Explore: {
		{"Walk / run", "Đi / chạy", "WASD / arrows; Shift", "Stick / D-pad; hold L3", "Alt slows keyboard movement.", "Alt đi chậm bằng bàn phím."},
		{"Overview", "Toàn cảnh", "Z", "—", "Toggles camera scale without moving.", "Đổi tầm nhìn, không di chuyển nhân vật."},
		{"Atlas and pin", "Bản đồ và ghim", "M; arrows + Enter", "X; D-pad + A", "Select and pin a place from the atlas.", "Chọn và ghim một nơi trên bản đồ."},
		{"Walking line", "Đường chỉ dẫn", "N", "LB+X", "Requires an active pin; never auto-walks.", "Cần có ghim; không tự di chuyển."},
		{"Town stroll", "Dạo phố", "G in Atlas", "R3 in Atlas", "Three stops; restores your previous pin.", "Ba điểm đến; xong thì trả lại ghim cũ."},
		{"Town corners", "Góc phố", "D in Atlas", "RT+L3 in Atlas", "Walk into a corner before pinning it.", "Hãy tự đi tới để khám phá trước khi ghim."},
		{"Practice", "Chơi thực hành", "P (Demo)", "RB+A (Demo)", "Separate lesson, no progress writes.", "Bài tập riêng, không ghi tiến trình."},
		{"Vietnamese Guide", "Hướng dẫn tiếng Việt", "V / Guide button", "Start → Guide", "Tab/RB toggles large type in the Guide.", "Trong hướng dẫn, Tab/RB đổi cỡ chữ."},
		{"Controls reference", "Bảng điều khiển", "F / Guide button", "RB+B", "Read-only, in both languages.", "Chỉ tra cứu, hỗ trợ hai ngôn ngữ."},
	},
	Farming: {
		{"Use a nearby target", "Tương tác gần", "E / left click", "A", "Target still must be in reach.", "Phải đứng trong tầm tương tác."},
		{"Tend in batches", "Chăm theo lô", "Shift+E / Shift+click", "RT+A", "Nearby plots or animals in one pen.", "Ô đất gần nhau hoặc một chuồng."},
		{"Select hotbar slot", "Chọn ô thanh dụng cụ", "1–9 / wheel", "LB/RB", "Inventory equips items outside the bar.", "Trong túi có thể chọn món ngoài thanh."},
		{"Inventory", "Túi đồ", "I", "Y", "Enter/A equips; Shift+2–9 binds.", "Enter/A chọn; Shift+2–9 gán ô."},
		{"Farmhouse chest", "Rương cạnh nhà", "B", "LB+B", "Stand near the farmhouse chest.", "Đứng gần rương cạnh nhà."},
		{"Animal care", "Chăm vật nuôi", "Y at pen", "RB+Y at pen", "View stock before feeding or collecting.", "Xem tình trạng trước khi cho ăn hay lấy đồ."},
		{"Farm chores", "Việc đồng áng", "H / Atlas button", "Atlas → RT", "Tab/RB filters; mark jobs without acting.", "Tab/RB lọc; đặt dấu nhưng không thao tác."},
		{"Visit ready chore", "Đến việc đã sẵn", "Shift+Home in Chores", "LB+Y in Chores", "Temporary mark; no harvest or movement.", "Chỉ đặt dấu tạm; không thu hay di chuyển."},
		{"Planting calendar", "Lịch mùa vụ", "C", "View or LT+D-pad Up", "Checks sowing and harvest dates.", "Tra ngày gieo trồng và thu hoạch."},
		{"Recipe pantry", "Sổ nguyên liệu", "J", "LT+D-pad Down", "Read-only ingredients and sources.", "Tra nguyên liệu, không lấy hoặc sử dụng đồ."},
		{"Compost", "Ủ phân", "K near workshop", "—", "Review first; confirm separately to make.", "Xem trước, rồi xác nhận riêng để ủ."},
	},
	Town: {
		{"Open stall / talk", "Mở quầy / trò chuyện", "E / left click", "A", "Use the counter or neighbor in reach.", "Đứng gần mục tiêu để tương tác."},
		{"Choose a trade", "Chọn giao dịch", "Up/Down; Enter", "D-pad Up/Down; A", "Confirm a valid row or click its Buy/Sell.", "Xác nhận món hoặc nhấp mua/bán."},
		{"Batch in shop", "Giao dịch theo lô", "Shift or X", "Y", "Toggle up to 5 where this shop permits.", "Bật lô tối đa 5 ở quầy có hỗ trợ."},
		{"Quotes / land plan", "Báo giá / kế hoạch đất", "Tab at Market/Tools", "RB at Market/Tools", "Preview only; doesn't spend coins.", "Chỉ xem; không trừ xu."},
		{"Town errands", "Lộ trình đi chợ", "T in Atlas", "LT in Atlas", "Manual done/undo; no automatic purchase.", "Tự đánh dấu đã ghé; không tự mua."},
		{"Festival board", "Bảng lễ hội", "U; E at bulletin", "LB+RB; A at bulletin", "Reading works even outside the fair.", "Đọc được cả khi hội chưa mở."},
		{"Town bench", "Ghế phố chợ", "E at bench; Enter", "A at bench; A", "Explicit daylight wait; won't skip a day.", "Nghỉ ban ngày, không qua ngày."},
		{"Harvest Market Courier", "Đơn chợ thu hoạch", "P at Market", "R3 at Market", "Review, then confirm at the Market.", "Xem rồi xác nhận ngay tại quầy Chợ."},
		{"Paired recipes", "Ghép hai công thức", "P at Workshop", "R3 at Workshop", "Review shared ingredients before making.", "Kiểm tra nguyên liệu dùng chung trước khi làm."},
		{"Favor / stories", "Nhờ giúp / chuyện phố", "P / H when talking", "RB / LB when talking", "Track one active favor or read stories.", "Theo dõi một việc đang nhận hoặc đọc chuyện."},
	},
	SavesOptions: {
		{"Preferences", "Tùy chọn", "F4", "Pause → Preferences", "Save choices separately from progress.", "Lưu tùy chọn riêng với tiến trình."},
		{"Save Go progress", "Lưu tiến trình Go", "F5", "Pause → Save", "Unavailable in Demo.", "Không ghi trong chế độ chơi thử."},
		{"Reload Go progress", "Tải lại tiến trình Go", "F9", "—", "Cannot recover work you did not save.", "Không khôi phục phần việc chưa lưu."},
		{"Save health / recovery", "Tình trạng / khôi phục", "F12", "Pause → Save health", "Review backup, then confirm recovery.", "Kiểm tra dự phòng rồi mới xác nhận."},
		{"Change display language", "Đổi ngôn ngữ", "F2 in world", "—", "Studio F2 instead captures a photo.", "Trong phòng chụp, F2 dùng để chụp ảnh."},
		{"Photo Studio", "Phòng chụp ảnh", "O; F2 in Studio", "Pause → Studio; A", "Demo preview cannot write a photo.", "Chơi thử chỉ xem trước, không ghi ảnh."},
		{"Reduced motion", "Giảm chuyển động", "F7", "Pause → Reduced motion", "Toggles the current session choice.", "Bật/tắt trong lượt chơi hiện tại."},
		{"Separate Go folder", "Thư mục Go riêng", "--play", "—", "Double-click opens no-save Demo.", "Nhấp đúp mở chế độ chơi thử không lưu."},
	},
}

func Rows(c Category) []Row {
	if c < 0 || c >= CategoryCount {
		return nil
	}
	return append([]Row(nil), sections[c]...)
}

var viBindings = strings.NewReplacer(
	"at Market/Tools", "ở Chợ/Dụng cụ",
	"at Market", "ở Chợ",
	"at Workshop", "ở Xưởng",
	"at bulletin", "ở bảng hội",
	"at bench", "ở ghế",
	"at pen", "ở chuồng",
	"in Atlas", "trong Bản đồ",
	"in Chores", "trong Việc đồng áng",
	"when talking", "khi trò chuyện",
	"in world", "khi đang chơi",
	"in Studio", "trong phòng chụp",
	"Pause → Preferences", "Tạm dừng → Tùy chọn",
	"Pause → Save health", "Tạm dừng → Tình trạng lưu",
	"Pause → Save", "Tạm dừng → Lưu",
	"Pause → Studio", "Tạm dừng → Phòng chụp",
	"Pause → Reduced motion", "Tạm dừng → Giảm chuyển động",
	"Start → Guide", "Start → Hướng dẫn",
	"Guide button", "nút Hướng dẫn",
	"left click", "nhấp trái",
	"hold L3", "giữ L3",
	"arrows", "mũi tên",
	"Up/Down", "lên/xuống",
	" or ", " hoặc ",
	"wheel", "cuộn",
)

func Bindings(r Row, vi bool) (keys, pad string) {
	if !vi {
		return r.Keys, r.Pad
	}
	return viBindings.Replace(r.Keys), viBindings.Replace(r.Pad)
}

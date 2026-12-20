package desktop

// Translate model receipts at presentation only. Rules never branch on display copy.
func (g *Game) localized(s string) string {
	if g.vi {
		if v, ok := messagesVI[s]; ok {
			return v
		}
	}
	return s
}

var messagesVI = map[string]string{
	"No room in the enclosure": "Chuồng đã đầy", "Farm animal cap reached (20)": "Nông trại đã đủ 20 vật nuôi",
	"Missing materials": "Thiếu nguyên liệu", "Workshop only": "Chỉ làm được tại xưởng", "You do not have that amount to sell": "Túi không đủ số lượng này",
	"Bought today's one Market supply item.": "Đã mua phần tiếp tế hôm nay.", "Your new animal is waiting at the farm.": "Vật nuôi mới đã về nông trại.",
	"Faye bought today's prepared special.": "Faye đã mua món đặc sản hôm nay.", "Farm upgraded! New land and stock are unlocked.": "Đã nâng cấp nông trại, mở thêm đất và vật phẩm.", "Your batch is ready.": "Đã làm xong mẻ hàng.",
	"Creekside Extension": "Mở rộng bờ suối", "Pasture Deed": "Khế ước đồng cỏ", "Hillside Deed": "Khế ước sườn đồi", "Hollow Homestead": "Nông trang Hollow",

	"Field capacity reached. Harvest or upgrade.":          "Ruộng đã đủ ô. Hãy thu hoạch hoặc nâng cấp.",
	"Select a seed to plant here.":                         "Chọn hạt giống để gieo tại đây.",
	"Upgrade the farm before planting this seed.":          "Cần nâng cấp nông trại để gieo loại hạt này.",
	"That seed is out of season. Wheat grows all year.":    "Hạt này trái mùa. Lúa mì trồng được quanh năm.",
	"Planted a community wheat seed. You can start again.": "Đã gieo hạt lúa mì cứu hộ.",
	"This seed is in the farmhouse chest.":                 "Hạt giống này đang ở rương nhà nông.",
	"No seeds of this type in your bag.":                   "Trong túi không có hạt giống loại này.",
	"Companion planting: crop starts at 10%.":              "Trồng xen: cây bắt đầu ở mức 10%.",
	"Seed planted.":                                                     "Đã gieo hạt.",
	"Bag full. The harvest will wait.":                                  "Túi đầy. Cây chín vẫn có thể thu sau.",
	"Picked a berry. The bush will regrow.":                             "Đã hái quả mọng. Bụi sẽ ra quả lại.",
	"Harvested wheat and saved one seed.":                               "Đã thu lúa mì và giữ lại một hạt giống.",
	"Harvest collected. Sell it, feed an animal, or cook with it.":      "Đã thu hoạch. Có thể bán, cho vật nuôi ăn hoặc chế biến.",
	"This crop is already fertilized.":                                  "Cây này đã được bón phân.",
	"Collect fertilizer from your animals.":                             "Hãy lấy phân bón từ chuồng vật nuôi.",
	"Fertilized, but there is not enough daylight left to ripen.":       "Đã bón phân nhưng không đủ giờ sáng để cây chín.",
	"Fertilized. This crop will grow faster.":                           "Đã bón phân. Cây sẽ lớn nhanh hơn.",
	"Last day: this crop has no more daylight to grow.":                 "Ngày cuối: cây không còn thời gian để lớn.",
	"This crop will start growing again at dawn.":                       "Cây sẽ tiếp tục lớn khi trời sáng.",
	"Still growing. Fertilizer can help.":                               "Cây đang lớn. Bón phân giúp cây lớn nhanh.",
	"Not enough seeds or fertilizer for the batch. Use E for one plot.": "Không đủ hạt hoặc phân cho cả lô. Dùng E cho một ô.",
	"Nearby plots planted.":                                             "Đã gieo các ô gần đây.",
	"Nearby crops fertilized.":                                          "Đã bón phân cho các cây gần đây.",
	"Not enough bag space for the batch. Use E for one plot.":           "Túi không đủ chỗ cho cả lô. Dùng E cho một ô.",
	"Harvested. Fertilized berry bushes will regrow.":                   "Đã thu hoạch. Bụi quả đã bón phân sẽ ra quả lại.",
	"Nearby crops harvested.":                                           "Đã thu hoạch các ô gần đây.",
	"Move closer to an object.":                                         "Hãy đến gần đối tượng cần tương tác.",
	"Visit Shop Town":                                                   "Đã tới phố chợ.",
	"Return to the farm":                                                "Đã trở về nông trại.",
	"Upgrade your farm first":                                           "Cần nâng cấp nông trại trước",
	"Out of season":                                                     "Trái mùa", "Bag is full": "Túi đã đầy",
	"Not enough coins": "Không đủ xu", "Need two wheat in bag": "Cần hai lúa mì trong túi",
	"Your coin pouch is full": "Túi tiền đã đầy", "Move closer to the counter.": "Hãy đến gần quầy.",
	"The offer changed. Review it again.":                  "Giao dịch đã thay đổi. Hãy xem lại.",
	"Seeds added to your bag.":                             "Đã thêm hạt giống vào túi.",
	"Seasonal seed basket added to your bag.":              "Đã lấy giỏ hạt giống theo mùa.",
	"Exchanged two wheat for one wheat seed.":              "Đã đổi hai lúa mì lấy một hạt giống.",
	"Goods sold at today's market rate.":                   "Đã bán theo giá chợ hôm nay.",
	"Empty enclosure. Visit the town animal shop.":         "Chuồng trống. Có thể mua vật nuôi tại phố chợ.",
	"Collected one product and one fertilizer.":            "Đã thu một sản phẩm và một phân bón.",
	"Collected all the ready produce and fertilizer here.": "Đã thu toàn bộ sản phẩm và phân bón sẵn sàng.",
	"No suitable feed. Wheat feeds every animal.":          "Không có thức ăn phù hợp. Vật nuôi nào cũng ăn lúa mì.",
	"No bag space. The product will wait.":                 "Túi đầy. Có thể lấy sản phẩm sau.",
	"Make room for the product and fertilizer.":            "Túi cần có chỗ cho cả sản phẩm và phân bón.",
	"Animals are fed. No products are ready yet.":          "Vật nuôi đã được cho ăn, chưa có sản phẩm.",
	"Fed one animal. Check again after some daylight.":     "Đã cho một vật nuôi ăn. Hãy kiểm tra lại sau.",
}

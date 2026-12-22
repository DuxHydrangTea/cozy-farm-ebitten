package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverToolFeedbackUsesActualFailureReason(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tool  r.Tool
		setup func(*riverGame, r.Cell)
		want  string
	}{
		{"out of reach", r.Pour, func(g *riverGame, _ r.Cell) { g.aim = r.At(-10, -10) }, "Đến gần"},
		{"full soil", r.Pour, func(g *riverGame, p r.Cell) { g.s.Can = 0; g.s.Fields[p.ID()] = r.Plot{Moist: 100} }, "đã đủ ẩm"},
		{"empty can", r.Pour, func(g *riverGame, _ r.Cell) { g.s.Can = 0 }, "Bình cạn"},
		{"no soil", r.Pour, func(g *riverGame, p r.Cell) { delete(g.s.Fields, p.ID()) }, "luống đã cuốc"},
		{"hoe on road", r.Hoe, func(g *riverGame, _ r.Cell) { g.aim = r.At(56, 94) }, "nền cỏ"},
		{"already tilled", r.Hoe, func(*riverGame, r.Cell) {}, "Luống đã cuốc"},
		{"sow before till", r.Sow, func(g *riverGame, p r.Cell) { delete(g.s.Fields, p.ID()) }, "Cuốc (1)"},
		{"missing seeds", r.Sow, func(g *riverGame, _ r.Cell) { delete(g.s.Economy.Bag, r.SeedItem(g.s.SelectedCrop)) }, "Hết hạt"},
		{"unripe harvest", r.Reap, func(g *riverGame, p r.Cell) {
			g.s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .4}
		}, "Cây chưa chín"},
		{"next orchard crop", r.Reap, func(g *riverGame, p r.Cell) {
			g.s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropApple, Growth: .8}
		}, "Lứa quả chưa chín"},
		{"full harvest bag", r.Reap, func(g *riverGame, p r.Cell) {
			g.s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1}
			g.s.Economy.Bag = map[r.FarmItem]int{r.EggItem: r.StackLimit * r.BagSlots}
		}, "Túi đầy"},
		{"protect ordinary crops", r.Clear, func(g *riverGame, p r.Cell) {
			g.s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: .4}
		}, "không dọn được"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := farmCheckGame()
			p := r.At(59, 94)
			g.tool, g.aim, g.dir = tc.tool, p, r.At(0, 1)
			tc.setup(g, p)
			before, err := json.Marshal(g.s)
			if err != nil {
				t.Fatal(err)
			}
			g.applyTool(0)
			after, err := json.Marshal(g.s)
			if err != nil || string(before) != string(after) {
				t.Fatal("reject changed farm", err)
			}
			if g.notice == 0 || !strings.Contains(g.msg, tc.want) {
				t.Fatalf("got %q, expected %q", g.msg, tc.want)
			}
		})
	}
}

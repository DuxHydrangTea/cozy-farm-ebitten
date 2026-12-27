package desktop

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func warehouseBuildUIBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func warehouseBuildReadOnly(t *testing.T, s *r.State, action func()) {
	t.Helper()
	before := warehouseBuildUIBytes(t, s)
	action()
	if !bytes.Equal(before, warehouseBuildUIBytes(t, s)) {
		t.Fatal("read-only build hint changed durable state")
	}
}

func warehouseBuildContains(t *testing.T, got string, terms ...string) {
	t.Helper()
	for _, term := range terms {
		if !strings.Contains(got, term) {
			t.Fatalf("summary %q does not contain %q", got, term)
		}
	}
}

func warehouseBuildSpot(t *testing.T, s *r.State, moving int) r.Object {
	t.Helper()
	for row := 70; row < 115; row++ {
		for col := 70; col < 160; col++ {
			o := r.Object{Kind: r.Shed, Foot: r.At(row, col)}
			if moving >= 0 && o.Foot == s.Objects[moving].Foot {
				continue
			}
			if s.Place(o, moving, false) == "" {
				return o
			}
		}
	}
	t.Fatal("no legal warehouse spot")
	return r.Object{}
}

func TestWarehouseBuildPreviewUI(t *testing.T) {
	s := r.New()
	s.Coins = 500
	g := &riverGame{s: s, build: true, kind: r.Shed, moving: -1}
	if line := warehouseBuildPriceLine(r.Shed); line != "Mua 72 xu · Tạo 36 gỗ" || warehouseBuildPriceLine(r.Barn) != "" {
		t.Fatal("incorrect model price override", line)
	}
	g.preview = r.Object{Kind: r.Shed, Foot: r.At(57, 85)}
	g.aim = g.preview.Foot
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseBuildPreviewSummary(), "Chưa có mẫu kho")
		if s.Warehouse != nil || s.Version != 1 || warehouseMapMarkerText(s, 1) != "Kho Cấp 1 · 36 ô" {
			t.Fatal("legacy build/map preview migrated state")
		}
	})
	s.Acquire(r.Shed, false)
	s.Acquire(r.Shed, false)
	if s.Stock[r.Shed] != 2 || s.Coins != 356 || s.WarehouseCapacity() != 36 {
		t.Fatal("fixture acquire")
	}
	g.preview = warehouseBuildSpot(t, s, -1)
	g.aim = g.preview.Foot
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseBuildPreviewSummary(), "Đặt 1 mẫu", "2 còn lại", "36 -> 72 ô (+36)", "Không trả giá lần nữa")
		g.problem = "Chặn lối vào"
		if got := g.warehouseBuildPreviewSummary(); got != "Chặn lối vào" {
			t.Fatal(got)
		}
		g.problem = ""
		g.mapOpen = true
		if g.warehouseBuildPreviewSummary() != "" {
			t.Fatal("modal overlap")
		}
		g.mapOpen = false
	})
	if why := s.Place(g.preview, -1, true); why != "" {
		t.Fatal(why)
	}
	i := s.Index(g.preview.Foot)
	if s.Stock[r.Shed] != 1 || s.Coins != 356 || s.WarehouseCapacity() != 72 {
		t.Fatal("double debit/capacity fixture")
	}
	warehouseBuildReadOnly(t, s, func() {
		if got := g.warehouseBuildPreviewSummary(); strings.Contains(got, "+36") {
			t.Fatal("committed frame still offers increase", got)
		}
	})
	s.Objects[i].Stored = 6
	g.preview = warehouseBuildSpot(t, s, i)
	g.aim, g.moving = g.preview.Foot, i
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseBuildPreviewSummary(), "Di dời Kho Cấp 1", "6 gỗ giữ nguyên", "0/72 ô không đổi", "Mã 1")
		if warehouseMapMarkerText(s, i) != "Kho Cấp 1 · 36 ô" || warehouseMapMarkerText(s, 0) != "" {
			t.Fatal("map label")
		}
		g.problem = "Trùng vật thể"
		if g.warehouseBuildPreviewSummary() != g.problem {
			t.Fatal("invalid move should show reason")
		}
		g.problem = ""
	})
	if why := s.Place(g.preview, i, true); why != "" {
		t.Fatal(why)
	}
	if s.WarehouseView(i).StoredWood != 6 || s.WarehouseView(i).ID != 1 || s.WarehouseCapacity() != 72 {
		t.Fatal("move changed payload or capacity")
	}
}

func warehouseBuildUpgrade(t *testing.T, s *r.State, i int) {
	t.Helper()
	s.Player = s.Objects[i].Door().Center()
	q, err := s.BeginWarehouseAction(i, r.WarehouseUpgrade, r.FarmItem(-1), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitWarehouseAction(q); err != nil {
		t.Fatal(err)
	}
}

func TestWarehouseBuildReturnReasonsUI(t *testing.T) {
	s := r.New()
	s.Coins, s.Wood = 5000, 500
	s.Economy.Bag[r.StoneItem] = 100
	s.Acquire(r.Shed, false)
	o := warehouseBuildSpot(t, s, -1)
	if why := s.Place(o, -1, true); why != "" {
		t.Fatal(why)
	}
	i := s.Index(o.Foot)
	g := &riverGame{s: s, build: true, kind: r.Fence, moving: -1, aim: o.Foot, armedHUD: rhRemove}
	warehouseBuildUpgrade(t, s, 1)
	s.Warehouse.Goods = map[r.FarmItem]int{r.MilkItem: 61 * r.StackLimit}
	s.Objects[i].Stored = 6
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseReturnReason(i), "90 -> 54 ô", "Cần dọn 7 ô", "Rút hết 6 gỗ")
		warehouseBuildContains(t, g.warehouseBuildPreviewSummary(), "Cần dọn 7 ô", "Rút hết 6 gỗ")
		warehouseBuildContains(t, g.warehouseReturnReason(1), "Kho khởi đầu", "Chỉ di dời")
		if _, st := s.PreviewBuildingReturn(o.Foot); st != r.BuildingReturnHasPayload {
			t.Fatal(st)
		}
	})
	s.Objects[i].Stored = 0
	warehouseBuildContains(t, g.warehouseReturnReason(i), "Cần dọn 7 ô")
	s.Warehouse.Goods[r.MilkItem] = 54 * r.StackLimit
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseReturnReason(i), "90 -> 54 ô", "Xem trước trả 1 mẫu", "Không hoàn xu")
		q, st := s.PreviewBuildingReturn(o.Foot)
		if st != r.BuildingReturnReady {
			t.Fatal(st)
		}
		g.buildingReturn = riverBuildingReturn{quote: q, aim: o.Foot, start: 1, until: 100}
		g.frame = 2
		warehouseBuildContains(t, g.warehouseBuildPreviewSummary(), "Bấm R hoặc Thu hồi lại đúng ô")
		g.aim = s.Objects[1].Foot
		if g.warehouseBuildPreviewSummary() != "" {
			t.Fatal("pending ticket relabeled another warehouse")
		}
		g.aim = o.Foot
		g.buildingReturn = riverBuildingReturn{}
	})
	s.Stock[r.Shed] = int(^uint(0) >> 1)
	warehouseBuildContains(t, g.warehouseReturnReason(i), "Kho xây dựng đã đầy")
	s.Stock[r.Shed] = 0
	warehouseBuildUpgrade(t, s, i)
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseReturnReason(i), "Kho Cấp 2", "Chỉ di dời")
		if warehouseMapMarkerText(s, i) != "Kho Cấp 2 · 54 ô" {
			t.Fatal("wrong tier marker")
		}
	})
	warehouseBuildUpgrade(t, s, i)
	warehouseBuildReadOnly(t, s, func() {
		warehouseBuildContains(t, g.warehouseReturnReason(i), "Kho Cấp 3", "Chỉ di dời")
		if warehouseMapMarkerText(s, i) != "Kho Cấp 3 · 72 ô" {
			t.Fatal("wrong tier marker")
		}
	})
}

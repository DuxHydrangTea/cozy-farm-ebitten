package guide

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/bag"
	"cozyfarm.local/golang/internal/farm"
)

func TestGuideFirstDayBoundSeedAndTerminalReality(t *testing.T) {
	g := farm.New()
	before := g
	lines := First(&g, Context{})
	if !strings.Contains(lines[1], "Nhấn 2") || g != before {
		t.Fatal(lines)
	}
	bag.Assign(&g, 1, farm.BerrySeed)
	bag.Assign(&g, 6, farm.WheatSeed)
	bag.SelectSlot(&g, 0)
	before = g
	if text := First(&g, Context{})[1]; !strings.Contains(text, "Nhấn 7") || strings.Contains(text, "Nhấn 2") {
		t.Fatal(text)
	}
	if text := First(&g, Context{Pad: true})[1]; !strings.Contains(text, "LB/RB") || !strings.Contains(text, "ô 7") {
		t.Fatal(text)
	}
	bag.Assign(&g, 6, farm.Wheat)
	if text := First(&g, Context{Pad: true})[1]; !strings.Contains(text, "Y mở túi") {
		t.Fatal(text)
	}
	g.Inv[farm.WheatSeed] = 0
	g.Stash[farm.WheatSeed] = 3
	if text := First(&g, Context{})[1]; !strings.Contains(text, "3 hạt lúa mì") {
		t.Fatal(text)
	}
	g.Day = farm.LastDay
	g.Clock = 416
	g.Inv[farm.WheatSeed] = 3
	g.Inv[farm.Fertilizer] = 1
	if r := First(&g, Context{}); !strings.Contains(r[2], "bón ngay") {
		t.Fatal(r)
	}
	g.Clock = 480
	g.Stash[farm.WheatSeed] = 0
	r := First(&g, Context{Demo: true})
	if !strings.Contains(r[0], "không lưu") || !strings.Contains(r[3], "không có sáng mai") || strings.Contains(r[5], "F5") {
		t.Fatal(r)
	}
}
func TestGuideUsesRealBagAndShopBatchQuote(t *testing.T) {
	g := farm.New()
	g.Day = 4
	g.Coins = 11
	g.Inv[farm.Wheat] = 6
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	before := g
	market := Market(&g)
	if !strings.Contains(market[1], "mua tối đa 2") || !strings.Contains(market[1], "bán 5") || g != before {
		t.Fatal(market)
	}
	g.Inv[farm.Wheat] = farm.InventoryLimit
	if l := First(&g, Context{}); !strings.Contains(l[3], "Túi chật") {
		t.Fatal(l)
	}
	g.Day = farm.LastDay
	if strings.Contains(Market(&g)[3], "Dự báo") {
		t.Fatal("fake tomorrow price")
	}
}
func TestGuideSaveTruthByMode(t *testing.T) {
	d := Saves(Context{Demo: true, CanSave: true, CanReload: true, CanRecover: true, CanSaveOptions: true})
	if !strings.Contains(d[0], "không đọc hoặc ghi") || !strings.Contains(d[3], "không ghi tệp") {
		t.Fatal(d)
	}
	n := Saves(Context{CanSave: true, CanReload: true, CanRecover: true, CanSaveOptions: true})
	if !strings.Contains(n[1], "F5") || !strings.Contains(n[2], "chưa lưu") || !strings.Contains(n[3], "xác nhận") || !strings.Contains(n[4], "không lưu tiến trình") {
		t.Fatal(n)
	}
	if r := Saves(Context{}); !strings.Contains(r[1], "không khả dụng") || !strings.Contains(r[4], "tạm thời") {
		t.Fatal(r)
	}
}
func TestWrappingKeepsAccentsAndPages(t *testing.T) {
	measure := func(s string) float64 { return float64(utf8.RuneCountInString(s)) }
	c := Wrap([]string{"Lúa mì\n\nTúi", "", "Giữ"}, 3, measure)
	if got := strings.Join(c.Rows, "|"); got != "Lúa|mì||Túi|Giữ" || c.Clipped {
		t.Fatal(c)
	}
	if s := Wrap([]string{"a\u0301b"}, 2, measure); len(s.Rows) != 2 || s.Rows[0] != "a\u0301" || s.Clipped {
		t.Fatal(s)
	}
	if r := Wrap([]string{"w"}, math.Inf(1), measure); !r.Clipped {
		t.Fatal(r)
	}
	for n := 0; n <= 50; n++ {
		cursor := 0
		for k := 0; k < Pages(n, 6); k++ {
			a, b, p := Span(n, 6, k)
			if a != cursor || b-a > 6 || p != Pages(n, 6) {
				t.Fatal(n, k, a, b, p)
			}
			cursor = b
		}
		if cursor != n {
			t.Fatal(n, cursor)
		}
	}
	if a, b, p := Span(7, 6, math.MaxInt); a != 6 || b != 7 || p != 2 {
		t.Fatal(a, b, p)
	}
	if Delta(false, false, 1, false) != 0 || Delta(false, true, -1, true) != 1 || Delta(true, true, 1, true) != 0 {
		t.Fatal("layered scroll priority")
	}
}
func TestAllReferenceCategoriesAndNamedRoutes(t *testing.T) {
	for c := Explore; c < CategoryCount; c++ {
		r := Rows(c)
		if len(r) < 7 {
			t.Fatal(c, len(r))
		}
		for _, a := range r {
			for _, s := range []string{a.En, a.VI, a.Keys, a.Pad, a.Scope, a.ScopeVI} {
				if s == "" || !utf8.ValidString(s) {
					t.Fatal(c, a)
				}
			}
		}
	}
	require := func(c Category, name, key, pad string) {
		t.Helper()
		for _, r := range Rows(c) {
			if r.En == name && strings.Contains(r.Keys, key) && strings.Contains(r.Pad, pad) {
				return
			}
		}
		t.Fatal(name, key, pad)
	}
	require(Explore, "Walking line", "N", "LB+X")
	require(Explore, "Town corners", "D in Atlas", "RT+L3")
	require(Farming, "Visit ready chore", "Shift+Home", "LB+Y")
	require(Town, "Town errands", "T in Atlas", "LT")
	require(Town, "Festival board", "U", "LB+RB")
	require(SavesOptions, "Save health / recovery", "F12", "Save health")
	for _, r := range Rows(SavesOptions) {
		if strings.Contains(r.Keys, "F6") || strings.Contains(r.Keys, "F8") || strings.Contains(r.Keys, "F10") {
			t.Fatal("Odin-only controls must not be named in Go", r)
		}
	}
}

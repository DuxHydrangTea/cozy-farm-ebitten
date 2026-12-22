package desktop

import (
	"bytes"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
	"testing"
)

func riverMetricsTestFont(tb testing.TB) *text.GoTextFaceSource {
	tb.Helper()
	src, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		tb.Fatal(err)
	}
	return src
}
func TestRiverTextMetricsMatchWithoutRetainingExcessLabels(t *testing.T) {
	font := riverMetricsTestFont(t)
	plain := &Game{font: font}
	memo := &Game{font: font, riverMetrics: &riverTextMetrics{}}
	for _, s := range []string{"", "Nông vụ · Sẵn sàng thu hoạch", "Gieo lúa mì  ×12", "Vật liệu\nxem trước", "Ngày 02 • 06:00"} {
		for _, size := range []float64{14, 17.5, 40} {
			if want, got := plain.measure(s, size), memo.measure(s, size); want != got || memo.measure(s, size) != want {
				t.Fatalf("width differs: %q %.1f got %g want %g", s, size, got, want)
			}
		}
	}
	f := memo.labelFace(18)
	if memo.labelFace(18) != f || memo.labelFace(17) == f {
		t.Fatal("exact-size face memoization failed")
	}
	for i := 0; i < 2*maxRiverTextWidths; i++ {
		s := fmt.Sprintf("Ngày %d", i)
		if want, got := plain.measure(s, 18), memo.measure(s, 18); want != got {
			t.Fatal("eviction changed width")
		}
	}
	for i := 0; i < 2*maxRiverTextFaces; i++ {
		memo.labelFace(float64(i + 1))
	}
	if len(memo.riverMetrics.widths) > maxRiverTextWidths || len(memo.riverMetrics.faces) > maxRiverTextFaces {
		t.Fatal("measured text grew past its bounds")
	}
	before := memo.labelFace(18)
	memo.font = riverMetricsTestFont(t)
	after := memo.labelFace(18)
	if after == before || after.Source != memo.font || len(memo.riverMetrics.widths) != 0 {
		t.Fatal("font identity did not invalidate exact memoized sizes")
	}
}
func BenchmarkRiverHUDWidths(b *testing.B) {
	font := riverMetricsTestFont(b)
	for _, memo := range []bool{false, true} {
		name := "uncached"
		g := &Game{font: font}
		if memo {
			name = "cached"
			g.riverMetrics = &riverTextMetrics{}
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				g.measure("Nông vụ · Sẵn sàng thu hoạch", 17)
				g.measure("Gieo lúa mì ×12", 15)
				g.measure("Ngày 02 • 06:00", 22)
				g.measure("Vật liệu · Xem trước", 18)
			}
		})
	}
}

package landground

import "testing"

func TestRoadMarkSpacing(t *testing.T) {
	n := 0
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			if !roadMark(x, y) {
				continue
			}
			n++
			if roadMark(x+1, y) || roadMark(x, y+1) {
				t.Fatalf("touching marks at %d,%d", x, y)
			}
		}
	}
	if n < rows*cols/12 || n > rows*cols/5 {
		t.Fatalf("mark density %d", n)
	}
}

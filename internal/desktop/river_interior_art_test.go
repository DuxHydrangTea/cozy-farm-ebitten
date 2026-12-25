package desktop

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestInteriorAlphaBoundsStrict(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	m.Set(7, 9, color.NRGBA{R: 200, G: 100, A: 255})
	if b, ok := interiorAlphaBounds(m, image.Rect(4, 5, 12, 12)); !ok || b != image.Rect(3, 4, 4, 5) {
		t.Fatal(b, ok)
	}
	if _, ok := interiorAlphaBounds(m, image.Rect(0, 0, 6, 6)); ok {
		t.Fatal("empty alpha crop accepted")
	}
	if _, ok := interiorAlphaBounds(m, image.Rect(-1, 0, 16, 16)); ok {
		t.Fatal("out-of-bounds crop accepted")
	}
}

// Source-only native audit: actual local pack, no GPU and no PNG copied to
// Git. Dot-On can run with COZY_QA_ASSETS pointing at licensed assets.
func TestNativeInteriorAuditedFramesAndSoleGeometry(t *testing.T) {
	dir := os.Getenv("COZY_QA_ASSETS")
	if dir == "" {
		dir = filepath.Join("..", "..", "assets")
	}
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		t.Skip("licensed native interior art not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	room := r.ActiveInteriorRoom()
	if room == nil {
		t.Fatal("bundled interior absent")
	}
	images, err := prepareInteriorArt(root, room)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range room.Decor {
		im := images[d.Art]
		b, ok := interiorAlphaBounds(im, im.Bounds())
		if !ok {
			t.Fatal("blank", d.ID)
		}
		// Native audit inclusive maximum (41,40) becomes half-open (42,41).
		if d.ID == "interior.table" && b != image.Rect(8, 8, 42, 41) {
			t.Fatal("audited table alpha changed", b)
		}
		foot := image.Rect(d.Foot[0]+d.Art.Pivot[0], d.Foot[1]+d.Art.Pivot[1], d.Foot[2]+d.Art.Pivot[0], d.Foot[3]+d.Art.Pivot[1])
		t.Logf("%s source %v alpha %v pivot %v foot %v", d.ID, d.Art.Rect(), b, d.Art.Pivot, foot)
	}
}

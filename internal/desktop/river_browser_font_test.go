package desktop

import (
	"os"
	"testing"

	"golang.org/x/image/font/sfnt"
)

func TestBrowserFontCoversVietnamese(t *testing.T) {
	src, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	font, err := sfnt.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	const vietnamese = "ĂÂĐÊÔƠƯăâđêôơư ÁÀẢÃẠáàảãạ ẮẰẲẴẶắằẳẵặ ẤẦẨẪẬấầẩẫậ ÉÈẺẼẸéèẻẽẹ ẾỀỂỄỆếềểễệ ÍÌỈĨỊíìỉĩị ÓÒỎÕỌóòỏõọ ỐỒỔỖỘốồổỗộ ỚỜỞỠỢớờởỡợ ÚÙỦŨỤúùủũụ ỨỪỬỮỰứừửữự ÝỲỶỸỴýỳỷỹỵ"
	for _, ch := range vietnamese {
		glyph, err := font.GlyphIndex(nil, ch)
		if err != nil || glyph == 0 {
			t.Fatalf("font missing %U %q: %v", ch, ch, err)
		}
	}
}

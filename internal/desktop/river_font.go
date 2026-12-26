package desktop

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/sfnt"
)

// Same unmodified OFL font as the existing browser build. See
// third_party_licenses/noto-sans-OFL.txt.
//
//go:embed webfont/NotoSans.ttf
var webFont []byte

const riverVietnameseGlyphs = "ĂÂĐÊÔƠƯăâđêôơư ÁÀẢÃẠáàảãạ ẮẰẲẴẶắằẳẵặ ẤẦẨẪẬấầẩẫậ ÉÈẺẼẸéèẻẽẹ ẾỀỂỄỆếềểễệ ÍÌỈĨỊíìỉĩị ÓÒỎÕỌóòỏõọ ỐỒỔỖỘốồổỗộ ỚỜỞỠỢớờởỡợ ÚÙỦŨỤúùủũụ ỨỪỬỮỰứừửữự ÝỲỶỸỴýỳỷỹỵ ·" +
	"\u0300\u0301\u0303\u0309\u0323\u0302\u0306\u031B" + // Vietnamese combining marks (NFD)
	" !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~" // Printable Basic Latin

func riverVietnameseFace(data []byte) (*text.GoTextFaceSource, error) {
	font, err := sfnt.Parse(data)
	if err != nil {
		return nil, err
	}
	var buffer sfnt.Buffer
	for _, ch := range riverVietnameseGlyphs {
		glyph, err := font.GlyphIndex(&buffer, ch)
		if err != nil || glyph == 0 {
			return nil, fmt.Errorf("font missing Vietnamese glyph %U", ch)
		}
	}
	return text.NewGoTextFaceSource(bytes.NewReader(data))
}

func chooseRiverDesktopFace(preferred, fallback []byte) (*text.GoTextFaceSource, error) {
	if len(preferred) != 0 {
		if face, err := riverVietnameseFace(preferred); err == nil {
			return face, nil
		}
	}
	face, err := riverVietnameseFace(fallback)
	if err != nil {
		return nil, fmt.Errorf("River: invalid embedded Noto Sans font: %w", err)
	}
	return face, nil
}

func riverDesktopFace() (*text.GoTextFaceSource, error) {
	var preferred []byte
	// Retain a valid Segoe UI font on Windows. A missing, corrupt or
	// incomplete system font is not grounds for displaying broken labels.
	if runtime.GOOS == "windows" {
		if win := os.Getenv("WINDIR"); win != "" {
			preferred, _ = os.ReadFile(filepath.Join(win, "Fonts", "segoeui.ttf"))
		}
	}
	return chooseRiverDesktopFace(preferred, webFont)
}

func riverSessionFace(explicit []byte) (*text.GoTextFaceSource, error) {
	if explicit != nil {
		// Browser supplies its existing embedded font explicitly.
		return text.NewGoTextFaceSource(bytes.NewReader(explicit))
	}
	return riverDesktopFace()
}

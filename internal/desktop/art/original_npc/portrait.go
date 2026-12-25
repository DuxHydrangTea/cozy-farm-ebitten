// Package originalnpc exposes approved authored portrait V2 as app-owned
// embedded PNGs. The caller may omit portraits if a frame cannot be decoded.
package originalnpc

import (
	"embed"
	"image"
	"image/png"
	"slices"
)

//go:embed portraits/*.png
var art embed.FS

var residents = []string{"lien", "hai", "thao", "hoa", "nam", "binh", "son", "tu"}
var expressions = []string{"neutral", "smile", "thoughtful"}

func Load(id, expression string) image.Image {
	if !slices.Contains(residents, id) || !slices.Contains(expressions, expression) {
		return nil
	}
	f, err := art.Open("portraits/" + id + "_" + expression + ".png")
	if err != nil {
		return nil
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil || im.Bounds() != image.Rect(0, 0, 32, 32) {
		return nil
	}
	return im
}

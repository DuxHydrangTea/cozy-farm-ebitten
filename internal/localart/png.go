// Package localart decodes optional user-installed sprite sheets into memory.
// It only serves callers with a known filename and source-verified dimensions.
package localart

import (
	"image"
	"image/png"
	"io"
	"os"
)

func ReadPNG(root *os.Root, name string, w, h int) image.Image {
	if root == nil || w <= 0 || h <= 0 {
		return nil
	}
	f, e := root.Open(name)
	if e != nil {
		return nil
	}
	defer f.Close()
	const limit = 16 << 20
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return nil
	}
	cfg, e := png.DecodeConfig(io.LimitReader(f, limit))
	if e != nil || cfg.Width != w || cfg.Height != h {
		return nil
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return nil
	}
	im, e := png.Decode(io.LimitReader(f, limit))
	if e != nil || im.Bounds() != image.Rect(0, 0, w, h) {
		return nil
	}
	return im
}

package actors

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"slices"
)

// Full-sheet dimensions are checked before pixel decode. Copy only used native
// 64px poses into CPU stamps and drop each 3584px-high source before decoding
// the next. Never publish/copy the paid source pack or decode a PNG per frame.
type townClip struct {
	rows   [3][]*e.Image
	page   *e.Image
	idleUI []*e.Image
}
type TownCast struct {
	cur map[string]map[string]townClip
}
type stamp struct{ row, col int }
type jobs struct {
	size   [2]int
	frames map[stamp]*image.NRGBA
}

func bakeTownCast(path string, d *c.TownLifeDocument, emit func(string, string, *image.NRGBA, [3]int)) error {
	if len(d.Looks) == 0 {
		return nil
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	files := map[string]*jobs{}
	for _, look := range d.Looks {
		for _, layer := range look.Layers {
			rig := d.Rig(layer.Rig)
			j := files[layer.Asset]
			if j == nil {
				j = &jobs{rig.Size, map[stamp]*image.NRGBA{}}
				files[layer.Asset] = j
			} else if j.size != rig.Size {
				return fmt.Errorf("resident asset %s: conflicting rig sizes", layer.Asset)
			}
			for _, key := range d.UsedMotions(look.ID) {
				m, ok := rig.Motions[key]
				if !ok {
					continue
				}
				for face := 0; face < 3; face++ {
					for i := 0; i < m.Length(face); i++ {
						r, col := m.Frame(face, i)
						j.frames[stamp{r, col}] = nil
					}
				}
			}
		}
	}
	names := make([]string, 0, len(files))
	for file := range files {
		names = append(names, file)
	}
	slices.Sort(names)
	for _, name := range names {
		j := files[name]
		f, err := root.Open(name)
		if err != nil {
			return fmt.Errorf("resident asset %s: %w", name, err)
		}
		im, err := func() (image.Image, error) {
			defer f.Close()
			st, err := f.Stat()
			if err != nil {
				return nil, err
			}
			if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 16<<20 {
				return nil, fmt.Errorf("not a bounded regular PNG")
			}
			cfg, err := png.DecodeConfig(io.LimitReader(f, 16<<20))
			if err != nil {
				return nil, err
			}
			if [2]int{cfg.Width, cfg.Height} != j.size {
				return nil, fmt.Errorf("need %dx%d native sheet, found %dx%d", j.size[0], j.size[1], cfg.Width, cfg.Height)
			}
			if _, err = f.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
			return png.Decode(io.LimitReader(f, 16<<20))
		}()
		if err != nil {
			return fmt.Errorf("resident asset %s: %w", name, err)
		}
		for xy := range j.frames {
			part := image.NewNRGBA(image.Rect(0, 0, 64, 64))
			draw.Draw(part, part.Bounds(), im, image.Pt(xy.col*64, xy.row*64), draw.Src)
			j.frames[xy] = part
		}
	}
	for _, look := range d.Looks {
		for _, key := range d.UsedMotions(look.ID) {
			body := d.Rig(look.Layers[0].Rig).Motions[key]
			var ns [3]int
			for i := range ns {
				ns[i] = body.Length(i)
			}
			page := image.NewNRGBA(image.Rect(0, 0, max(ns[0], ns[1], ns[2])*64, 3*64))
			for face := 0; face < 3; face++ {
				for frame := 0; frame < ns[face]; frame++ {
					rect := image.Rect(frame*64, face*64, (frame+1)*64, (face+1)*64)
					for pass := 0; pass < 2; pass++ {
						for _, layer := range look.Layers {
							behind := face == 2 && layer.BehindNorth
							if behind != (pass == 0) {
								continue
							}
							motion, ok := d.Rig(layer.Rig).Motions[key]
							if !ok {
								continue
							}
							r, col := motion.Frame(face, frame)
							draw.Draw(page, rect, files[layer.Asset].frames[stamp{r, col}], image.Point{}, draw.Over)
						}
					}
					seen := false
					for y := rect.Min.Y; y < rect.Max.Y && !seen; y++ {
						for x := rect.Min.X; x < rect.Max.X; x++ {
							if page.Pix[page.PixOffset(x, y)+3] != 0 {
								seen = true
								break
							}
						}
					}
					if !seen {
						return fmt.Errorf("resident %s/%s: empty authored frame %d:%d", look.ID, key, face, frame)
					}
				}
			}
			if emit != nil {
				emit(look.ID, key, page, ns)
			}
		}
	}
	return nil
}
func CheckTownCastAssets(path string, d *c.TownLifeDocument) error { return bakeTownCast(path, d, nil) }
func LoadTownCast(path string, d *c.TownLifeDocument) (*TownCast, error) {
	a := &TownCast{cur: map[string]map[string]townClip{}}
	err := bakeTownCast(path, d, func(id, key string, im *image.NRGBA, ns [3]int) {
		clip := townClip{page: e.NewImageFromImage(im)}
		for face, n := range ns {
			for i := 0; i < n; i++ {
				clip.rows[face] = append(clip.rows[face], clip.page.SubImage(image.Rect(i*64, face*64, (i+1)*64, (face+1)*64)).(*e.Image))
			}
		}
		if key == "idle" {
			if crop := idleFaceBounds(im, ns[0]); !crop.Empty() {
				for i := 0; i < ns[0]; i++ {
					clip.idleUI = append(clip.idleUI, clip.page.SubImage(crop.Add(image.Pt(i*64, 0))).(*e.Image))
				}
			}
		}
		if a.cur[id] == nil {
			a.cur[id] = map[string]townClip{}
		}
		a.cur[id][key] = clip
	})
	if err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}
func (a *TownCast) Close() {
	if a == nil {
		return
	}
	for _, look := range a.cur {
		for _, cl := range look {
			cl.page.Deallocate()
		}
	}
	a.cur = nil
}
func (a *TownCast) Draw(dst *e.Image, look, key, facing string, tick int, x, y, alpha float64) bool {
	if a == nil || dst == nil || alpha <= 0 {
		return false
	}
	cl, ok := a.cur[look][key]
	if !ok {
		return false
	}
	face := 0
	mirror := false
	switch facing {
	case "east":
		face = 1
	case "west":
		face, mirror = 1, true
	case "north":
		face = 2
	}
	rate := 8
	switch key {
	case "idle", "lantern-idle", "torch-idle":
		rate = 36
	case "walk", "lantern-walk", "torch-walk":
		rate = 7
	}
	index := max(0, tick) / rate % len(cl.rows[face])
	op := e.DrawImageOptions{}
	op.Filter = e.FilterNearest
	op.GeoM.Translate(-32, -41)
	if mirror {
		op.GeoM.Scale(-1, 1)
	}
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleAlpha(float32(min(1, alpha)))
	dst.DrawImage(cl.rows[face][index], &op)
	return true
}

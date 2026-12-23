package desktop

import (
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/farm"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The optional artist-authored inlay may be missing from a slim/old install.
// Read only through the configured art root, reject huge/malformed sources,
// and retain only a single native tile rather than uploading the whole sheet.
func townInlayImage(root *os.Root, in *c.TownInlay) *image.NRGBA {
	if in == nil || root == nil {
		return nil
	}
	f, err := root.Open(in.Asset)
	if err != nil {
		return nil
	}
	defer f.Close()
	const limit = 16 << 20
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return nil
	}
	cfg, err := png.DecodeConfig(io.LimitReader(f, limit))
	if err != nil || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil
	}
	q := in.Source
	if q[0] < 0 || q[1] < 0 || q[2] != r.Tile || q[3] != r.Tile || q[0] > cfg.Width-r.Tile || q[1] > cfg.Height-r.Tile {
		return nil
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	im, err := png.Decode(io.LimitReader(f, limit))
	if err != nil {
		return nil
	}
	box := image.Rect(q[0], q[1], q[0]+r.Tile, q[1]+r.Tile)
	if !box.In(im.Bounds()) {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, r.Tile, r.Tile))
	draw.Draw(out, out.Bounds(), im, box.Min, draw.Src)
	return out
}
func (g *riverGame) townFacing() int {
	if g.dir.Row < 0 {
		return farm.North
	}
	if g.dir.Col < 0 {
		return farm.West
	}
	if g.dir.Col > 0 {
		return farm.East
	}
	return farm.South
}

// F4 is a full-town, overhead daylight survey using exactly the live native
// floor, sprites, standing positions and depth order. Nothing is teleported
// or staged to make a thumbnail; the player's current walking pose is shown.
func (g *riverGame) townSurvey(t *c.TownSpec) *e.Image {
	m := &g.townGround
	w, h := t.Cols*r.Tile, t.Rows*r.Tile
	if m.survey == nil {
		m.survey = e.NewImage(w, h)
	}
	dst := m.survey
	dst.Clear()
	if m.img != nil {
		dst.DrawImage(m.img, nil)
	} else {
		for y := 0; y < t.Rows; y++ {
			for x := 0; x < t.Cols; x++ {
				g.paintTownGround(dst, t, r.At(y, x), x*16, y*16)
			}
		}
	}
	g.drawTownTravelSign(dst, r.TownExit(), 0, 0)
	for _, l := range townLayers(t, int(g.s.Player.Y)) {
		if l.player {
			g.actors.DrawPlayer(dst, g.s.Player.X, g.s.Player.Y, 1, g.townFacing(), g.walk, g.playerTime())
			continue
		}
		if l.npc {
			g.drawTownResident(dst, t.Residents[l.index], 0, 0)
			continue
		}
		f := t.Fixtures[l.index]
		im := g.art[f.Sprite]
		if im == nil {
			continue
		}
		v := townPt(f.Cell).Center()
		blitRiver(dst, im, int(v.X)-im.Bounds().Dx()/2, int(v.Y)+8-im.Bounds().Dy(), 1)
	}
	return dst
}

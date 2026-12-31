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
	if in == nil || in.Source[2] != r.Tile || in.Source[3] != r.Tile {
		return nil
	}
	return townSourceRegion(root, in.Asset, in.Source)
}
func townSourceRegion(root *os.Root, asset string, q [4]int) *image.NRGBA {
	if root == nil {
		return nil
	}
	f, err := root.Open(asset)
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
	if q[0] < 0 || q[1] < 0 || q[2] < 1 || q[3] < 1 || q[2] > cfg.Width || q[3] > cfg.Height || q[0] > cfg.Width-q[2] || q[1] > cfg.Height-q[3] {
		return nil
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	im, err := png.Decode(io.LimitReader(f, limit))
	if err != nil {
		return nil
	}
	box := image.Rect(q[0], q[1], q[0]+q[2], q[1]+q[3])
	if !box.In(im.Bounds()) {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, q[2], q[3]))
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
	return g.townSurveyWithGarden(t, g.gardenPhaseForDraw())
}
func (g *riverGame) townSurveyWithGarden(t *c.TownSpec, phase r.GardenPhase) *e.Image {
	scene := g.renderState()
	soil, visual := gardenVisualLayers(t, phase)
	ground := g.townGroundLayer(t)
	m := &g.townGround
	w, h := t.Cols*r.Tile, t.Rows*r.Tile
	if m.survey == nil {
		m.survey = e.NewImage(w, h)
	}
	dst := m.survey
	dst.Clear()
	if ground != nil {
		dst.DrawImage(ground, nil)
	} else {
		for y := 0; y < t.Rows; y++ {
			for x := 0; x < t.Cols; x++ {
				g.paintTownGround(dst, t, r.At(y, x), x*16, y*16)
			}
		}
	}
	g.drawGardenGround(dst, soil, 0, 0)
	t = visual
	life := scene.TownLifeAt(g.townPoseTime(), false)
	animals := scene.TownAnimalsAt(g.townPoseTime())
	g.drawWaterYards(dst, animals, 0, 0)
	for _, l := range townYardLayers(townActorLayers(t, int(scene.Player.Y), life), animals) {
		if l.yard {
			g.drawYardAnimal(dst, animals.Poses[l.index], 0, 0)
			continue
		}
		if l.player {
			g.actors.DrawPlayer(dst, scene.Player.X, scene.Player.Y, 1, g.townFacing(), g.walk, g.playerTime())
			continue
		}
		if l.boundary {
			g.drawTownBoundary(dst, t, l.index, 0, 0)
			continue
		}
		if l.sign {
			g.drawTownTravelSign(dst, r.TownExit(), 0, 0)
			continue
		}
		if l.npc {
			g.townActor(dst, t, life, l.index, 0, 0)
			continue
		}
		g.drawGardenTownFixture(dst, t.Fixtures[l.index], 0, 0, 0, phase)
	}
	return dst
}

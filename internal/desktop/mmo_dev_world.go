//go:build cozydev && !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

func (g *mmoShell) devWorld(scene string) d.WorldInfo {
	var w d.WorldInfo
	if scene == "login" || !g.hasRevision {
		return w
	}
	w.Revision = g.lastRevision
	if scene == "town" && g.town.hasFrame {
		w.Available = true
		w.Peers = len(g.town.frame.Snapshot.Peers)
		return w
	}
	if scene != "farm" || g.preview == nil || g.preview.s == nil {
		return w
	}
	s := g.preview.s
	w.Available = true
	w.Plots = len(s.Fields)
	w.Objects = len(s.Objects)
	cam := g.mmoHoverCamera()
	w.CameraX, w.CameraY = cam.x, cam.y
	x, y := g.controls.x, g.controls.y
	if !g.controls.focused || x < 0 || x >= 1280 || y < mmoFarmHUDHeight || y >= 626 {
		return w
	}
	inspectCell(&w, s, r.Locate(cam.worldAt(x, y)))
	return w
}

func inspectCell(w *d.WorldInfo, s *r.State, p r.Cell) {
	if !p.Valid() {
		return
	}
	w.Hover = true
	w.Row = p.Row
	w.Col = p.Col
	if f, ok := s.Fields[p.ID()]; ok {
		w.Planted = f.Planted
		w.Crop = int(f.Crop)
		w.Growth = f.Growth
		w.Moist = f.Moist
	}
	if i := s.Index(p); i >= 0 && i < len(s.Objects) {
		o := s.Objects[i]
		w.Object = true
		w.Kind = int(o.Kind)
		w.Animals = len(o.Herd)
		w.Solid = o.Solid()
	}
}

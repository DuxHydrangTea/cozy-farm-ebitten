package main

import (
	"cozyfarm.local/golang/internal/desktop"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
)

// Explicit CLI entrance only. The private fresh folder is generated here, not
// accepted from a caller, and cannot name the old farm or any public repository.
func ownerReview(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("use --review-local-scene farm-pens|farm-cattle|town-stalls|farm-terrain alone")
	}
	im, m, e := desktop.OwnerReview(args[0])
	if e != nil {
		return e
	}
	d, e := os.MkdirTemp("", "cozy-private-visual-")
	if e != nil {
		return e
	}
	r, e := os.OpenRoot(d)
	if e != nil {
		return e
	}
	defer r.Close()
	meta := struct {
		Purpose, Revision string
		View              desktop.OwnerView
	}{"owner-requested private gameplay visual review with local art; synthetic game state; no automatic sharing", buildRevision, m}
	marker, e := r.OpenFile("review.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	e = json.NewEncoder(marker).Encode(meta)
	ce := marker.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	name := m.Scene + ".png"
	f, e := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	e = png.Encode(f, im)
	ce = f.Close()
	if e != nil {
		_ = r.Remove(name)
		return e
	}
	if ce != nil {
		_ = r.Remove(name)
		return ce
	}
	fmt.Fprintf(out, "PRIVATE_REVIEW=%s\nBUILD=%s SCENE=%s DAY=%d CLOCK=%.0f CAMERA=%.1f,%.1f ZOOM=%.2f SIZE=%dx%d\n", filepath.Join(d, name), buildRevision, m.Scene, m.Day, m.Clock, m.CameraX, m.CameraY, m.Zoom, m.Width, m.Height)
	return nil
}

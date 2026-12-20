package save

import (
	"bytes"
	"cozyfarm.local/golang/internal/farm"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
)

const photoPixels int64 = 16 * 1024 * 1024
const photosDir = "screenshots"

// SavePhoto writes a composed frame only on an explicit player action. All names
// are formed from validated day/area and a randomly generated suffix; this code
// does not accept an external path or inspect existing photos.
func (s Store) SavePhoto(day, area int, studio bool, img image.Image) (string, error) {
	if img == nil || day < 1 || day > farm.LastDay || (area != farm.Farm && area != farm.Town) {
		return "", bad("photo metadata")
	}
	b := img.Bounds()
	w, h := int64(b.Dx()), int64(b.Dy())
	if w < 1 || h < 1 || w > photoPixels || h > photoPixels || w > photoPixels/h {
		return "", bad("photo pixel count")
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if e := enc.Encode(&buf, img); e != nil {
		return "", e
	}
	if buf.Len() == 0 || int64(buf.Len()) > photoPixels*5 {
		return "", bad("photo payload")
	}
	r, e := s.root(true)
	if e != nil {
		return "", e
	}
	defer r.Close()
	i, e := r.Lstat(photosDir)
	if os.IsNotExist(e) {
		if x := r.Mkdir(photosDir, 0700); x != nil && !os.IsExist(x) {
			return "", x
		}
		i, e = r.Lstat(photosDir)
	}
	if e != nil {
		return "", e
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return "", ErrProtected
	}
	p, e := r.OpenRoot(photosDir)
	if e != nil {
		return "", e
	}
	defer p.Close()
	return publishPhoto(p, day, area, studio, buf.Bytes(), randomPhotoID)
}
func randomPhotoID() (string, error) {
	var b [12]byte
	if _, e := rand.Read(b[:]); e != nil {
		return "", e
	}
	return hex.EncodeToString(b[:]), nil
}
func publishPhoto(p *os.Root, day, area int, studio bool, data []byte, next func() (string, error)) (string, error) {
	site := "farm"
	if area == farm.Town {
		site = "town"
	}
	mode := ""
	if studio {
		mode = "studio-"
	}
	// The fully encoded PNG is prepared off-disk; a fresh incomplete stage
	// never has a PNG name. Publish with a no-replace link, never overwrite.
	tempID, e := randomPhotoID()
	if e != nil {
		return "", e
	}
	tmp := ".photo-" + tempID + ".tmp"
	f, e := p.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	defer p.Remove(tmp)
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return "", e
	}
	if ce != nil {
		return "", ce
	}
	for j := 0; j < 8; j++ {
		id, err := next()
		if err != nil {
			return "", err
		}
		name := fmt.Sprintf("cozy-photo-day%06d-%s-%s%s.png", day, site, mode, id)
		if x := p.Link(tmp, name); x == nil {
			return name, nil
		} else if !os.IsExist(x) {
			return "", fmt.Errorf("photo not published without overwrite: %w", x)
		}
	}
	return "", os.ErrExist
}

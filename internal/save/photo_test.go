package save

import (
	"bytes"
	"cozyfarm.local/golang/internal/farm"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhotoExplicitSyntheticPublicationAndIsolation(t *testing.T) {
	base := t.TempDir()
	s, _ := OpenStore(base)
	if _, e := s.SavePhoto(1, farm.Farm, true, nil); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if a, _ := os.ReadDir(base); len(a) != 0 {
		t.Fatal("invalid capture created directory")
	}
	im := image.NewRGBA(image.Rect(0, 0, 20, 16))
	im.SetRGBA(3, 4, color.RGBA{21, 42, 83, 255})
	name, e := s.SavePhoto(43, farm.Town, true, im)
	if e != nil || !strings.HasPrefix(name, "cozy-photo-day000043-town-studio-") || filepath.Base(name) != name {
		t.Fatal(name, e)
	}
	p := filepath.Join(filepath.Dir(s.Path()), photosDir, name)
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	got, e := png.Decode(bytes.NewReader(b))
	if e != nil || got.Bounds() != im.Bounds() {
		t.Fatal(e)
	}
	r, g, bb, _ := got.At(3, 4).RGBA()
	if r>>8 != 21 || g>>8 != 42 || bb>>8 != 83 {
		t.Fatal("wrong composed pixels")
	}
	if _, e = os.Stat(s.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("photo saved farm")
	}
	if _, e = os.Stat(filepath.Join(filepath.Dir(s.Path()), optionsFile)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("photo saved preferences")
	}
}
func TestPhotoNeverReplacesOrLeavesPartialFile(t *testing.T) {
	d := t.TempDir()
	r, _ := os.OpenRoot(d)
	defer r.Close()
	old := "cozy-photo-day000001-farm-studio-occupied.png"
	os.WriteFile(filepath.Join(d, old), []byte("keep"), 0600)
	_, e := publishPhoto(r, 1, farm.Farm, true, []byte("synthetic fixture"), func() (string, error) { return "occupied", nil })
	if !errors.Is(e, os.ErrExist) {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(d, old))
	if string(b) != "keep" {
		t.Fatal("overwrote old photo")
	}
	a, _ := os.ReadDir(d)
	if len(a) != 1 {
		t.Fatal("left a stage")
	}
}

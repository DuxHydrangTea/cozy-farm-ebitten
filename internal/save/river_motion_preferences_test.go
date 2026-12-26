package save

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRiverMotionPreferenceSeparateObservedPersist(t *testing.T) {
	base := t.TempDir()
	s, _ := OpenStore(base)
	p, rev, e := s.ObserveRiverMotion()
	if !errors.Is(e, os.ErrNotExist) || p.ReducedMotion {
		t.Fatal("fresh default", e)
	}
	if a, _ := os.ReadDir(base); len(a) != 0 {
		t.Fatal("observe created directory")
	}
	stale := rev
	p.ReducedMotion = true
	if e = s.SaveRiverMotion(p, &rev); e != nil {
		t.Fatal(e)
	}
	got, again, e := s.ObserveRiverMotion()
	if e != nil || got != p || again != rev {
		t.Fatal("reload", got, e)
	}
	if e = s.SaveRiverMotion(RiverMotionPreferences{}, &stale); !errors.Is(e, ErrProtected) {
		t.Fatal("stale writer", e)
	}
	folder := filepath.Join(base, profileFolder)
	for _, n := range []string{"river-v1.json", progressFile, optionsFile} {
		if _, e = os.Stat(filepath.Join(folder, n)); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("preference touched unrelated file", n, e)
		}
	}
	_, wrong, _ := s.ObservePreferences()
	if e = s.SaveRiverMotion(p, &wrong); !errors.Is(e, ErrProtected) {
		t.Fatal("classic revision authorizes river option", e)
	}
	if e = s.SavePreferences(Preferences{}, &rev); !errors.Is(e, ErrProtected) {
		t.Fatal("river preference authorizes classic", e)
	}
	if e = s.SaveRiverMotion(RiverMotionPreferences{}, &rev); e != nil {
		t.Fatal(e)
	}
	got, _, e = s.ObserveRiverMotion()
	if e != nil || got.ReducedMotion {
		t.Fatal("off persisted", got, e)
	}
}

func TestRiverMotionPreferenceProtectsInvalidFutureAndNoOp(t *testing.T) {
	base := t.TempDir()
	s, _ := OpenStore(base)
	p, rev, _ := s.ObserveRiverMotion()
	if e := s.SaveRiverMotion(p, &rev); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(base, profileFolder, riverMotionOptionsFile)
	pretty := []byte(" \n" + string(riverMotionBytes(p)))
	if e := os.WriteFile(path, pretty, 0600); e != nil {
		t.Fatal(e)
	}
	_, rev, _ = s.ObserveRiverMotion()
	if e := s.SaveRiverMotion(p, &rev); e != nil {
		t.Fatal(e)
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(pretty) {
		t.Fatal("no-op rewrote preference")
	}
	for _, b := range []string{
		`{"river_ui_options_version":2,"reduced_motion":true}`,
		`{"river_ui_options_version":1,"reduced_motion":"true"}`,
		`{"river_ui_options_version":1,"reduced_motion":true,"reduced_motion":false}`,
		`{"river_ui_options_version":1}`,
		`{"river_ui_options_version":1,"reduced_motion":true,"extra":false}`,
	} {
		if e := os.WriteFile(path, []byte(b), 0600); e != nil {
			t.Fatal(e)
		}
		_, invalid, e := s.ObserveRiverMotion()
		if e == nil {
			t.Fatal("accepted invalid option", b)
		}
		if e = s.SaveRiverMotion(p, &invalid); !errors.Is(e, ErrProtected) {
			t.Fatal("invalid revision can overwrite", e)
		}
		if e = s.SaveRiverMotion(p, &rev); e == nil {
			t.Fatal("old revision can overwrite")
		}
		got, _ := os.ReadFile(path)
		if string(got) != b {
			t.Fatal("invalid file changed")
		}
	}
}

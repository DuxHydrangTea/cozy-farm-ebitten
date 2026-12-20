package main

import (
	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPlayLocaleIndependentProgressAndExplicitChoice(t *testing.T) {
	base := t.TempDir()
	st, _ := save.OpenStore(base)
	var a desktop.Options
	if e := configureProfile(&a, st, false, false); e != nil || a.SavePrefs == nil || a.Initial != nil {
		t.Fatal(e)
	}
	if list, _ := os.ReadDir(base); len(list) != 0 {
		t.Fatal("merely opening Play wrote")
	}
	if e := a.SavePrefs(save.Preferences{Vietnamese: true, HighContrast: true}); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(st.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("options committed progress")
	}
	var b desktop.Options
	if e := configureProfile(&b, st, false, false); e != nil || !b.Vietnamese || b.InitialPrefs == nil || !b.InitialPrefs.HighContrast {
		t.Fatal("reading preferences wrong", e)
	}
	var en desktop.Options
	if e := configureProfile(&en, st, false, true); e != nil || en.Vietnamese || !en.InitialPrefs.Vietnamese {
		t.Fatal("explicit English did not override only the session", e)
	}
	if e := a.Save(farm.New()); e != nil {
		t.Fatal(e)
	}
	if e := b.Save(farm.New()); !errors.Is(e, save.ErrProtected) {
		t.Fatal("stale initial session overwrote", e)
	}
}
func TestRecoveryLaunchNeverPublishesPlaceholder(t *testing.T) {
	base := t.TempDir()
	st, _ := save.OpenStore(base)
	dir := filepath.Dir(st.Path())
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	junk := []byte("not a valid Go farm")
	if e := os.WriteFile(st.Path(), junk, 0600); e != nil {
		t.Fatal(e)
	}
	var normal, recover desktop.Options
	if e := configureProfile(&normal, st, false, false); e == nil {
		t.Fatal("invalid profile admitted to Play")
	}
	if e := configureProfile(&recover, st, true, false); e != nil || !recover.StartHealth || recover.Save != nil || recover.Load != nil || recover.SavePrefs != nil || recover.RestoreBackup == nil || recover.InspectHealth == nil {
		t.Fatal("unrestricted recovery", e)
	}
	raw, _ := os.ReadFile(st.Path())
	if string(raw) != string(junk) {
		t.Fatal("opening health changed primary")
	}
}

func TestOrphanBackupRequiresReviewAtLaunchAndAtWrite(t *testing.T) {
	base := t.TempDir()
	st, _ := save.OpenStore(base)
	var fresh desktop.Options
	if e := configureProfile(&fresh, st, false, false); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(filepath.Dir(st.Path()), 0700); e != nil {
		t.Fatal(e)
	}
	want := []byte("unclassified owner backup, never inspect as trusted state")
	if e := os.WriteFile(st.Path()+".bak", want, 0600); e != nil {
		t.Fatal(e)
	}
	if e := fresh.Save(farm.New()); !errors.Is(e, save.ErrProtected) {
		t.Fatal("pre-opened session wrote over orphan state", e)
	}
	var play desktop.Options
	if e := configureProfile(&play, st, false, false); !errors.Is(e, save.ErrProtected) {
		t.Fatal("presented orphan as new farm", e)
	}
	var health desktop.Options
	if e := configureProfile(&health, st, true, false); e != nil || health.Save != nil {
		t.Fatal(e)
	}
	now, _ := os.ReadFile(st.Path() + ".bak")
	if string(now) != string(want) {
		t.Fatal("orphan backup changed")
	}
	if _, e := os.Stat(st.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("created primary")
	}
}

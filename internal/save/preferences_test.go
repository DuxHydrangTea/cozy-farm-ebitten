package save

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreferencesExplicitAndScoped(t *testing.T) {
	base := t.TempDir()
	s, _ := OpenStore(base)
	p, rev, e := s.ObservePreferences()
	if !errors.Is(e, os.ErrNotExist) || p != (Preferences{}) {
		t.Fatal("fresh", e)
	}
	if a, _ := os.ReadDir(base); len(a) != 0 {
		t.Fatal("observing settings wrote")
	}
	old := rev
	p.Vietnamese = true
	p.ReducedMotion = true
	p.BarCustom = true
	p.BarLayout = [9]int{0, 1, 1, 2, 3, 4, 5, 6, 14}
	if e = s.SavePreferences(p, &rev); e != nil {
		t.Fatal(e)
	}
	got, again, e := s.ObservePreferences()
	if e != nil || got != p || again != rev {
		t.Fatal("persisted prefs wrong", e)
	}
	p.HighContrast = true
	if e = s.SavePreferences(p, &old); !errors.Is(e, ErrProtected) {
		t.Fatal("stale write", e)
	}
	if _, e = os.Stat(s.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("preferences touched farm progress")
	}
	_, pr, _ := s.Observe()
	if e = s.SavePreferences(p, &pr); !errors.Is(e, ErrProtected) {
		t.Fatal("progress stamp authorizes preference", e)
	}
	if e = s.SaveObserved(loaded(t, 7), &rev); !errors.Is(e, ErrProtected) {
		t.Fatal("preference stamp authorizes progress", e)
	}
	p.BarLayout[1] = 9
	if e = s.SavePreferences(p, &rev); !errors.Is(e, ErrInvalid) {
		t.Fatal("egg binding accepted")
	}
}
func TestPreferenceFilesProtectInvalidFutureAndNoOp(t *testing.T) {
	s, _ := OpenStore(t.TempDir())
	p, r, _ := s.ObservePreferences()
	p.HighContrast = true
	if e := s.SavePreferences(p, &r); e != nil {
		t.Fatal(e)
	}
	orig, _ := os.ReadFile(s.preferencesPath())
	formatted := append([]byte(" \n"), orig...)
	if e := os.WriteFile(s.preferencesPath(), formatted, 0600); e != nil {
		t.Fatal(e)
	}
	_, r, _ = s.ObservePreferences()
	if e := s.SavePreferences(p, &r); e != nil {
		t.Fatal(e)
	}
	got, _ := os.ReadFile(s.preferencesPath())
	if string(got) != string(formatted) {
		t.Fatal("unchanged settings rewritten")
	}
	for _, b := range []string{strings.Replace(string(orig), `"go_options_version": 1`, `"go_options_version": 9`, 1), strings.Replace(string(orig), `"overview": false`, `"overview": false, "overview": true`, 1), strings.Replace(string(orig), `"overview": false,`, "", 1), string(orig) + "{}", strings.Repeat(" ", 4097)} {
		if e := os.WriteFile(s.preferencesPath(), []byte(b), 0600); e != nil {
			t.Fatal(e)
		}
		_, unknown, e := s.ObservePreferences()
		if e == nil {
			t.Fatal("invalid/future accepted")
		}
		if e = s.SavePreferences(p, &unknown); !errors.Is(e, ErrProtected) {
			t.Fatal("unknown writes")
		}
		if e = s.SavePreferences(p, &r); e == nil {
			t.Fatal("old stamp writes")
		}
		current, _ := os.ReadFile(filepath.Join(filepath.Dir(s.Path()), optionsFile))
		if string(current) != b {
			t.Fatal("bad data replaced")
		}
	}
}

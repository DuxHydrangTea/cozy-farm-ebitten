package main

import (
	"errors"
	"fmt"
	"os"

	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
)

// configureProfile is reached only from explicit Play or recovery, never Demo/QA.
// The recovery surface has one investigated action: restore the reviewed backup.
// It is not allowed to save or play a placeholder farm over a damaged primary.
func configureProfile(opts *desktop.Options, store save.Store, recovery, explicitLang bool) error {
	opts.StartHealth = recovery
	opts.InspectHealth = store.Health
	var baseline *save.Snapshot
	var observed save.Revision
	opts.RestoreBackup = func(review save.BackupReview) (farm.State, string, error) {
		r, e := store.RestoreBackup(review)
		if e != nil {
			return farm.State{}, "", e
		}
		g, e := r.Snapshot.Farm()
		if e != nil {
			return farm.State{}, "", e
		}
		copy := r.Snapshot
		baseline = &copy
		observed = r.Revision
		return g, r.Archived, nil
	}
	if recovery {
		return nil
	}
	opts.SavePhoto = store.SavePhoto
	pref, stamp, err := store.ObservePreferences()
	switch {
	case err == nil:
		opts.InitialPrefs = &pref
		if !explicitLang {
			opts.Vietnamese = pref.Vietnamese
		}
	case errors.Is(err, os.ErrNotExist):
		// A missing options file is created only when the user explicitly chooses Save.
	default:
		opts.PrefsProtected = true
	}
	if !opts.PrefsProtected {
		opts.SavePrefs = func(p save.Preferences) error { return store.SavePreferences(p, &stamp) }
	}
	load := func() (farm.State, error) {
		v, rev, e := store.Observe()
		if e != nil {
			if baseline == nil && errors.Is(e, os.ErrNotExist) {
				observed = rev
			}
			return farm.State{}, e
		}
		s, e := v.Farm()
		if e == nil {
			baseline = &v
			observed = rev
		}
		return s, e
	}
	if g, e := load(); e == nil {
		opts.Initial = &g
	} else if !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("existing Go profile not loaded; use --recovery to inspect the backup without replacing it: %w", e)
	} else {
		h, healthErr := store.Health()
		if healthErr != nil {
			return fmt.Errorf("could not inspect Go backup safely: %w", healthErr)
		}
		if h.Backup.Status != save.HealthMissing || h.Primary.Status != save.HealthMissing {
			return fmt.Errorf("existing Go data found: use --recovery to inspect, not a fresh farm: %w", save.ErrProtected)
		}
	}
	opts.Save = func(s farm.State) error {
		v, e := save.FromFarm(s, baseline)
		if e != nil {
			return e
		}
		if e = store.SaveObserved(v, &observed); e == nil {
			baseline = &v
		}
		return e
	}
	opts.Load = load
	return nil
}

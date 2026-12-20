package main

import (
	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
	"errors"
	"fmt"
	"image"
	"os"
)

// farmSession holds only the chosen Go identity. Preferences remain installation-wide;
// save, recovery, and photos resolve against the currently selected identity.
type farmSession struct {
	store    save.Store
	snapshot *save.Snapshot
	revision save.Revision
	last     farm.State
}

func observeSession(store save.Store) (farmSession, error) {
	v, rev, e := store.Observe()
	n := farmSession{store: store, revision: rev, last: farm.New()}
	if errors.Is(e, os.ErrNotExist) {
		h, herr := store.Health()
		if herr != nil {
			return farmSession{}, herr
		}
		if h.Backup.Status != save.HealthMissing || h.Primary.Status != save.HealthMissing {
			return farmSession{}, fmt.Errorf("existing data requires recovery: %w", save.ErrProtected)
		}
		return n, nil
	}
	if e != nil {
		return farmSession{}, e
	}
	n.last, e = v.Farm()
	if e != nil {
		return farmSession{}, e
	}
	n.snapshot = &v
	return n, nil
}
func configureProfile(opts *desktop.Options, store save.Store, recovery, explicitLang bool) error {
	active := farmSession{store: store}
	base, e := store.Farm(save.DefaultFarmID)
	if e != nil {
		return e
	}
	opts.ProfileID = store.FarmID()
	opts.StartHealth = recovery
	opts.InspectHealth = func() (save.BackupReview, error) { return active.store.Health() }
	opts.RestoreBackup = func(review save.BackupReview) (farm.State, string, error) {
		r, e := active.store.RestoreBackup(review)
		if e != nil {
			return farm.State{}, "", e
		}
		g, e := r.Snapshot.Farm()
		if e != nil {
			return farm.State{}, "", e
		}
		v := r.Snapshot
		active.last, active.snapshot, active.revision = g, &v, r.Revision
		return g, r.Archived, nil
	}
	if recovery {
		return nil
	} // no ordinary writes or switch callbacks when reviewing a damaged profile.
	active, e = observeSession(store)
	if e != nil {
		return fmt.Errorf("existing Go farm not loaded; use --recovery to inspect without replacing data: %w", e)
	}
	if active.snapshot != nil {
		initial := active.last
		opts.Initial = &initial
	}
	opts.SavePhoto = func(day, area int, studio bool, img image.Image) (string, error) {
		return active.store.SavePhoto(day, area, studio, img)
	}
	pref, stamp, err := base.ObservePreferences()
	switch {
	case err == nil:
		opts.InitialPrefs = &pref
		if !explicitLang {
			opts.Vietnamese = pref.Vietnamese
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		opts.PrefsProtected = true
	}
	if !opts.PrefsProtected {
		opts.SavePrefs = func(p save.Preferences) error { return base.SavePreferences(p, &stamp) }
	}
	opts.Save = func(s farm.State) error {
		v, e := save.FromFarm(s, active.snapshot)
		if e != nil {
			return e
		}
		if e = active.store.SaveObserved(v, &active.revision); e == nil {
			active.snapshot = &v
			active.last = s
		}
		return e
	}
	opts.Load = func() (farm.State, error) {
		n, e := observeSession(active.store)
		if e != nil {
			return farm.State{}, e
		}
		// An explicit load never resets a running farm to a missing save.
		if n.snapshot == nil {
			return farm.State{}, os.ErrNotExist
		}
		active = n
		return n.last, nil
	}
	opts.ListFarms = base.ListFarms
	opts.SelectFarm = func(id string, create bool, current farm.State) (farm.State, error) {
		if !save.ValidFarmID(id) || id == active.store.FarmID() {
			return farm.State{}, fmt.Errorf("unknown or current farm: %w", save.ErrProtected)
		}
		if !save.SameFarmProgress(current, active.last) {
			return farm.State{}, fmt.Errorf("save current progress before switching farms: %w", save.ErrFarmDirty)
		}
		// Verify the old session still has the observed progress before permitting a change.
		old, e := observeSession(active.store)
		if e != nil {
			return farm.State{}, e
		}
		if old.revision != active.revision {
			return farm.State{}, fmt.Errorf("current farm changed on disk; reload first: %w", save.ErrFarmStale)
		}
		var target save.Store
		if create {
			target, e = base.CreateFarm(id)
		} else {
			target, e = base.Farm(id)
		}
		if e != nil {
			return farm.State{}, e
		}
		next, e := observeSession(target)
		if e != nil {
			return farm.State{}, e
		}
		active = next
		return next.last, nil
	}
	return nil
}

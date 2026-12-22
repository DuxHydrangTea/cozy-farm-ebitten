package save

import (
	"cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func OpenRiver(path string) (*river.State, error) {
	b, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		return river.New(), nil
	}
	if e != nil {
		return nil, e
	}
	var s river.State
	if e = json.Unmarshal(b, &s); e != nil {
		return nil, e
	}
	s.MigrateFarm()
	if e = s.Validate(); e != nil {
		return nil, e
	}
	return &s, nil
}
func SaveRiver(path string, s *river.State) error {
	if err := s.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".river-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(s)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if s.LegacyEconomyLoaded {
		if err := backupLegacyRiver(path); err != nil {
			return err
		}
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	s.LegacyEconomyLoaded = false
	return nil
}

// Back up the original file without replacing a prior backup; a failed backup blocks the upgrade.
func backupLegacyRiver(path string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var version struct {
		E json.RawMessage `json:"farmEconomy"`
	}
	if err = json.Unmarshal(raw, &version); err != nil {
		return err
	}
	if len(version.E) > 0 && string(version.E) != "null" {
		return nil
	}
	dst := path + ".pre-farm-economy.bak"
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(dst)
	}
	return err
}

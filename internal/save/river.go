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
	return os.Rename(f.Name(), path)
}

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// The guarded writer sees an actual OS error inside this private fixture (a
// plain file is substituted for a not-yet-existing profile directory). Only
// the safe notice is rendered; the debug game keeps no save path.
func (g *riverGame) prepareRiverSaveNoticeIO() error {
	dir, err := os.MkdirTemp("", "river-notice-io-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	marker := filepath.Join(dir, "synthetic-blocker")
	path := filepath.Join(marker, "never-written.json")
	_, revision, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(marker, []byte("not a directory"), 0600); err != nil {
		return err
	}
	defer os.Remove(marker)
	g.path, g.saveRevision = path, revision
	defer func() { g.path = "" }()
	g.openFarmPanel(farmShipping, -1)
	minute := g.s.Minutes
	checked := false
	write := func(path string, state *r.State) error {
		err := g.writeRiverObserved(path, state)
		var pe *os.PathError
		checked = errors.As(err, &pe)
		return err
	}
	_, stop, err := g.beginRiverSaveFrame(true, false, write)
	if err != nil || stop || !checked || g.saveExit.open || !g.farmPanel.open || g.s.Minutes != minute || g.saveRevision != revision ||
		!g.saveNotice.failed || g.saveNotice.text != riverSaveExitGeneral.toast() {
		return fmt.Errorf("river-debug: manual disk refusal failed to render safe paused notice")
	}
	return nil
}

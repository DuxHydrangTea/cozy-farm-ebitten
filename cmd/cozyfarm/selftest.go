package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
)

// selfTest is a deterministic model/storage acceptance path, not a gamepad or GPU claim.
func selfTest(out io.Writer) error {
	s := farm.New()
	if s.Day != 1 || s.Inv[1] < 1 {
		return fmt.Errorf("unexpected opening farm: day=%d seed=%d", s.Day, s.Inv[1])
	}
	pos := s.Player
	s.Move(0, 1, 1.0/60, false, false)
	if pos == s.Player {
		return fmt.Errorf("farm spawn does not allow initial walking step")
	}
	s.Player = s.PlotPos(0)
	beforeSeeds, beforeWheat := s.Inv[1], s.Inv[5]
	planted := s.FieldWork(0, 1, false)
	if s.Inv[1] != beforeSeeds-1 {
		return fmt.Errorf("plant did not consume one wheat seed: %q", planted)
	}
	for n := 0; n < 90*60; n++ {
		s.Step(1.0 / 60)
	}
	harvested := s.FieldWork(0, 0, false)
	if s.Inv[5] <= beforeWheat {
		return fmt.Errorf("wheat did not enter the bag: %q", harvested)
	}
	s.Step(farm.Dusk - s.Clock)
	s.Player = farm.BedPos
	if !s.Sleep() || s.Day != 2 {
		return fmt.Errorf("confirmed sleep did not begin day two")
	}
	snap, err := save.FromFarm(s, nil)
	if err != nil {
		return fmt.Errorf("encode farm: %w", err)
	}
	dir, err := os.MkdirTemp("", "cozy-go-selftest-")
	if err != nil {
		return err
	}
	// The entire unique directory was created above. Never derive cleanup from command arguments.
	defer func() {
		if filepath.Clean(filepath.Dir(dir)) == filepath.Clean(os.TempDir()) && strings.HasPrefix(filepath.Base(dir), "cozy-go-selftest-") {
			_ = os.RemoveAll(dir)
		}
	}()
	store, err := save.OpenStore(dir)
	if err != nil {
		return err
	}
	if err = store.SaveNew(snap); err != nil {
		return fmt.Errorf("save separate profile: %w", err)
	}
	if err = store.SaveNew(snap); err == nil {
		return fmt.Errorf("create-only guard allowed overwrite")
	}
	again, err := store.Load()
	if err != nil {
		return fmt.Errorf("load saved farm: %w", err)
	}
	reopened, err := again.Farm()
	if err != nil {
		return err
	}
	if reopened.Day != s.Day || reopened.Inv != s.Inv || reopened.Coins != s.Coins {
		return fmt.Errorf("day, inventory, or money changed on reopen")
	}
	fmt.Fprintf(out, "PASS: movement, plant, daylight growth, harvest, sleep, separate profile and reopen (day %d, wheat %d).\n", reopened.Day, reopened.Inv[5])
	return nil
}

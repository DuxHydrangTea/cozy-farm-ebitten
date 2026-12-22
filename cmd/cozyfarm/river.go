package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/desktop"
)

func runRiver(args []string, out io.Writer) error {
	check := len(args) > 0 && args[0] == "--river-check"
	f := flag.NewFlagSet("river", flag.ContinueOnError)
	f.SetOutput(out)
	assets := f.String("assets", "", "local assets directory")
	page := f.Int("page", 0, "crop review page (1-based)")
	capture := f.String("capture", "", "crop review: new PNG in a TEMP subdirectory")
	if len(args) > 0 {
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
	}
	if f.NArg() != 0 {
		return errors.New("unexpected river arguments")
	}
	root, err := artDirectory(*assets, false)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "--river-crops" {
		if *page == 0 {
			*page = 1
		}
		if *capture != "" {
			*capture, err = captureTarget(*capture)
			if err != nil {
				return err
			}
		}
		return desktop.RunRiverCropReview(root, *page, *capture)
	}
	if *page != 0 || *capture != "" {
		return errors.New("--page/--capture require --river-crops")
	}
	if len(args) > 0 && args[0] == "--river-preview" {
		return desktop.RunRiver(root, "", false)
	}
	var dir string
	if check {
		dir, err = os.MkdirTemp("", "river-probe-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	} else {
		dir, err = os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(dir, "CozyFarmGolang")
	}
	return desktop.RunRiver(root, filepath.Join(dir, "river-v1.json"), check)
}

//go:build !js

package main

import (
	"errors"
	"flag"
	"io"
	"os"

	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/mmo/client"
)

func runMMO(args []string, out io.Writer) error {
	if _, set := os.LookupEnv("COZY_MMO_FARM_WS_V3_CLIENT"); !set {
		_ = os.Setenv("COZY_MMO_FARM_WS_V3_CLIENT", "1")
	}
	flags := flag.NewFlagSet("mmo", flag.ContinueOnError)
	flags.SetOutput(out)
	server := flags.String("server", "http://127.0.0.1:8080", "MMO API base URL (HTTPS, or local loopback HTTP for development)")
	assets := flags.String("assets", "", "local assets directory")
	content := flags.String("content", "", "River content directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected MMO arguments")
	}
	api, err := client.New(*server)
	if err != nil {
		return err
	}
	root, err := artDirectory(*assets, false)
	if err != nil {
		return err
	}
	if err = activateRiverContent(*content, root); err != nil {
		return err
	}
	return desktop.RunMMO(root, api)
}

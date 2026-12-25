//go:build !js

package main

import "os"

func launch() error { return run(os.Args[1:], os.Stdout, os.Stderr) }

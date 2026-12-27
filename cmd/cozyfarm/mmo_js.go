//go:build js

package main

import (
	"errors"
	"io"
)

func runMMO(_ []string, _ io.Writer) error {
	return errors.New("MMO requires the native desktop client")
}

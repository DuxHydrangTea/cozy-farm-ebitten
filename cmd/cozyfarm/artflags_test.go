package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArtDiscoveryNeverWalksIntoOdin(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	p, e := artDirectory("", false)
	if e != nil || p != filepath.Join(filepath.Dir(exe), "assets") {
		t.Fatalf("not beside the Go executable: %q %v", p, e)
	}
	p, e = artDirectory("", true)
	if e != nil || p != "" {
		t.Fatal("unrequested smoke must not discover art")
	}
	temp := t.TempDir()
	p, e = artDirectory(temp, true)
	if e != nil || !strings.EqualFold(filepath.Clean(p), filepath.Clean(temp)) {
		t.Fatalf("synthetic art %q: %v", p, e)
	}
	if _, e = artDirectory(os.TempDir(), true); e == nil {
		t.Fatal("must reject unrestricted temp root")
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModeGuards(t *testing.T) {
	for _, args := range [][]string{{"--play", "--demo"}, {"--self-test", "--play"}, {"--version", "--smoke"}, {"--capture", "out.png"}, {"--data-root", "C:/example", "--demo"}, {"--lang", "de"}, {"unexpected"}} {
		var b bytes.Buffer
		if err := run(args, &b, &b); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
func TestHelpAndVersionDoNotStartGame(t *testing.T) {
	for _, arg := range []string{"--version", "--help"} {
		var b bytes.Buffer
		if err := run([]string{arg}, &b, &b); err != nil || !strings.Contains(b.String(), title) {
			t.Fatalf("%s: %q %v", arg, b.String(), err)
		}
	}
}
func TestCaptureTargetNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "frame.png")
	if _, err := captureTarget(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("do not touch"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{p, "relative.png", filepath.Join(dir, "file.json"), filepath.Join(os.TempDir(), "top.png")} {
		if _, err := captureTarget(q); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
}
func TestFirstDay(t *testing.T) {
	var b bytes.Buffer
	if err := selfTest(&b); err != nil {
		t.Fatal(err)
	}
}

func TestClassicLaunchesRetired(t *testing.T) {
	for _, arg := range []string{"--demo", "--practice", "--recovery", "--smoke", "--review-local-scene", "--check-local-world", "--import-save"} {
		var out bytes.Buffer
		if err := run([]string{arg}, &out, &out); err == nil {
			t.Errorf("accepted %s", arg)
		}
	}
	var b bytes.Buffer
	if err := run([]string{"--help"}, &b, &b); err != nil || !strings.Contains(b.String(), "--river-preview") || strings.Contains(b.String(), "--demo") {
		t.Fatal(b.String(), err)
	}
}

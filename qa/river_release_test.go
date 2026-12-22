package qa_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRiverReleaseCLI(t *testing.T) {
	raw := os.Getenv("COZY_GO_QA_EXE")
	if raw == "" {
		t.Skip("set COZY_GO_QA_EXE to the River build")
	}
	exe, err := filepath.Abs(raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	for _, arg := range []string{"--help", "--demo", "--practice", "--recovery", "--smoke"} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		c := exec.CommandContext(ctx, exe, arg)
		c.Dir = dir
		output, err := c.CombinedOutput()
		cancel()
		if arg == "--help" {
			if err != nil || !strings.Contains(string(output), "--river-preview") {
				t.Fatal(arg, err, string(output))
			}
		} else if err == nil || !strings.Contains(string(output), "Classic has been retired") {
			t.Fatal(arg, err, string(output))
		}
	}
}

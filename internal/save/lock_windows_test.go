//go:build windows

package save

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsLeaseChild(t *testing.T) {
	base := os.Getenv("COZY_GO_DUMMY_LEASE_DIR")
	if base == "" {
		t.Skip("subprocess helper only")
	}
	store, err := OpenStore(base)
	if err != nil {
		t.Fatal(err)
	}
	r, err := store.root(true)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	unlock, err := acquireWriter(r)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	fmt.Fprintln(os.Stdout, "OWNED")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestWriterDeathReleasesLeaseForNextProcess(t *testing.T) {
	base := t.TempDir()
	store, e := OpenStore(base)
	if e != nil {
		t.Fatal(e)
	}
	state := loaded(t, 7)
	if e = store.Save(state); e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsLeaseChild$")
	cmd.Dir = base
	cmd.Env = append(os.Environ(), "COZY_GO_DUMMY_LEASE_DIR="+base)
	in, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	out, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if sc.Text() == "OWNED" {
				ready <- "OWNED"
				return
			}
		}
		ready <- "child exited"
	}()
	select {
	case text := <-ready:
		if text != "OWNED" {
			t.Fatal(text)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("lease child handshake timed out")
	}
	state.Coins++
	if e = store.Save(state); !errors.Is(e, ErrBusy) {
		t.Fatalf("changed file held by live child: %v", e)
	}
	snap, e := store.Load()
	if e != nil || snap.Coins == state.Coins {
		t.Fatal("reader should still see old revision")
	}
	// Only the freshly launched helper for this generated TEMP profile is terminated.
	if e = cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	_ = cmd.Wait()
	stop := time.Now().Add(5 * time.Second)
	for {
		e = store.Save(state)
		if !errors.Is(e, ErrBusy) || time.Now().After(stop) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e != nil {
		t.Fatalf("kernel did not release dead writer: %v", e)
	}
	snap, e = store.Load()
	if e != nil || snap.Coins != state.Coins {
		t.Fatal("save after writer death", e)
	}
}

func TestNeverReclaimAnUnmarkedLegacyLock(t *testing.T) {
	base := t.TempDir()
	store, _ := OpenStore(base)
	r, e := store.root(true)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	lock := filepath.Join(filepath.Dir(store.Path()), writerLock)
	if e = os.WriteFile(lock, nil, 0600); e != nil {
		t.Fatal(e)
	}
	if e = store.Save(loaded(t, 6)); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	if info, e := os.Stat(lock); e != nil || info.Size() != 0 {
		t.Fatal("legacy guard changed")
	}
}

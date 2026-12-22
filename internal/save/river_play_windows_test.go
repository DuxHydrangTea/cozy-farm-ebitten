package save

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
	"golang.org/x/sys/windows"
)

func TestRiverPlayDistinguishesWindowsSharingViolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := river.New()
	s.Coins = 107
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	locked, token, blocked := OpenRiverForPlay(path)
	if err := windows.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	if blocked == nil || locked != nil || token != (RiverRevision{}) || !strings.Contains(blocked.Error(), "đang được chương trình khác sử dụng") {
		t.Fatalf("expected distinct sharing diagnostic, got %v", blocked)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatal("busy open changed stored data", err)
	}
	got, _, err := OpenRiverForPlay(path)
	if err != nil || got.Coins != 107 {
		t.Fatal("same healthy file should open after lease clears", err)
	}
}

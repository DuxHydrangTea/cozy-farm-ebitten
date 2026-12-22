package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverManualSaveNoticeDoesNotExposeLocalPath(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "synthetic-absolute-path-marker")
	path := filepath.Join(folder, "unused-farm-slot.json")
	_, revision, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder, []byte("this is not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: r.New(), path: path, saveRevision: revision, mapOpen: true}
	checked := false
	write := func(path string, state *r.State) error {
		err := g.writeRiverObserved(path, state)
		var pe *os.PathError
		if !errors.As(err, &pe) || !strings.Contains(err.Error(), "synthetic-absolute-path-marker") {
			t.Fatalf("expected a real disk error containing the TEMP marker, got %T", err)
		}
		checked = true
		return err
	}
	_, stop, err := g.beginRiverSaveFrame(true, false, write)
	if err != nil || stop || !checked || !g.mapOpen || g.saveExit.open || !g.saveNotice.failed {
		t.Fatal("manual refusal did not preserve pause and current window")
	}
	if strings.Contains(g.saveNotice.text, "synthetic-absolute-path-marker") {
		t.Fatal("manual toast leaked a raw local path")
	}
	if old, err := os.ReadFile(folder); err != nil || string(old) != "this is not a directory" {
		t.Fatal("failed save overwrote blocker")
	}
	if g.saveRevision != revision {
		t.Fatal("failed save changed observed revision")
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if _, stop, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved); err != nil || stop || g.saveNotice.failed {
		t.Fatal("same revision could not retry successfully after resolving write failure")
	}
	if _, _, err := save.OpenRiverObserved(path); err != nil {
		t.Fatal("saved progress could not reopen")
	}
}

func TestRiverSaveNoticeUsesClosedSetOfRecoveryMessages(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reason  error
		message string
		sticky  bool
	}{
		{"busy", save.ErrBusy, "Bản lưu đang bận · Chờ rồi thử lưu lại", false},
		{"permission", fs.ErrPermission, "Không có quyền ghi · Kiểm tra quyền thư mục lưu", false},
		{"protected", save.ErrProtected, "Tệp lưu đang được bảo vệ · Không ghi đè", false},
		{"general", errors.New("synthetic device detail"), "Không ghi được · Tiến độ vẫn trong cửa sổ này", false},
		{"changed", save.ErrRiverSaveConflict, "Bản lưu đã đổi. Mở lại game để tiếp tục lưu.", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gp := &riverGame{s: r.New(), path: "only-test", mapOpen: true}
			_, _, _ = gp.beginRiverSaveFrame(true, false, func(string, *r.State) error {
				return fmt.Errorf("wrapped diagnostic: %w", &os.PathError{Op: "write", Path: "private-path-marker", Err: tc.reason})
			})
			if gp.saveNotice.text != tc.message || !gp.saveNotice.failed || gp.saveConflict != tc.sticky || gp.saveExit.open || !gp.mapOpen {
				t.Fatalf("unexpected failure state: %+v, sticky=%v", gp.saveNotice, gp.saveConflict)
			}
			if tc.sticky {
				_, _, _ = gp.beginRiverSaveFrame(true, false, func(string, *r.State) error { return errors.New("secondary failure") })
				if gp.saveNotice.text != tc.message {
					t.Fatal("secondary error hid the save conflict")
				}
			}
		})
	}
}

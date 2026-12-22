//go:build windows

package save

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/windows"
)

const winLeaseMarker = "CozyFarmGolang kernel lease v2\n"

// Keep the stable file name: removing it while a different process is opening
// it can split the namespace. An empty M1 lock is potentially active, so never
// reclaim it. The fixed marker also prevents older builds from racing this one.
func acquireWriter(r *os.Root) (func(), error) {
	return acquireWriterNamed(r, writerLock)
}

func acquireWriterNamed(r *os.Root, name string) (func(), error) {
	f, e := r.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e == nil {
		if _, e = f.WriteString(winLeaseMarker); e != nil {
			f.Close()
			return nil, e
		}
		if e = f.Sync(); e != nil {
			f.Close()
			return nil, e
		}
	} else if os.IsExist(e) {
		i, e := r.Lstat(name)
		if e != nil {
			return nil, e
		}
		if !i.Mode().IsRegular() {
			return nil, ErrProtected
		}
		if i.Size() == 0 {
			return nil, ErrBusy
		} // M1 lock or initializing writer
		if i.Size() != int64(len(winLeaseMarker)) {
			return nil, ErrProtected
		}
		f, e = r.OpenFile(name, os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		var b [len(winLeaseMarker)]byte
		if _, e = io.ReadFull(f, b[:]); e != nil || string(b[:]) != winLeaseMarker {
			f.Close()
			return nil, ErrProtected
		}
	} else {
		if errors.Is(e, windows.ERROR_SHARING_VIOLATION) {
			return nil, ErrBusy
		}
		return nil, e
	}
	// Lock just beyond the header, not its text: reading the marker remains possible.
	ov := &windows.Overlapped{Offset: uint32(len(winLeaseMarker))}
	h := windows.Handle(f.Fd())
	e = windows.LockFileEx(h, windows.LOCKFILE_FAIL_IMMEDIATELY|windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ov)
	if e != nil {
		f.Close()
		if errors.Is(e, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrBusy
		}
		return nil, e
	}
	return func() { _ = windows.UnlockFileEx(h, 0, 1, 0, ov); _ = f.Close() }, nil
}

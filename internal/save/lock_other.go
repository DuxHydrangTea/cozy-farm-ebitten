//go:build !windows

package save

import "os"

// Non-Windows targets currently keep the conservative exclusive-file lease.
// A crash can leave a stale marker; never clear one without operator action.
func acquireWriter(r *os.Root) (func(), error) {
	return acquireWriterNamed(r, writerLock)
}

func acquireWriterNamed(r *os.Root, name string) (func(), error) {
	lock, e := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		if os.IsExist(e) {
			return nil, ErrBusy
		}
		return nil, e
	}
	if e = lock.Close(); e != nil {
		_ = r.Remove(name)
		return nil, e
	}
	return func() { _ = r.Remove(name) }, nil
}

package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Inspect the original persisted version before any migration. Never
// overwrite a V11 primary with a downlevel writer. Any older observed
// primary needs an exact immutable independent archive.
func needLivestockBackup(raw []byte, nextVersion int) (bool, error) {
	if raw == nil {
		return false, nil
	}
	var v struct{ Version int }
	if err := json.Unmarshal(raw, &v); err != nil {
		if nextVersion >= preLivestockVersion {
			return false, fmt.Errorf("%w: invalid pre-livestock primary: %v", ErrProtected, err)
		}
		return false, nil
	}
	if v.Version >= preLivestockVersion {
		if nextVersion < v.Version {
			return false, fmt.Errorf("%w: livestock downgrade prohibited", ErrProtected)
		}
		return false, nil
	}
	if nextVersion < preLivestockVersion {
		return false, nil
	}
	if _, err := decodeRiver(raw); err != nil {
		return false, fmt.Errorf("%w: invalid pre-livestock primary: %v", ErrProtected, err)
	}
	return true, nil
}
func checkExactRiverBackup(root *os.Root, dst string, raw []byte) error {
	backup, err := readRiverAt(root, dst)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !bytes.Equal(backup, raw) {
		return fmt.Errorf("%w: migration backup %s differs from primary", ErrProtected, dst)
	}
	return nil
}
func writeExactRiverBackup(root *os.Root, dst string, raw []byte) error {
	f, err := root.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return checkExactRiverBackup(root, dst, raw)
	}
	if err != nil {
		return err
	}
	n, err := f.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = root.Remove(dst)
	}
	return err
}

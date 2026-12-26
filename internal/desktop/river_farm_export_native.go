//go:build !js

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func deliverFarmJPEG(data []byte, now time.Time) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads", "CozyFarm")
	path, err := writeFarmJPEGExclusive(dir, data, now)
	if err != nil {
		return "", err
	}
	return "Đã lưu: " + path, nil
}

// Create an exclusive name even if the exact same timestamp is requested
// concurrently. Leave no partially written image on ordinary write failure.
func writeFarmJPEGExclusive(dir string, data []byte, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	stem := strings.TrimSuffix(farmJPEGFilename(now), ".jpg")
	for i := 0; i < 1000; i++ {
		name := stem + ".jpg"
		if i > 0 {
			name = fmt.Sprintf("%s-%03d.jpg", stem, i)
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		n, err := f.Write(data)
		if err == nil && n != len(data) {
			err = fmt.Errorf("ghi ảnh chưa hoàn tất")
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", fmt.Errorf("không tạo được tên ảnh mới")
}

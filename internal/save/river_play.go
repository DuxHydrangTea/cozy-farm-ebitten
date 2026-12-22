package save

import (
	"errors"
	"io/fs"
	"os"

	"cozyfarm.local/golang/internal/world/river"
)

const riverDiagnosticBackupLimit int64 = 16 << 20

var errRiverBackupTooLarge = errors.New("River diagnostic backup is too large to check")

type riverPlayFailure uint8

const (
	riverPlayUnreadable riverPlayFailure = iota
	riverPlayMissing
	riverPlayInvalid
	riverPlayBusy
	riverPlayPermission
)

type riverPlayError struct {
	failure riverPlayFailure
	backup  string
	cause   error
}

func (e *riverPlayError) Error() string {
	reason := "Chưa đọc được save chính."
	switch e.failure {
	case riverPlayMissing:
		reason = "Thiếu tệp save chính."
	case riverPlayInvalid:
		reason = "Tệp save chính hỏng hoặc không hợp lệ."
	case riverPlayBusy:
		reason = "Tệp save chính đang được chương trình khác sử dụng.\nĐóng phiên đó nếu phù hợp rồi thử lại."
	case riverPlayPermission:
		reason = "Không có quyền đọc tệp save chính."
	}
	return reason + "\n" + e.backup + "\nKhông ghi hay khôi phục tệp nào.\nĐể chơi thử không dùng save, mở xem-thu.cmd hoặc chạy --river-preview."
}

func (e *riverPlayError) Unwrap() error { return e.cause }

// OpenRiverForPlay is the normal observed open, with concise diagnostics on
// failure. Diagnostics only read the pre-economy backup: they never replace
// the primary, create a new farm on error, or grant a write revision.
func OpenRiverForPlay(path string) (*river.State, RiverRevision, error) {
	return openRiverObserved(path, true)
}

func riverPlayReadFailure(err error) riverPlayFailure {
	switch {
	case errors.Is(err, ErrBusy) || isRiverSharingViolation(err):
		return riverPlayBusy
	case errors.Is(err, fs.ErrPermission):
		return riverPlayPermission
	case errors.Is(err, ErrProtected):
		return riverPlayInvalid
	default:
		return riverPlayUnreadable
	}
}

func failedRiverOpen(report bool, root *os.Root, name string, failure riverPlayFailure, cause error) (*river.State, RiverRevision, error) {
	if !report {
		return nil, RiverRevision{}, cause
	}
	return nil, RiverRevision{}, &riverPlayError{failure: failure, backup: inspectRiverPlayBackup(root, name), cause: cause}
}

func inspectRiverPlayBackup(root *os.Root, name string) string {
	if root == nil {
		return "Chưa kiểm tra được bản sao trước nâng cấp."
	}
	data, err := readRiverAtLimited(root, name+riverLegacySuffix, riverDiagnosticBackupLimit)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "Không có bản sao trước nâng cấp."
	case errors.Is(err, ErrProtected):
		return "Bản sao trước nâng cấp có nhưng không hợp lệ."
	case err != nil:
		return "Chưa kiểm tra được bản sao trước nâng cấp."
	}
	if _, err = decodeRiver(data); err != nil {
		return "Bản sao trước nâng cấp có nhưng không hợp lệ."
	}
	return "Đã kiểm tra: bản sao trước nâng cấp đọc được."
}

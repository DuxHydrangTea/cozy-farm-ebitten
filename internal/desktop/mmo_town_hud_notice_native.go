//go:build !js

package desktop

import "time"

const mmoTownNoticeDuration = 5 * time.Second

// A presentation-only notice; expiry does not clear the shared error or
// receipt state. Remember expired text so Draw/another frame cannot rearm it.
// A new operation clears g.notice while pending, allowing an identical later
// result to display again. Never hide exact retry priority.
type mmoTownHUDNotice struct {
	observed, text string
	until          time.Time
}

func (n *mmoTownHUDNotice) observe(now time.Time, town bool, message string) {
	if !town {
		*n = mmoTownHUDNotice{}
		return
	}
	if message != n.observed {
		n.observed = message
		n.text = message
		n.until = now.Add(mmoTownNoticeDuration)
	}
	n.expire(now)
}
func (n *mmoTownHUDNotice) expire(now time.Time) {
	if n.text != "" && !now.Before(n.until) {
		n.text = ""
	}
}
func (n mmoTownHUDNotice) status(bound, busy, retry bool) string {
	if retry {
		return "Đang xác minh lệnh cũ"
	}
	if busy {
		return "Đang chờ xác nhận server…"
	}
	if n.text != "" {
		return n.text
	}
	if bound {
		return "E: giao dịch / tương tác"
	}
	return "Cửa hàng chờ server"
}

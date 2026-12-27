package townclient

import (
	"errors"
	"sort"
)

var ErrChannels = errors.New("invalid channel list")
var ErrChannelUnavailable = errors.New("channel unavailable")

type Channel struct {
	ID               string
	Online, Capacity int
}

// Selector is a pure control state. The UI calls BeginJoin, then sends the
// returned target/epoch to its transport. CompleteJoin ignores stale
// transport callbacks; it never fabricates an occupancy count.
type Selector struct {
	listError                 bool
	channels                  []Channel
	pending, current, message string
	epoch                     uint64
}

func (s *Selector) SetChannels(channels []Channel) error {
	if len(channels) > 256 {
		return ErrChannels
	}
	seen := map[string]bool{}
	next := append([]Channel(nil), channels...)
	for _, c := range next {
		if !validText(c.ID, maxIDBytes) || seen[c.ID] || c.Capacity != Capacity || c.Online < 0 || c.Online > c.Capacity {
			return ErrChannels
		}
		seen[c.ID] = true
	}
	sort.Slice(next, func(i, j int) bool { return next[i].ID < next[j].ID })
	s.channels = next
	if s.listError {
		s.listError = false
		s.message = ""
	}
	return nil
}

// ListFailed records a transport error without pretending the last list was refreshed.
func (s *Selector) ListFailed(code string) { s.listError = true; s.message = code }
func (s *Selector) Channels() []Channel    { return append([]Channel(nil), s.channels...) }
func (s *Selector) Pending() string        { return s.pending }
func (s *Selector) Current() string        { return s.current }
func (s *Selector) Message() string        { return s.message }
func (s *Selector) BeginJoin(id string) (uint64, error) {
	if s.pending != "" || s.current == id {
		return 0, ErrChannelUnavailable
	}
	for _, c := range s.channels {
		if c.ID == id && c.Online < c.Capacity {
			s.epoch++
			s.pending = id
			s.listError = false
			s.message = ""
			return s.epoch, nil
		}
	}
	return 0, ErrChannelUnavailable
}
func (s *Selector) CompleteJoin(epoch uint64, id, errorCode string) bool {
	if s.pending == "" || id != s.pending || epoch != s.epoch {
		return false
	}
	s.pending = ""
	s.listError = false
	if errorCode == "" {
		s.current = id
		s.message = ""
	} else {
		s.message = errorCode
	}
	return true
}

// Disconnect invalidates outstanding promises and abandons the old room.
// A fresh join/snapshot is required after reconnect.
func (s *Selector) Disconnect() {
	s.epoch++
	s.pending = ""
	s.current = ""
	s.listError = false
	s.message = "DISCONNECTED"
}

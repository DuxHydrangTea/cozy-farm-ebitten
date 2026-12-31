//go:build !js

package desktop

import "time"

// Local scheduling only. Never substitute these clocks for server timestamps
// or transport timeouts. Zero values sample the monotonic clock at each use.
type mmoTimeSource func() time.Time

func (read mmoTimeSource) now() time.Time {
	if read != nil {
		return read()
	}
	return time.Now()
}

type mmoClocks struct {
	input, visual, retry mmoTimeSource
}

func (g *mmoPlayerController) fishingRetryExpired() bool {
	r := &g.fishing.statusRetry
	return r.failures != 0 && !g.clock.retry.now().Before(r.deadline)
}

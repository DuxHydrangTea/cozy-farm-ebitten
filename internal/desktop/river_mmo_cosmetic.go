package desktop

import (
	"time"

	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Update-thread owned, cosmetic-only clock. Accepted server timestamps anchor
// phase; time.Now's monotonic component advances it without touching State,
// simulation, XP, action reach, input messages or server time.
type riverMMOCosmeticClock struct {
	account, farm string
	observed      time.Time
	base, local   time.Time
	sample, last  time.Time
	running       bool
	hiveOwner     *r.State
	cursor        *realtime.Cursor
}

func (c *riverMMOCosmeticClock) sameOwner(account, farm string) bool {
	return account != "" && farm != "" && c.account == account && c.farm == farm
}

func (c *riverMMOCosmeticClock) advance(server, now time.Time, active bool) {
	if !active || server.IsZero() || now.IsZero() || (!c.observed.IsZero() && server.Before(c.observed)) {
		c.running = false
		return
	}
	if !c.last.IsZero() && now.Before(c.last) {
		c.running = false
		return
	}
	if !c.running {
		c.base, c.local = server, now
		// A pause with no new observation resumes the previous phase, not
		// a catch-up burst to the end of an unobserved interval.
		if server.Equal(c.observed) && c.sample.After(c.base) {
			c.base = c.sample
		}
		c.observed = server
		c.running = true
	} else if server.After(c.observed) {
		c.observed, c.base, c.local = server, server, now
	}
	candidate := c.base.Add(now.Sub(c.local))
	// A later response may arrive behind the locally projected phase.
	// Hold instead of walking animals backwards, then continue at 1:1.
	if c.sample.IsZero() || candidate.After(c.sample) {
		c.sample = candidate
	}
	c.last = now
}

// Called once per mmoShell.Update after polling authoritative responses,
// including early-return paths. active is false while hidden/unfocused or
// recovering; farmScene is false in town/interior/map. No Draw-time clock
// reads, no extra requests, no offline Update/stepRiver.
func (g *riverGame) updateMMOCosmetic(account, farm string, serverTime, now time.Time, frame int, active, farmScene bool, focus ...world.Vec) {
	c := &g.realtimeSession.mmoCosmetic
	if !c.sameOwner(account, farm) {
		*c = riverMMOCosmeticClock{account: account, farm: farm}
		g.hiveBees.settle()
		g.hiveBeeSources = g.hiveBeeSources[:0]
		g.clientLivestock.resetAll(account, farm)
	}
	if account == "" || farm == "" || g.s == nil || g.s.Realtime == nil ||
		serverTime.IsZero() || serverTime.Before(time.Unix(g.s.Realtime.AppliedUnix, 0)) {
		active = false
	}
	c.advance(serverTime, now, active)
	if active && c.running {
		c.cursor = g.s.Realtime
	}
	if !active || !c.running || !farmScene || g.s.InTown() || g.s.InInterior() {
		g.hiveBees.settle()
		g.clientLivestock.settle()
		c.hiveOwner = nil
		return
	}
	reduced := g.treeReduced()
	g.clientLivestock.update(account, farm, g.s, now, true, true, reduced)
	if c.hiveOwner != g.s {
		// Reuse slots only within the same verified account/farm. A new
		// snapshot refreshes source geometry and the crop index; the existing
		// merge retains only identical hive IDs/anchors and active bee slots.
		if c.hiveOwner != nil && g.hiveBees.owner == c.hiveOwner {
			g.hiveBees.owner = g.s
			g.hiveBees.indexed = false
		}
		c.hiveOwner = g.s
		g.collectRiverHiveBeeSources()
	}
	position := g.s.Player
	if len(focus) == 1 && hiveBeeFinite(focus[0]) {
		position = focus[0]
	}
	g.hiveBees.mmoProjection = true
	g.hiveBees.updateAt(g.s, frame, g.hiveBeeSources, reduced, position)
}

// Seconds since the accepted cursor's logical minute began, deliberately
// not modulo 60. Local visuals continue across a minute even when a movement
// gesture preempts the idle FarmView GET.
func (g *riverGame) mmoCosmeticSecond() (float64, bool) {
	c := &g.realtimeSession.mmoCosmetic
	if g.s == nil || g.s.Realtime == nil || c.sample.IsZero() || c.cursor != g.s.Realtime {
		return 0, false
	}
	cursor := g.s.Realtime.AppliedUnix
	start := time.Unix(cursor-cursor%60, 0)
	return min(float64(r.Day*60), max(0., c.sample.Sub(start).Seconds())), true
}

func (g *riverGame) townCosmeticPoseTime() r.TownPoseTime {
	if second, ok := g.mmoCosmeticSecond(); ok {
		return r.RealtimeTownCosmeticPoseTime(second)
	}
	return g.townPoseTime()
}

func (g *riverGame) mmoCosmeticLoopTick(fallback int) int {
	c := &g.realtimeSession.mmoCosmetic
	if g.s == nil || c.cursor != g.s.Realtime || c.sample.IsZero() {
		return fallback
	}
	// A day is safely representable even on 32-bit builds; optional loops
	// are render-only. Journal-related fixture clocks keep their old phase.
	return int(c.sample.Unix()%86400)*60 + c.sample.Nanosecond()/16666667
}

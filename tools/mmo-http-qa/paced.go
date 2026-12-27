package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Separate finite scheduling probe. Default load and contract semantics are
// deliberately unchanged. This is not a sustained rate or WebSocket test.
type PacedReport struct {
	ScheduledCommands, DispatchedCommands, CompletedCommands               int
	ScheduledCommandsPerSecond                                             int
	PlannedDispatchSpanSeconds, DispatchSpanSeconds, CompletionSpanSeconds float64
	ObservedDispatchCommandsPerSecond, ObservedCompletionCommandsPerSecond float64
	PollIntervalSeconds                                                    float64
	Polls                                                                  int
	SkippedCommands, StaleCommands                                         int
	QueueDelay                                                             Metric
	HTTPStatusCounts                                                       map[string]int
	ErrorCounts                                                            map[string]int
	// Each entry identifies only synthetic account index, never credentials.
	Commands []PacedCommand
}
type PacedCommand struct {
	Client                    int
	ScheduledMS               float64
	DispatchedMS, CompletedMS *float64
	HTTPStatus                int
	Outcome                   string
}

func (c Config) validatePaced() error {
	if c.PacedCommandRate == 0 {
		if c.PacedFarmGETInterval != 0 {
			return errors.New("paced farm polling requires paced command rate")
		}
		return nil
	}
	if c.PacedCommandRate != 10 && c.PacedCommandRate != 20 && c.PacedCommandRate != 50 {
		return errors.New("paced command rate must be 10, 20 or 50")
	}
	if c.Clients != 100 || c.Rounds != 1 || c.CommandType != "sow" {
		return errors.New("paced mode requires 100 fresh load accounts, one round and explicit sow")
	}
	if c.PacedFarmGETInterval != 0 && (c.PacedFarmGETInterval < time.Second || c.PacedFarmGETInterval > time.Minute) {
		return errors.New("paced farm polling gap must be 0 or 1s..1m")
	}
	return nil
}

type pacedAccountResult struct {
	command  PacedCommand
	samples  []Sample
	status   map[string]int
	errors   map[string]int
	failures []string
	obs      *revisionObservation
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
func waitUntil(ctx context.Context, when time.Time) bool {
	if ctx.Err() != nil {
		return false
	}
	if delay := time.Until(when); delay > 0 {
		t := time.NewTimer(delay)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
	}
	return ctx.Err() == nil
}

// The scheduled slots are a target, not an entitlement to spend late
// reservations. This gate prevents completed preflight reads from bunching POST
// starts after delays. It holds a lock only while claiming one current slot,
// never during an HTTP request.
type pacedPostGate struct {
	mu     sync.Mutex
	next   time.Time
	period time.Duration
}

func (g *pacedPostGate) claim(ctx context.Context) (time.Time, bool) {
	for {
		g.mu.Lock()
		if ctx.Err() != nil {
			g.mu.Unlock()
			return time.Time{}, false
		}
		now := time.Now()
		if !now.Before(g.next) {
			g.next = now.Add(g.period)
			g.mu.Unlock()
			return now, true
		}
		next := g.next
		g.mu.Unlock()
		if !waitUntil(ctx, next) {
			return time.Time{}, false
		}
	}
}

func (c *Client) pacedAccount(ctx context.Context, i int, a Account, start, scheduled, end time.Time, gate *pacedPostGate) (out pacedAccountResult) {
	out.command = PacedCommand{Client: i, ScheduledMS: ms(scheduled.Sub(start)), Outcome: "skipped"}
	out.status = map[string]int{}
	out.errors = map[string]int{}
	var initial, last, commands uint64
	have := false
	record := func(kind string, r Response, e error) {
		out.samples = append(out.samples, Sample{kind, r.Dur, e != nil})
		out.status[kind+" "+strconv.Itoa(r.Status)]++
		if e != nil {
			label := kind + " validation_or_body"
			if r.Status == 0 {
				label = kind + " transport_or_cancel"
			} else if !success(r) {
				label = kind + " HTTP " + strconv.Itoa(r.Status)
			}
			out.errors[label]++
			out.failures = append(out.failures, fmt.Sprintf("client %d %s: %v", i, kind, e))
		}
	}
	read := func(kind string) (Farm, error) {
		f, r, e := c.farm(ctx, a)
		if e == nil {
			if have && f.Revision < last {
				e = errors.New("farm revision regressed")
			} else {
				if !have {
					initial = f.Revision
					have = true
				}
				last = f.Revision
			}
		}
		record(kind, r, e)
		return f, e
	}
	defer func() {
		if out.command.Outcome == "skipped" {
			out.errors["scheduled command skipped"]++
			if len(out.failures) == 0 {
				out.failures = append(out.failures, fmt.Sprintf("client %d scheduled command not dispatched", i))
			}
		}
		if have && last >= initial && last-initial >= commands {
			out.obs = &revisionObservation{initial, last, commands}
		}
	}()
	// Stagger poll phase over accounts. No catch-up burst: a slow read
	// schedules the next poll at least one interval after it completes.
	interval := c.cfg.PacedFarmGETInterval
	next := end
	if interval > 0 {
		next = start.Add(time.Duration(i) * interval / time.Duration(c.cfg.Clients))
	}
	pollUntil := func(until time.Time) bool {
		for interval > 0 && next.Before(until) {
			if !waitUntil(ctx, next) {
				return false
			}
			if !time.Now().Before(until) {
				break
			}
			if _, e := read("GET /farm poll"); e != nil {
				return false
			}
			next = time.Now().Add(interval)
		}
		return waitUntil(ctx, until)
	}
	if !pollUntil(scheduled) {
		return out
	}
	// Fresh read immediately before one command, serialized with poll GETs.
	// A minute crossing between this and POST may still cause a stale revision;
	// that is a measured failure, never silently retried.
	before, e := read("GET /farm preflight")
	if e != nil || ctx.Err() != nil {
		return out
	}
	body := commandBody(reqID(), before.Revision, c.cfg.CommandType, c.cfg.Payload)
	dispatch, ok := gate.claim(ctx)
	if !ok {
		return out
	}
	d := ms(dispatch.Sub(start))
	out.command.DispatchedMS = &d
	r, e := c.post(ctx, a, body)
	f := ms(time.Since(start))
	out.command.CompletedMS = &f
	out.command.HTTPStatus = r.Status
	if e == nil {
		e = c.checkCommit(r, before.Revision)
	}
	record("POST command", r, e)
	if e != nil {
		out.command.Outcome = "error"
		if c.expectError(r, c.cfg.StaleStatus, c.cfg.StaleCode) == nil {
			out.command.Outcome = "stale"
		}
		return out
	}
	commands++
	out.command.Outcome = "acknowledged"
	after, e := read("GET /farm verify")
	if e != nil {
		return out
	}
	if after.Revision < before.Revision+1 {
		out.failures = append(out.failures, fmt.Sprintf("client %d durable revision predates receipt", i))
		out.errors["GET /farm verify revision"]++
		out.samples[len(out.samples)-1].Failed = true
		return out
	}
	out.command.Outcome = "verified"
	if interval > 0 {
		next = time.Now().Add(interval)
		if !pollUntil(end) && ctx.Err() != nil {
			out.errors["poll window canceled"]++
			out.failures = append(out.failures, fmt.Sprintf("client %d poll window canceled", i))
		}
	}
	return out
}
func (c *Client) pacedLoad(ctx context.Context, accounts []Account) (Report, error) {
	if len(accounts) != 100 {
		return Report{}, errors.New("paced probe requires exactly 100 load accounts")
	}
	period := time.Second / time.Duration(c.cfg.PacedCommandRate)
	span := time.Duration(len(accounts)-1) * period
	ctx, cancel := context.WithTimeout(ctx, span+3*c.cfg.Timeout+time.Second)
	defer cancel()
	p := &PacedReport{ScheduledCommands: len(accounts), ScheduledCommandsPerSecond: c.cfg.PacedCommandRate, PlannedDispatchSpanSeconds: span.Seconds(), PollIntervalSeconds: c.cfg.PacedFarmGETInterval.Seconds(), HTTPStatusCounts: map[string]int{}, ErrorCounts: map[string]int{}, Commands: make([]PacedCommand, len(accounts))}
	report := Report{Mode: "loopback finite paced sow; not sustained; possible sync writes", Clients: len(accounts), Rounds: 1, Paced: p, ExpectedCommandSamples: len(accounts), CommandP95TargetMS: 150}
	out := make([]pacedAccountResult, len(accounts))
	start := time.Now()
	gate := &pacedPostGate{period: period}
	end := start.Add(span + period)
	var wg sync.WaitGroup
	for i, a := range accounts {
		wg.Add(1)
		go func(i int, a Account) {
			defer wg.Done()
			out[i] = c.pacedAccount(ctx, i, a, start, start.Add(time.Duration(i)*period), end, gate)
		}(i, a)
	}
	wg.Wait()
	report.LoadSeconds = time.Since(start).Seconds()
	var all, queue []Sample
	var firstDispatch, lastDispatch, firstComplete, lastComplete float64
	for i, o := range out {
		p.Commands[i] = o.command
		all = append(all, o.samples...)
		report.Failures = append(report.Failures, o.failures...)
		for k, v := range o.status {
			p.HTTPStatusCounts[k] += v
		}
		for k, v := range o.errors {
			p.ErrorCounts[k] += v
		}
		if o.command.DispatchedMS == nil {
			p.SkippedCommands++
		} else {
			d := *o.command.DispatchedMS
			if p.DispatchedCommands == 0 || d < firstDispatch {
				firstDispatch = d
			}
			if p.DispatchedCommands == 0 || d > lastDispatch {
				lastDispatch = d
			}
			p.DispatchedCommands++
			queue = append(queue, Sample{"scheduled to actual POST dispatch", time.Duration((d - o.command.ScheduledMS) * float64(time.Millisecond)), false})
		}
		if o.command.CompletedMS != nil {
			f := *o.command.CompletedMS
			if p.CompletedCommands == 0 || f < firstComplete {
				firstComplete = f
			}
			if p.CompletedCommands == 0 || f > lastComplete {
				lastComplete = f
			}
			p.CompletedCommands++
		}
		if o.command.Outcome == "stale" {
			p.StaleCommands++
		}
		if o.command.Outcome == "verified" {
			report.SuccessfulCommands++
		}
		if o.obs != nil {
			delta := o.obs.final - o.obs.initial
			syncDelta := delta - o.obs.commands
			report.RevisionObservedAccounts++
			if delta > 0 {
				report.RevisionChangedAccounts++
			}
			if syncDelta > 0 {
				report.PossibleSyncChangedAccounts++
			}
			report.ObservedRevisionDeltaMax = max(report.ObservedRevisionDeltaMax, delta)
			report.PossibleSyncDeltaMax = max(report.PossibleSyncDeltaMax, syncDelta)
			if math.MaxUint64-report.ObservedRevisionDeltaSum < delta || math.MaxUint64-report.PossibleSyncDeltaSum < syncDelta {
				report.Failures = append(report.Failures, "revision aggregate overflow")
			} else {
				report.ObservedRevisionDeltaSum += delta
				report.PossibleSyncDeltaSum += syncDelta
				report.ObservedCommandWrites += o.obs.commands
			}
		}
	}
	for _, s := range all {
		if s.Failed {
			report.Errors++
		}
		if s.Kind == "GET /farm poll" {
			p.Polls++
		}
	}
	report.Requests = len(all)
	report.ExpectedRequests = 3*len(accounts) + p.Polls // optional reads are event-dependent
	report.RequestsPerSecond = float64(report.Requests) / report.LoadSeconds
	report.SuccessfulRequestsPerSecond = float64(report.Requests-report.Errors) / report.LoadSeconds
	report.CommandsPerSecond = float64(report.SuccessfulCommands) / report.LoadSeconds
	report.Metrics = summarize(all)
	if len(queue) > 0 {
		p.QueueDelay = summarize(queue)[0]
	}
	p.DispatchSpanSeconds = (lastDispatch - firstDispatch) / 1000
	p.CompletionSpanSeconds = (lastComplete - firstComplete) / 1000
	// N-1 intervals between N observed events, not N / a zero-width burst.
	if p.DispatchSpanSeconds > 0 {
		p.ObservedDispatchCommandsPerSecond = float64(p.DispatchedCommands-1) / p.DispatchSpanSeconds
	}
	if p.CompletionSpanSeconds > 0 {
		p.ObservedCompletionCommandsPerSecond = float64(p.CompletedCommands-1) / p.CompletionSpanSeconds
	}
	sort.Strings(report.Failures)
	report.MetricsComplete = report.Errors == 0 && len(report.Failures) == 0 && p.DispatchedCommands == len(accounts) && p.CompletedCommands == len(accounts) && report.SuccessfulCommands == len(accounts) && report.RevisionObservedAccounts == len(accounts) && report.Requests == report.ExpectedRequests
	if report.MetricsComplete {
		for _, m := range report.Metrics {
			if m.Kind == "POST command" {
				ok := m.P95MS < 150
				report.CommandP95TargetMet = &ok
			}
		}
		return report, nil
	}
	return report, errors.New("paced load incomplete or failed; metrics diagnostic only")
}

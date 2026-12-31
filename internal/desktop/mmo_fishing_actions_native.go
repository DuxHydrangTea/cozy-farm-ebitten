//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"time"
)

func (g *mmoShell) fishIntent(action string, cast uint64, confirm bool) bool {
	id, err := auth.GenerateUUID()
	if err != nil {
		return false
	}
	rev := g.loaded.Farm.Revision
	if action == "start" {
		q := protocol.FishingStartRequest{RequestID: id, ExpectedRevision: rev, Mode: g.fishing.mode}
		return g.sendFishingIntent(mmoFishingIntent{start: &q}, false)
	}
	q := protocol.FishingActionRequest{RequestID: id, ExpectedRevision: rev, Action: action, CastID: cast, Confirm: confirm}
	return g.sendFishingIntent(mmoFishingIntent{action: &q}, false)
}
func (g *mmoShell) fishRuntimeAction(kind string, down bool) bool {
	f := &g.fishing
	if g.pending != nil || f.handle == nil {
		return false
	}
	api, ok := g.api.(client.FishingAPI)
	if !ok {
		return false
	}
	baseAPI := g.api
	a := g.auth
	q := f.scope
	h := *f.handle
	base, mode := f.startRevision, f.mode
	prior := f.view
	if kind != "close" && (f.closeRequested || g.inputFocusBlocked || !g.fishingLive(q)) {
		return false
	}
	if kind != "close" && g.fishingRetryExpired() {
		f.statusRetry = mmoFishingStatusRetry{}
		f.closeRequested = true
		return false
	}
	statusKey := mmoFishingStatusKey{scope: q, handle: h, base: base, mode: mode}
	var statusDeadline time.Time
	if kind == "status" && f.statusRetry.failures != 0 {
		retry := f.statusRetry
		now := g.clock.retry.now()
		if retry.key != statusKey || !now.Before(retry.deadline) || retry.failures >= mmoFishStatusMaxAttempts {
			f.statusRetry = mmoFishingStatusRetry{}
			f.closeRequested = true
			return false
		}
		if now.Before(retry.due) {
			return false
		}
		statusDeadline = retry.deadline
	}
	seq := f.nextSeq
	if kind == "input" {
		if down && f.statusRetry.failures != 0 {
			return false
		}
		if seq >= 1<<63-1 {
			return false
		}
		seq++
		f.nextSeq = seq
	}
	g.start(func(ctx context.Context) mmoResult {
		out := &mmoFishingResult{kind: kind, owner: q.owner, original: a, origin: baseAPI, scope: q, down: down}
		switch kind {
		case "input":
			out.accepted, out.err = api.FishingInput(ctx, a.AccessToken, q.lease, protocol.FishingInputRequest{StartRequestID: h.StartRequestID, Generation: h.Generation, Seq: seq, Down: down})
		case "status":
			out.statusKey = statusKey
			query := ctx
			var cancel context.CancelFunc
			if !statusDeadline.IsZero() {
				query, cancel = context.WithDeadline(ctx, statusDeadline)
			}
			out.status, out.err = api.FishingStatus(query, a.AccessToken, q.lease, h, base, mode, prior)
			if cancel != nil {
				cancel()
			}
			// Error envelopes cannot create a receipt, view or reward.
			if out.err == nil && ((out.status.View == nil) == (out.status.Receipt == nil)) {
				out.err = client.ErrResponse
			}
			if out.err == nil && out.status.Receipt != nil {
				out.receipt = out.status.Receipt
				fishReadResult(ctx, out, baseAPI, a)
			}
		case "close":
			out.handle = &h
			out.err = out.closeReturnedHandle()
			out.handle = nil
			fishReadResult(ctx, out, baseAPI, a)
		}
		return out
	})
	return true
}

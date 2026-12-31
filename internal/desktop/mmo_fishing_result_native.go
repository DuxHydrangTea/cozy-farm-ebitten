//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/client"
	"reflect"
	"time"
)

func (g *mmoShell) fishInstall(out *mmoFishingResult) bool {
	if !out.read {
		return true
	}
	if out.auth.AccessToken == "" || out.auth.Account != g.auth.Account || out.auth.FarmID != g.auth.FarmID {
		g.resetSession()
		g.notify(msgFishingExpired)
		return false
	}
	if out.auth.AccessToken != g.auth.AccessToken {
		g.invalidateMMOModeAuth()
		g.auth = out.auth
		g.fishing.closeRequested = true
	}
	if out.readErr != nil || out.state == nil || out.loaded.Profile.Account != g.auth.Account || out.loaded.Profile.FarmID != g.auth.FarmID || out.loaded.Farm.FarmID != g.auth.FarmID || out.loaded.Farm.Revision < max(g.lastRevision, g.acknowledgedFloor[out.owner]) {
		g.hideMMOPreview()
		if g.indoor.mode != "" {
			g.recoverIndoorView()
		} else if g.town.mode != "" {
			g.recoverTownCommandView()
		} else {
			g.closeFarmMovement()
		}
		return false
	}
	return g.installMMOSnapshot(out.loaded, out.state)
}
func sameFishingOrigin(a, b client.API) bool {
	if a == nil || b == nil {
		return false
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	return va.Type() == vb.Type() && va.Comparable() && vb.Comparable() && a == b
}
func (g *mmoShell) discardLateFishingStart(out *mmoFishingResult) {
	api := out.origin
	q, a, owner := out.scope, out.original, out.owner
	h := *out.handle
	g.fishing.handle = nil
	g.fishing.view = nil
	g.fishing.closeRequested = true
	g.start(func(ctx context.Context) mmoResult {
		v := &mmoFishingResult{kind: "close", owner: owner, original: a, origin: api, scope: q, handle: &h}
		v.err = v.closeReturnedHandle()
		v.handle = nil
		fishReadExactOwned(ctx, api, a, v)
		return v
	})
}
func (g *mmoShell) finishFishing(out *mmoFishingResult) {
	if out == nil {
		return
	}
	if g.commandOwner() != out.owner || g.auth != out.original || out.origin != nil && !sameFishingOrigin(g.api, out.origin) {
		if out.handle != nil {
			go out.closeReturnedHandle()
		}
		if out.origin != nil && !sameFishingOrigin(g.api, out.origin) && g.auth == out.original && g.commandOwner() == out.owner {
			// Endpoint was replaced while this worker held the old auth.
			// Neither its read nor its old credentials are valid here.
			g.resetSession()
			g.notify(msgFishingChanged)
		}
		return
	}
	f := &g.fishing
	if out.receipt != nil {
		g.acknowledge(out.owner, out.receipt.Revision)
	}
	if out.kind == "intent" {
		canceled := f.closeRequested || g.inputFocusBlocked || (f.cancelFresh != nil && f.cancelFresh.Load())
		f.cancelFresh = nil
		if out.receipt != nil || fishingTerminal(out.err) && !out.noPost || out.noPost && !out.replay {
			delete(g.fishingRecovery, out.owner)
		}
		if out.handle != nil && (canceled || f.scope != out.scope || !g.fishingLive(out.scope)) {
			// UI may observe cancellation after the worker's last check.
			// Close the exact returned handle without exposing/arming it.
			g.discardLateFishingStart(out)
			return
		}
		if out.startDiscarded {
			ok := g.fishInstall(out)
			g.fishing = mmoFishingRuntime{}
			g.inputFocusBlocked = true
			g.town.requireNeutral = true
			if ok && out.startCloseErr == nil {
				g.notify(msgFishingClosed)
			} else if ok {
				g.notify(msgFishingRead)
			} else if g.auth.AccessToken != "" {
				if out.startCloseErr != nil {
					g.notify(msgFishingClosePending)
				} else {
					g.notify(msgFishingVerify)
				}
			}
			return
		}
		if !g.fishInstall(out) {
			if out.handle != nil {
				go out.closeReturnedHandle()
			}
			g.fishing = mmoFishingRuntime{}
			return
		}
		if out.handle != nil {
			if g.auth != out.original || !g.fishingLive(out.scope) {
				g.discardLateFishingStart(out)
				return
			}
			f.handle = out.handle
			f.startRevision = out.receipt.Revision - 1
			f.view = nil
			f.nextSeq = 0
			f.neutral = false
			f.held = false
			f.sentDown = false
			f.pressQueued = time.Time{}
			f.statusRelease = false
			f.mouseArmed = false
			f.nextStatus = time.Time{}
			f.statusRetry = mmoFishingStatusRetry{}
			f.message = "Chờ cá cắn · thả Space trước khi kéo"
			f.confirm = ""
			return
		}
		f.confirm = ""
		if _, pending := g.fishingRecovery[out.owner]; pending {
			f.message = "Chưa xác nhận lệnh. Đang tự xác minh receipt; không thả câu mới."
			return
		}
		if out.err != nil {
			f.message = "Server chưa chấp nhận thao tác. Chọn lại sau khi đồng bộ."
		} else {
			f.message = "Đã đồng bộ kết quả câu cá."
		}
		if q, _, ok := g.fishingScopeFresh(); ok {
			f.scope = q
		} else {
			f.closeRequested = true
		}
		return
	}
	if out.kind == "input" {
		if out.err != nil || !out.accepted {
			f.closeRequested = true
		} else {
			f.sentDown = out.down
			if !out.down {
				f.statusRelease = false
			}
		}
		return
	}
	if out.kind == "status" {
		current := f.handle != nil && out.statusKey == (mmoFishingStatusKey{scope: f.scope, handle: *f.handle, base: f.startRevision, mode: f.mode})
		if out.err != nil {
			// Only read-only status rejection with an exact recognized
			// transient code is eligible; never retry input/start/close.
			now := g.clock.retry.now()
			retry := f.statusRetry
			if current && f.open && !f.closeRequested && !g.inputFocusBlocked && g.fishingLive(f.scope) && fishingStatusTransient(out.err) {
				if retry.failures == 0 {
					retry = mmoFishingStatusRetry{key: out.statusKey, deadline: now.Add(mmoFishStatusRetryWindow)}
				}
				retry.failures++
				retry.due = now.Add(mmoFishStatusRetryDelay)
				if retry.key == out.statusKey && retry.failures < mmoFishStatusMaxAttempts && retry.due.Before(retry.deadline) {
					f.statusRetry = retry
					f.nextStatus = retry.due
					// A queued press before a rejected status is not a
					// new physical edge. Keep genuine held/release state.
					f.pressQueued = time.Time{}
					if f.held && !f.sentDown {
						f.neutral = false
					}
					if !f.held && f.sentDown {
						f.statusRelease = true
					}
					return
				}
			}
			f.statusRetry = mmoFishingStatusRetry{}
			f.closeRequested = true
			return
		}
		f.statusRetry = mmoFishingStatusRetry{}
		if !current {
			// Never display a stale view or rearm a replaced handle.
			// A genuine landed receipt still supplied its floor above.
			f.closeRequested = true
			if out.receipt != nil {
				g.fishInstall(out)
			}
			return
		}
		if out.status.View != nil {
			f.view = out.status.View
			return
		}
		f.handle = nil
		f.view = nil
		if !g.fishInstall(out) {
			g.fishing = mmoFishingRuntime{}
			return
		}
		f.message = "Server đã xác nhận cá. Thu hoặc thả trên bản lưu mới."
		f.neutral = false
		f.held = false
		f.sentDown = false
		f.statusRelease = false
		if q, _, ok := g.fishingScopeFresh(); ok {
			f.scope = q
		} else {
			f.closeRequested = true
		}
		return
	}
	if out.kind == "close" {
		f.handle = nil
		f.view = nil
		ok := g.fishInstall(out)
		g.fishing = mmoFishingRuntime{}
		g.inputFocusBlocked = true
		g.town.requireNeutral = true
		if ok && out.err == nil {
			g.notify(msgFishingSynced)
		} else if ok {
			g.notify(msgFishingNoReward)
		} else if g.auth.AccessToken != "" {
			if out.err != nil {
				g.notify(msgFishingClosePending)
			} else {
				g.notify(msgVerifyResult)
			}
		}
	}
}

var mmoFishActionBox = box{730, 285, 185, 40}
var mmoFishCloseBox = box{365, 285, 165, 40}

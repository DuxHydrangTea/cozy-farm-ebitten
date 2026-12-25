package desktop

import r "cozyfarm.local/golang/internal/world/river"

// One sample from the already-routed, focused foreground fishing input.
// MouseWorld means the *press* was owned by the world, not merely that the
// cursor is over the world now. Mouse is the physical button-down sample,
// including HUD presses, so focus/modal rearm requires all sources neutral.
// No key/button bindings, Update/Draw routing or UI are registered here.
type riverFishingRawInput struct {
	Keyboard, Pad, Mouse, MouseWorld bool
}

type riverFishingActionSample struct {
	Accepted, Down, Pressed bool
}

// The future River owner calls this once per active 60 Hz fishing Update.
// A duplicate or older tick is rejected rather than returning a second
// action. Selection, focus loss, panel/exit preemption and owner transitions
// disarm the gate. World/Cast is allowed only on the single Pressed edge;
// Advance receives the merged Down sample on each accepted active tick.
type riverFishingInputGate struct {
	owner                      *r.State
	tick                       int64
	tickSet, neutral, down     bool
	mouseDown, mousePressWorld bool
}

func (g *riverFishingInputGate) disarm() {
	g.neutral, g.down, g.mousePressWorld = false, false, false
}

func (g *riverFishingInputGate) sample(owner *r.State, tick int64, blocked bool, raw riverFishingRawInput) riverFishingActionSample {
	if owner == nil {
		*g = riverFishingInputGate{}
		return riverFishingActionSample{}
	}
	if owner != g.owner {
		*g = riverFishingInputGate{owner: owner}
	}
	if blocked {
		g.disarm()
		g.mouseDown = raw.Mouse
		// Preemption also consumes this sample's identity. Even if another
		// route removes the modal in the same Update it cannot act again.
		if tick >= 0 && (!g.tickSet || tick > g.tick) {
			g.tick, g.tickSet = tick, true
		}
		return riverFishingActionSample{}
	}
	if tick < 0 || g.tickSet && tick <= g.tick {
		return riverFishingActionSample{}
	}
	g.tick, g.tickSet = tick, true
	if raw.Mouse && !g.mouseDown {
		g.mousePressWorld = raw.MouseWorld
	}
	if !raw.Mouse || !raw.MouseWorld {
		g.mousePressWorld = false
	}
	g.mouseDown = raw.Mouse
	if !g.neutral {
		if !raw.Keyboard && !raw.Pad && !raw.Mouse {
			g.neutral = true
		}
		return riverFishingActionSample{Accepted: true}
	}
	down := raw.Keyboard || raw.Pad || raw.Mouse && g.mousePressWorld
	edge := down && !g.down
	g.down = down
	return riverFishingActionSample{Accepted: true, Down: down, Pressed: edge}
}

type riverFishingPendingAction uint8

const (
	riverFishingClaim riverFishingPendingAction = iota + 1
	riverFishingRelease
)

// Confirmation belongs to the exact owning State, immutable pending catch,
// action and preview. The actual UI must call interrupt on focus loss,
// save-exit opening/preemption, context navigation, hide/close, or owner
// replacement; it must not invoke a world claim/release unless a fresh
// confirmation succeeds. This helper has no inventory mutating callback.
type riverFishingConfirmationKey struct {
	owner  *r.State
	catch  r.FishingCatch
	action riverFishingPendingAction
}

func riverFishingConfirmKey(owner *r.State, catch *r.FishingCatch, action riverFishingPendingAction) riverFishingConfirmationKey {
	if owner == nil || catch == nil || catch.CastID == 0 || catch.Quantity != 1 ||
		(action != riverFishingClaim && action != riverFishingRelease) {
		return riverFishingConfirmationKey{}
	}
	return riverFishingConfirmationKey{owner: owner, catch: *catch, action: action}
}

type riverFishingConfirmation struct {
	preview, pressed riverFishingConfirmationKey
}

func (g *riverFishingConfirmation) interrupt() { *g = riverFishingConfirmation{} }

func (g *riverFishingConfirmation) openPreview(owner *r.State, catch *r.FishingCatch, action riverFishingPendingAction) bool {
	g.interrupt()
	g.preview = riverFishingConfirmKey(owner, catch, action)
	return g.preview.owner != nil
}

func (g *riverFishingConfirmation) press(owner *r.State, catch *r.FishingCatch, action riverFishingPendingAction) bool {
	g.pressed = riverFishingConfirmationKey{}
	key := riverFishingConfirmKey(owner, catch, action)
	if key.owner == nil || key != g.preview {
		g.interrupt()
		return false
	}
	g.pressed = key
	return true
}

func (g *riverFishingConfirmation) release(owner *r.State, catch *r.FishingCatch, action riverFishingPendingAction) bool {
	key := riverFishingConfirmKey(owner, catch, action)
	accepted := key.owner != nil && key == g.preview && key == g.pressed
	g.interrupt() // consume or discard both the gesture and its preview
	return accepted
}

// Keyboard/gamepad confirmation is driven by a separate fresh action
// sample. It disarms any armed pointer; neither source can later replay
// the same preview. On re-entry after any interruption a fresh preview is
// required, not merely a new release or a held Enter/A.
func (g *riverFishingConfirmation) activate(owner *r.State, catch *r.FishingCatch, action riverFishingPendingAction, fresh bool) bool {
	key := riverFishingConfirmKey(owner, catch, action)
	accepted := fresh && key.owner != nil && key == g.preview
	g.interrupt()
	return accepted
}

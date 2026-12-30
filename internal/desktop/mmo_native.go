//go:build !js

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// mmoShell owns only presentation and ephemeral auth state. In M1 this
// cannot call River Update, local save adapters or Advance. A snapshot
// preview is explicitly read-only until M2's authoritative commands.
type mmoShell struct {
	api                client.API
	ui                 *Game
	sprites            *actors.Sprites
	root               string
	username, password string
	register           bool
	focus              int
	inputFocusBlocked  bool
	auth               client.Auth
	loaded             client.Loaded
	pending            *mmoPending
	preview            *riverGame
	cachedPreview      *riverGame
	lastRevision       int64
	hasRevision        bool
	commands           mmoCommandUI
	shipping           mmoShippingUI
	building           mmoBuildUI
	journal            mmoJournalShell
	productive         mmoProductiveUI
	fishing            mmoFishingRuntime
	fishingRecovery    map[mmoCommandOwner]mmoFishingIntent

	cadence           mmoCadenceUI
	movement          mmoMovementUI
	farmView          mmoFarmViewUI
	farmMap           mmoFarmMapUI
	helpUI            mmoHelpUI
	systemMenu        mmoSystemMenu
	helpMotion        riverMotionPreference
	town              mmoTownRuntime
	townShop          mmoTownShop
	townMarket        mmoTownMarketUI
	indoor            mmoIndoorRuntime
	indoorIntents     map[mmoCommandOwner]client.IndoorFurnitureIntent
	farmNeutral       bool
	unresolved        map[mmoCommandOwner]protocol.CommandRequest
	unresolvedScopes  map[mmoCommandOwner]client.ModeCommandScope
	unresolvedMode    map[mmoCommandOwner]client.ModeCommandIntent
	acknowledgedFloor map[mmoCommandOwner]int64
	observedFloor     map[mmoCommandOwner]int64 // last applied full read, scoped to owner across re-login
	sessionEpoch      uint64
	recovery          mmoAutoRecovery
	refillWitnesses   map[mmoCommandOwner]mmoRefillWitness
	refillAnomalies   map[mmoCommandOwner]mmoRefillAnomaly
	notice            string
	townHUDNotice     mmoTownHUDNotice
	frame             int

	townPredictionEnabled bool // negotiated local presentation rollout; never authority
	farmPredictionEnabled bool // negotiated local presentation rollout; never authority
	farmCameraEnabled     bool // native farm presentation, independent of negotiated movement
}
type mmoResult struct {
	auth        client.Auth
	loaded      client.Loaded
	state       *r.State
	err         error
	logout      bool
	command     *client.CommandOutcome
	cadence     *mmoCadenceResult
	movement    *client.FarmSocket
	farmView    *mmoFarmViewResult
	journalRead *mmoJournalScope
	fishing     *mmoFishingResult
	marketRead  *mmoMarketScope
	mapRead     *mmoFarmMapScope

	movementOpen, movementRead bool
	cadenceRead                bool
	cadenceDelta               *mmoCadenceDeltaScope
	refillReconcile            bool
	request                    *protocol.CommandRequest
	town                       *mmoTownResult
	indoor                     *mmoIndoorResult
}
type mmoPending struct {
	backgroundView bool
	cancel         context.CancelFunc
	done           chan mmoResult
}

func RunMMO(root string, api client.API) error {
	if api == nil {
		return errors.New("MMO API unavailable")
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		return err
	}
	sprites, _ := actors.Load(root)
	motion := nativeMMOMotionPreference()
	g := &mmoShell{root: root, api: api, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}, reduced: motion.reduced}, sprites: sprites, helpMotion: motion, farmCameraEnabled: true}
	_, g.movement.enabled = api.(client.FarmMovementAPI)
	g.configureMMOMovementRollout()
	e.SetWindowTitle("Cozy Farm • Online")
	e.SetWindowSize(1280, 720)
	e.SetWindowResizingMode(e.WindowResizingModeEnabled)
	e.SetWindowClosingHandled(true)
	// Keep Update alive on focus loss to stop/cancel online input and
	// reconcile any already-due server receipt; never pause the server.
	e.SetRunnableOnUnfocused(true)
	defer g.cancel()
	defer g.clearMMOSoilChunks()
	defer g.resetMMOTown()
	defer g.resetMMOIndoor()
	defer g.closeFarmMovement()
	return e.RunGame(g)
}
func (g *mmoShell) Layout(_, _ int) (int, int) { return 1280, 720 }
func (g *mmoShell) cancel() {
	if g.pending != nil {
		p := g.pending
		p.cancel()
		g.pending = nil
		// A canceled asynchronous socket open must not leak a live lease
		// if the worker completed just after the UI discarded its result.
		go func() {
			result := <-p.done
			if result.fishing != nil && result.fishing.handle != nil {
				_ = result.fishing.closeReturnedHandle()
			}
			if result.indoor != nil {
				result.indoor.close()
			}
			if result.movement != nil {
				result.movement.Close()
			}
			if result.town != nil {
				if result.town.conn != nil {
					result.town.conn.Close()
				}
				if result.town.farm != nil {
					result.town.farm.Close()
				}
			}
		}()
	}
	g.password = ""
}
func (g *mmoShell) start(work func(context.Context) mmoResult) {
	if g.pending != nil {
		return
	}
	g.clearMMOFarmView()
	g.notice = ""
	g.startPending(work)
}
func (g *mmoShell) startPending(work func(context.Context) mmoResult) {
	if g.pending != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &mmoPending{cancel: cancel, done: make(chan mmoResult, 1)}
	g.pending = p
	go func() { p.done <- work(ctx) }()
}
func decodeMMOFarm(f client.Farm) (*r.State, error) {
	if f.SchemaVersion != r.UnitEconomySaveVersion {
		return nil, client.ErrResponse
	}
	var s r.State
	if err := json.Unmarshal(f.Snapshot, &s); err != nil {
		return nil, client.ErrResponse
	}
	if s.Version != f.SchemaVersion || s.Realtime == nil || !s.UnitEconomyActive() || s.DebugGrowth != 0 {
		return nil, client.ErrResponse
	}
	// V12 is already migrated by the server. Verify the durable cursor
	// against the response envelope; never silently normalize or advance it.
	cursor := time.Unix(s.Realtime.AppliedUnix, 0).UTC()
	if !f.LastSimulatedAt.Equal(cursor) || f.ServerTime.Before(cursor) {
		return nil, client.ErrResponse
	}
	if err := s.ValidateLoaded(); err != nil {
		return nil, client.ErrResponse
	}
	return &s, nil
}
func loadMMO(ctx context.Context, api client.API, a client.Auth) mmoResult {
	auth, loaded, err := client.Fetch(ctx, api, a)
	if err != nil {
		return mmoResult{auth: auth, err: err}
	}
	if loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey {
		return mmoResult{auth: auth, err: client.ErrResponse}
	}
	state, err := decodeMMOFarm(loaded.Farm)
	return mmoResult{auth: auth, loaded: loaded, state: state, err: err}
}

// Only retire renderer-owned resources when the preview is being discarded.
func (g *mmoShell) clearMMOSoilChunks() {
	if g.cachedPreview != nil {
		g.cachedPreview.soilChunks.clear()
		g.cachedPreview.soilAtlas.clear()
	}
	if g.preview != nil && g.preview != g.cachedPreview {
		g.preview.soilChunks.clear()
		g.preview.soilAtlas.clear()
	}
}
func (g *mmoShell) resetSession() {
	g.clearCadenceFeel()
	g.sessionEpoch++
	g.recovery = mmoAutoRecovery{}
	g.helpUI = mmoHelpUI{}
	g.systemMenu = mmoSystemMenu{}
	g.closeMMOFarmMap()
	g.fishing = mmoFishingRuntime{}
	g.journal = mmoJournalShell{}
	g.clearMMOFarmView()
	g.resetMMOTown()
	g.resetMMOIndoor()
	g.farmNeutral = false
	g.closeFarmMovement()
	if t := g.cadenceTracker(); t != nil {
		t.Disconnect()
	}
	g.cadence.live = client.CadenceLease{}
	g.cadence.busy = false
	g.cadence.visual = mmoCadenceVisual{}
	g.auth = client.Auth{}
	g.loaded = client.Loaded{}
	g.clearMMOSoilChunks()
	g.preview = nil
	g.cachedPreview = nil
	g.hasRevision = false
	g.lastRevision = 0
	g.commands = mmoCommandUI{}
	g.townShop = mmoTownShop{}
	g.townMarket = mmoTownMarketUI{}
	g.shipping = mmoShippingUI{}
	g.building = mmoBuildUI{}
	g.closeMMOProductive()
	g.password = ""
	g.focus = 0
}
func (g *mmoShell) submit() {
	if g.pending != nil || g.auth.AccessToken != "" {
		return
	}
	name, pw, register := strings.TrimSpace(g.username), g.password, g.register
	if len(name) < 3 || len(name) > 32 || !validMMOUsername(name) || len(pw) < auth.MinPasswordBytes || len(pw) > auth.MaxPasswordBytes || !utf8.ValidString(pw) {
		g.notice = "Tên 3–32 ký tự (chữ, số, _ hoặc -); mật khẩu 12–128 byte."
		return
	}
	g.password = ""
	g.hasRevision = false
	g.lastRevision = 0
	g.clearMMOSoilChunks()
	g.cachedPreview = nil
	api := g.api
	g.start(func(ctx context.Context) mmoResult {
		var a client.Auth
		var err error
		if register {
			a, err = api.Register(ctx, name, pw)
		} else {
			a, err = api.Login(ctx, name, pw)
		}
		if err != nil {
			return mmoResult{err: err}
		}
		result := loadMMO(ctx, api, a)
		result.refillReconcile = true
		return result
	})
}
func (g *mmoShell) reconnect() {
	if g.pending != nil || g.auth.AccessToken == "" {
		return
	}
	if t := g.cadenceTracker(); t != nil && t.Phase() == client.CadenceReading {
		g.startCadenceRead()
		return
	}
	if g.cadenceReconnect() {
		return
	}
	if g.commands.retry != nil {
		g.retryMMOCommand()
		return
	}
	a, api := g.auth, g.api
	// Hide the old snapshot while reconnecting. Keep renderer assets only
	// within this same authenticated session; never draw the stale snapshot.
	if g.preview != nil {
		g.cachedPreview = g.preview
	}
	g.preview = nil
	g.loaded = client.Loaded{}
	g.start(func(ctx context.Context) mmoResult {
		res := loadMMO(ctx, api, a)
		res.refillReconcile = true
		return res
	})
}
func (g *mmoShell) logout() {
	if g.pending != nil {
		return
	}
	a, api := g.auth, g.api
	g.resetSession()
	if a.AccessToken == "" {
		return
	}
	g.start(func(ctx context.Context) mmoResult { return mmoResult{err: api.Logout(ctx, a), logout: true} })
}
func mmoNotice(err error) string {
	if err == nil {
		return ""
	}
	if client.IsUnauthenticated(err) {
		return "Phiên đăng nhập hoặc thông tin tài khoản không hợp lệ."
	}
	if errors.Is(err, client.ErrTransport) {
		return "Không kết nối được server. Kiểm tra mạng rồi thử lại."
	}
	if errors.Is(err, client.ErrIdentity) {
		return "Tài khoản hoặc nông trại không khớp. Đăng nhập lại."
	}
	if errors.Is(err, client.ErrResponse) {
		return "Dữ liệu server không hợp lệ hoặc phiên bản không tương thích."
	}
	var he *client.Error
	if errors.As(err, &he) {
		switch he.Code {
		case "USERNAME_TAKEN", "REQUEST_CONFLICT":
			return "Tên tài khoản đã được sử dụng."
		case "INVALID_REQUEST", "INVALID_JSON", "REQUEST_TOO_LARGE", "INVALID_ACTION":
			return "Tên tài khoản hoặc mật khẩu không hợp lệ."
		case "FORBIDDEN":
			return "Bạn không có quyền truy cập nông trại này."
		case "RATE_LIMITED":
			return "Thử lại sau ít phút."
		}
	}
	return "Server chưa xử lý được yêu cầu. Hãy thử lại."
}
func (g *mmoShell) poll() {
	if g.pending == nil {
		return
	}
	// Keep a completed background result buffered during a benign Stop
	// keepalive ACK gap, with the original cancel/epoch identity still live.
	// Foreground preemption runs before poll and can retire this channel.
	var viewNow time.Time
	var viewScope client.FarmViewScope
	var viewPose client.FarmPose
	var viewLive bool
	if g.pending.backgroundView {
		viewNow = time.Now()
		viewScope, viewPose, viewLive = g.quietFarmViewWitness(viewNow, false)
		if !viewLive && g.canWaitFarmViewACK(viewNow) {
			return
		}
	}
	select {
	case result := <-g.pending.done:
		g.pending.cancel()
		g.pending = nil
		if result.cadenceDelta != nil && !g.validCadenceDeltaInstall(result) {
			// A newer pose, owner or base arrived during worker validation.
			// Never regress a displayed farm or install a previous session.
			g.commands.busy = false
			if t := g.cadenceTracker(); t != nil && t.Phase() == client.CadenceReading && g.auth.AccessToken != "" {
				g.startCadenceRead()
			}
			return
		}
		defer g.recoveryObserve(result)
		if result.mapRead != nil {
			g.finishFarmMapRead(result, time.Now())
			return
		}
		if result.fishing != nil {
			g.finishFishing(result.fishing)
			return
		}
		if result.marketRead != nil {
			g.finishMarketRead(result)

			return
		}
		if result.journalRead != nil {
			g.finishJournalRead(result)
			return
		}
		if result.farmView != nil {
			if !viewNow.IsZero() {
				g.finishMMOFarmViewWitness(result.farmView, viewNow, viewScope, viewPose, viewLive)
			} else {
				g.finishMMOFarmView(result.farmView, time.Now())
			}
			return
		}
		if result.indoor != nil {
			g.finishMMOIndoor(result.indoor)
			return
		}
		if result.town != nil {
			g.finishTown(result.town)
			return
		}
		if result.movementOpen {
			g.finishFarmMovement(result)
			return
		}
		if result.cadenceRead {
			g.commands.busy = false
		}
		if result.movementRead {
			g.movement.reading = false
		}
		if result.cadence != nil {
			g.finishCadence(result.cadence)
			return
		}
		if result.command != nil {
			g.finishFarmCommand(result)
			return
		}
		if result.logout {
			if result.err != nil {
				g.notice = "Đã đăng xuất trên máy; server chưa xác nhận hủy phiên."
			} else {
				g.notice = "Đã đăng xuất."
			}
			return
		}
		if g.auth.AccessToken != "" && g.auth.AccessToken != result.auth.AccessToken {
			g.invalidateMMOModeAuth()
		}
		g.auth = result.auth
		if result.err != nil {
			if g.auth.AccessToken == "" {
				g.resetSession()
			} else {
				// Even an unchanged access token cannot keep a mode lease
				// after its owned full-read validation failed.
				g.invalidateMMOModeAuth()
			}
			g.notice = mmoNotice(result.err)
			g.preview = nil
			g.loaded = client.Loaded{}
			return
		}
		if g.refillAnomalyLocked() && (!result.refillReconcile || !g.reconcileMMORefill(result.loaded, result.state)) {
			g.hideMMOPreview()
			g.notice = "Kết quả châm bình chưa khớp. Đang tự xác minh lại."
			return
		}
		if g.installMMOSnapshot(result.loaded, result.state) {
			if _, pending := g.indoorUnresolved(); pending {
				g.indoor = mmoIndoorRuntime{mode: "recover", floor: g.lastRevision, neutral: true}
				g.notice = "Đang tự xác minh giao dịch nội thất."
			} else {
				g.openFarmMovement()
			}
		}
	default:
	}
}

func (g *mmoShell) installMMOSnapshot(loaded client.Loaded, state *r.State) bool {
	g.clearMMOFarmView()
	// Reject a stale same-session response; a reconnect must not visually
	// roll the player's farm back to an older server revision.
	owner := g.commandOwner()
	for _, floors := range []map[mmoCommandOwner]int64{g.acknowledgedFloor, g.observedFloor} {
		if floor, ok := floors[owner]; ok {
			g.hasRevision = true
			g.lastRevision = max(g.lastRevision, floor)
		}
	}
	if g.hasRevision && loaded.Farm.Revision < g.lastRevision {
		g.invalidateMMOModeAuth()
		g.notice = "Server trả phiên bản cũ. Đang tự xác minh lại."
		g.preview = nil
		g.loaded = client.Loaded{}
		return false
	}
	// Verify the exact current owner again at the common install boundary.
	// All callers have decoded/validated the detached V12 state before
	// reaching here; verify its cheap envelope invariants without a second
	// whole-map decode. Storage layout version is not the wire version.
	if owner.account == "" || owner.farm == "" || g.auth.AccessToken == "" ||
		loaded.Profile.Account != g.auth.Account || loaded.Profile.FarmID != owner.farm ||
		loaded.Farm.FarmID != owner.farm || loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey {
		g.invalidateMMOModeAuth()
		g.clearMMOSoilChunks()
		g.hideMMOPreview()
		g.cachedPreview = nil
		g.notice = mmoNotice(client.ErrIdentity)
		return false
	}
	f := loaded.Farm
	if state == nil || f.SchemaVersion != r.UnitEconomySaveVersion || state.Version != f.SchemaVersion ||
		state.Realtime == nil || !state.UnitEconomyActive() || state.DebugGrowth != 0 || f.Revision < 0 ||
		len(f.Snapshot) == 0 || len(f.Snapshot) > protocol.MaxSnapshotBytes ||
		!f.LastSimulatedAt.Equal(time.Unix(state.Realtime.AppliedUnix, 0).UTC()) || f.ServerTime.Before(f.LastSimulatedAt) {
		g.invalidateMMOModeAuth()
		g.hideMMOPreview()
		g.notice = mmoNotice(client.ErrResponse)
		return false
	}
	// Install a coherent snapshot only on the update thread. Reuse the
	// loaded atlas within the same account; clear presentation caches.
	p := g.cachedPreview
	if p == nil {
		p = g.preview
	}
	if p == nil {
		p = &riverGame{s: state, ui: g.ui, route: state.VisitorRoute(), dir: r.At(1, 0), aim: r.At(-1, -1), moving: -1, kind: r.Fence, tool: riverBareHand, view: e.NewImage(641, 361), foreground: e.NewImage(641, 361), playerLayer: e.NewImage(64, 64)}
		if err := p.loadRiver(g.root); err != nil {
			g.notice = "Không tải được asset nông trại. Kiểm tra thư mục assets."
			g.preview = nil
			g.loaded = client.Loaded{}
			return false
		}
	} else {
		// Only a currently visible, verified same-owner snapshot may lend
		// detached render geometry. Hidden recovery takes the cold path.
		sameOwner := g.preview == p && g.loaded.Profile.Account.ID == owner.account &&
			g.loaded.Profile.FarmID == owner.farm && g.loaded.Farm.FarmID == owner.farm
		p.rebindPenSceneSnapshot(state, sameOwner)
		p.adoptRealtimeCandidate(state)
		p.aim = r.At(-1, -1)
	}
	p.prepareMMOPenVisualLayout()
	if g.shipping.review != nil && (g.shipping.review.view.state != state || g.shipping.review.view.revision != loaded.Farm.Revision) {
		g.disarmMMOShipment()
	}
	// A hidden preview means initial load or recovery, not a newly
	// confirmed foreground action. Rebaseline XP without replaying a
	// toast for progress earned while disconnected or a prior owner.
	if g.preview == nil {
		p.xpHUD = riverXPHUD{}
		p.observeRiverXP()
	}
	g.loaded = loaded
	g.preview = p
	g.cachedPreview = p
	// Preserve the last displayed camera/follow through same-owner refresh,
	// but do not target objects from the just-installed, not-yet-drawn
	// snapshot. This also covers a replacement at the same revision.
	g.movement.camera.inputReady = false
	g.hasRevision = true
	g.lastRevision = loaded.Farm.Revision
	if g.observedFloor == nil {
		g.observedFloor = make(map[mmoCommandOwner]int64)
	}
	g.observedFloor[owner] = loaded.Farm.Revision
	g.journalSnapshotInstalled(loaded.Farm.Revision, time.Now())
	g.focus = 0
	g.initCommandSelection()
	g.restoreUnresolvedCommand()
	g.settleCadenceRead(loaded.Farm.Revision)
	return true
}

var mmoNameBox = box{526, 236, 480, 48}
var mmoPassBox = box{526, 324, 480, 48}
var mmoSubmitBox = box{526, 404, 480, 54}
var mmoToggleBox = box{526, 480, 480, 46}
var mmoLogoutBox = box{1036, 642, 192, 48}
var mmoCancelBox = box{526, 480, 480, 46}
var mmoLogoutErrorBox = box{774, 404, 232, 54}

func (g *mmoShell) logoutActionBox() box {
	if g.preview == nil {
		return mmoLogoutErrorBox
	}
	return mmoLogoutBox
}

func mmoAlnum(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
func mmoUsernameChar(c rune) bool { return mmoAlnum(c) || c == '_' || c == '-' }
func validMMOUsername(s string) bool {
	_, err := auth.NormalizeUsername(s)
	return err == nil
}
func appendMMOText(dst string, chars []rune, limit int, password bool) string {
	for _, c := range chars {
		if !unicode.IsPrint(c) || unicode.IsControl(c) || (!password && !mmoUsernameChar(c)) {
			continue
		}
		if len(dst)+utf8.RuneLen(c) > limit {
			break
		}
		if !password {
			c = unicode.ToLower(c)
		}
		dst += string(c)
	}
	return dst
}
func backMMOText(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	return string(runes[:len(runes)-1])
}

// Suppress background input and discard any held gesture on focus regain.
// Cancel before polling an ARM reply, since poll may dispatch a queued release.
func (g *mmoShell) mmoFocusInput(focused, mouseDown, movementDown bool) bool {
	if !focused {
		// Cancel any still-fresh fishing preflight before poll can consume
		// its result. Keep retained intent/receipt identity until exact recovery.
		if g.fishingLocked() {
			g.fishing.closeRequested = true
			if g.fishing.cancelFresh != nil {
				g.fishing.cancelFresh.Store(true)
			}
		}
		if !g.inputFocusBlocked {
			g.inputFocusBlocked = true
			g.interruptMMOFarmView()
			g.clearMMOFarmView()
			g.disarmMMOShipment()
			g.shipping.work.review = nil
			g.cancelMMOBuildReview()
			g.closeMMOProductive()
			if g.movement.socket != nil {
				g.movement.socket.SetDirection(protocol.DirectionStop)
			}
			if t := g.cadenceTracker(); t != nil && t.Pending() {
				if l, ok := g.cadenceLive(); ok {
					g.sendCadence(t.Cancel(l))
				}
			}
		}
		return false
	}
	if g.inputFocusBlocked {
		if !mouseDown && !movementDown {
			g.inputFocusBlocked = false
		}
		return false // even the regaining/releasing frame is not an input edge
	}
	return true
}

// Update cosmetics independently of the authoritative simulation. Called after
// the frame's poll/scene transitions even when a modal consumes input.
func (g *mmoShell) updateMMOFeel(now time.Time, focused bool) {
	p := g.preview
	if p == nil {
		p = g.cachedPreview
	}
	if p == nil {
		return
	}
	owner := g.commandOwner()
	active := g.preview != nil && p.s != nil && g.auth.AccessToken != "" && focused && !g.recovery.active &&
		!g.helpUI.open && !g.systemMenu.blocks() && g.farmMap.phase == "" && g.indoor.mode == "" &&
		(g.town.mode == "" || g.town.mode == "town") &&
		(g.pending == nil || g.commands.busy || g.movement.reading || g.pending.backgroundView || g.journal.read != nil || g.fishingLocked())
	farmScene := active && g.town.mode == "" && !p.s.InTown() && !p.s.InInterior()
	if !farmScene {
		g.clearCadenceFeel()
	}
	if farmScene && g.movement.hasPose {
		p.updateMMOCosmetic(owner.account, owner.farm, g.loaded.Farm.ServerTime, now, g.frame, active, farmScene,
			world.Vec{X: g.movement.pose.X, Y: g.movement.pose.Y})
	} else {
		p.updateMMOCosmetic(owner.account, owner.farm, g.loaded.Farm.ServerTime, now, g.frame, active, farmScene)
	}
}

func (g *mmoShell) Update() error {
	defer func() { g.updateMMOFeel(time.Now(), e.IsFocused()) }()
	defer func() {
		if g.preview != nil {
			g.preview.observeRiverXP()
		}
	}()
	defer func() { g.townHUDNotice.observe(time.Now(), g.town.mode == "town", g.notice) }()
	g.frame++
	focused := e.IsFocused()
	if !focused {
		g.movement.camera.resetPending = true
	}
	// Fresh foreground gestures preempt an idle GET BEFORE any completion is
	// applied, and are dispatched in this very frame after cancellation.
	now := time.Now()
	quiet := g.farmViewIdle(focused && !g.inputFocusBlocked) && !mmoHelpOpenEdge() && !g.systemMenu.blocks()
	g.prePollMMOFarmView(now, quiet)
	inputReady := g.mmoFocusInput(focused, e.IsMouseButtonPressed(e.MouseButtonLeft), mmoMovementInputDown())
	recoveryBefore := g.recovery
	g.poll()
	if e.IsWindowBeingClosed() {
		g.cancel()
		g.resetSession()
		return e.Termination
	}
	x, y := e.CursorPosition()
	click := inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft)
	enter := inpututil.IsKeyJustPressed(e.KeyEnter)
	esc := inpututil.IsKeyJustPressed(e.KeyEscape)
	tab := inpututil.IsKeyJustPressed(e.KeyTab)
	recovering := g.tickMMORecovery(now)
	if recovering {
		g.movement.camera = mmoFarmCameraRuntime{}
	}
	if g.systemMenu.blocks() {
		g.updateMMOSystemMenu(inputReady, recoveryBefore)
		return nil
	}
	if recovering {
		if inputReady && !g.inputFocusBlocked && g.auth.AccessToken != "" {
			if click && mmoLogoutErrorBox.contains(x, y) {
				g.openMMOSystemMenu(true)
			} else if esc {
				g.openMMOSystemMenu(false)
			}
		}
		return nil
	}
	if inputReady && esc && g.auth.AccessToken != "" {
		g.handleMMOSystemEscape(now)
		return nil
	}
	if g.updateMMOHelp(inputReady) {
		return nil
	}
	if g.updateMMOFarmMap(inputReady, time.Now()) {
		return nil
	}
	if g.updateMMOFishing(inputReady, time.Now()) {
		return nil
	}
	if g.advanceMMOIndoor(inputReady) {
		return nil
	}
	if g.updateMMOJournal(inputReady, time.Now()) {
		return nil
	}
	if g.advanceMMOTown(inputReady) {
		g.clearMMOFarmView()
		return nil
	}
	g.advanceFarmMovement()
	g.tickMMOFarmView(time.Now(), quiet && inputReady)
	if g.advanceCadence(inputReady && inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft), inputReady && esc && !g.shipping.open) {
		return nil
	}
	if !inputReady {
		return nil
	}
	if g.pending != nil {
		if g.commands.busy || g.movement.reading || g.pending.backgroundView {
			return nil
		}
		if g.auth.AccessToken == "" && (esc || (click && mmoCancelBox.contains(x, y))) {
			g.cancel()
			g.resetSession()
			g.notice = "Đã hủy yêu cầu. Bạn có thể đăng nhập lại."
		}
		return nil
	}
	if g.auth.AccessToken != "" {
		if g.updateMMOProductive(x, y, click, esc) {
			return nil
		}
		if g.updateMMOBuild(x, y, click, esc) {
			return nil
		}
		if g.updateMMOShipping(x, y, click, esc) {
			return nil
		}
		// Town handoff has already consumed its own input. Future indoor/fishing
		// specialists must run before this farm E service.
		if g.updateMMORefill() {
			return nil
		}
		if g.updateFarmCommands(x, y, click, esc) {
			return nil
		}
		logout := g.logoutActionBox()
		if click && logout.contains(x, y) {
			g.openMMOSystemMenu(true)
		}
		return nil
	}
	if tab {
		if e.IsKeyPressed(e.KeyShift) {
			g.focus = (g.focus + 3) % 4
		} else {
			g.focus = (g.focus + 1) % 4
		}
	}
	if click {
		switch {
		case mmoNameBox.contains(x, y):
			g.focus = 0
		case mmoPassBox.contains(x, y):
			g.focus = 1
		case mmoSubmitBox.contains(x, y):
			g.focus = 2
			g.submit()
			return nil
		case mmoToggleBox.contains(x, y):
			g.focus = 0
			g.register = !g.register
			g.password = ""
			g.notice = ""
			return nil
		}
	}
	if enter {
		switch g.focus {
		case 0:
			g.focus = 1
		case 1, 2:
			g.submit()
			return nil
		case 3:
			g.focus = 0
			g.register = !g.register
			g.password = ""
			g.notice = ""
			return nil
		}
	}
	if g.focus <= 1 {
		dst := &g.username
		limit := auth.MaxUsernameBytes
		if g.focus == 1 {
			dst = &g.password
			limit = auth.MaxPasswordBytes
		}
		*dst = appendMMOText(*dst, e.AppendInputChars(nil), limit, g.focus == 1)
		ticks := inpututil.KeyPressDuration(e.KeyBackspace)
		if ticks == 1 || (ticks > 24 && (ticks-24)%4 == 0) {
			*dst = backMMOText(*dst)
		}
	}
	if esc {
		g.password = ""
		g.notice = ""
	}
	return nil
}
func mmoRect(dst *e.Image, b box, c rgb) {
	fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), c)
}
func mmoBorder(dst *e.Image, b box, c rgb) {
	border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 2, c)
}
func (g *mmoShell) button(dst *e.Image, b box, title string, selected bool) {
	primary := b == mmoSubmitBox
	x, y := e.CursorPosition()
	fg := mocLaButton(dst, b, primary, true, selected, b.contains(x, y))
	g.ui.center(dst, float64(b.x+b.w/2), mocLaLabelY(b, 23), title, 23, fg)
}
func (g *mmoShell) input(dst *e.Image, b box, value string, selected bool) {
	name := "input_idle"
	if selected {
		name = "input_focus"
	}
	mocLaDraw(dst, name, b)
	if selected {
		border(dst, float64(b.x+2), float64(b.y+2), float64(b.w-5), float64(b.h-5), 2, mocLaGold)
	}
	// Show trailing text at fixed, legible size (no unbounded shrink).
	for g.ui.measure(value, 23) > float64(b.w-24) && len(value) > 0 {
		rr := []rune(value)
		value = string(rr[1:])
	}
	g.ui.label(dst, float64(b.x+12), float64(b.y+8), value, 23, ink)
	if selected && g.frame%60 < 40 {
		fill(dst, min(float64(b.x+b.w-10), float64(b.x+15)+g.ui.measure(value, 23)), float64(b.y+9), 2, 30, ink)
	}
}
func (g *mmoShell) noticeLines(dst *e.Image, x, y float64, message string) {
	const size = 20
	line := ""
	for _, word := range strings.Fields(message) {
		next := strings.TrimSpace(line + " " + word)
		if g.ui.measure(next, size) > 480 && line != "" {
			g.ui.label(dst, x, y, line, size, mocLaError)
			y += 26
			line = word
		} else {
			line = next
		}
	}
	if line != "" {
		g.ui.label(dst, x, y, line, size, mocLaError)
	}
}
func (g *mmoShell) Draw(screen *e.Image) {
	defer g.drawMMOSystemMenu(screen)
	if g.recovery.active && g.auth.AccessToken != "" {
		screen.Fill(mocLaBack)
		fill(screen, 0, 0, 1280, 6, mocLaGold)
		g.ui.center(screen, 640, 24, "COZY FARM  •  ONLINE", 34, cream)
		mocLaDraw(screen, "panel_paper", box{220, 92, 840, 548})
		mocLaDraw(screen, "panel_forest", box{242, 112, 244, 508})
		g.ui.center(screen, 364, 136, "Nông trại riêng", 25, cream)
		g.ui.center(screen, 364, 393, "Thời gian thực", 19, cream)
		g.ui.center(screen, 364, 424, "Tiến trình trên server", 19, cream)
		g.ui.center(screen, 364, 555, "Bản desktop · Online", 18, mocLaCream)
		g.ui.center(screen, 766, 198, "Đang tự kết nối lại…", 31, mocLaInk)
		g.ui.center(screen, 766, 264, "Đang xác minh dữ liệu server.", 21, mocLaInk)
		g.ui.center(screen, 766, 310, "Chờ tự khôi phục tài khoản và tiến trình.", 18, mocLaMuted)
		g.button(screen, mmoLogoutErrorBox, "Đăng xuất", false)
		return
	}
	if g.drawMMOHelp(screen) {
		return
	}
	if g.drawMMOFarmMap(screen) {
		return
	}
	if g.drawMMOIndoor(screen) {
		g.drawMMOFishing(screen)
		return
	}
	if g.drawNativeTown(screen) {
		g.drawMMOJournal(screen)
		g.drawMMOFishing(screen)
		return
	}
	if g.preview != nil && g.auth.AccessToken != "" && (g.pending == nil || g.commands.busy || g.movement.reading || g.pending.backgroundView || g.journal.read != nil || g.fishingLocked()) {
		p := g.preview
		p.frame = g.frame
		p.idle = float64(g.frame%120) / 60
		p.wind.begin(p.frame, p.s.Rain())
		// Render only; never call riverGame.Update. A time-fixed farm
		// snapshot does not act as authoritative client-side progression.
		if !p.s.InTown() && !p.s.InInterior() {
			g.drawMMOFarmScene(screen)
			g.drawMMOBuildGhost(screen)
			g.withFarmPose(func() { p.drawRiverWaypointHUD(screen) })
		} else {
			p.drawRiverFrame(screen)
		}
		_, town := g.townAPI()
		metadata := fmt.Sprintf("%s · %d xu · V%d · rev %d", g.loaded.Profile.Account.Username, p.s.Coins, g.loaded.Farm.SchemaVersion, g.loaded.Farm.Revision)
		g.drawMMOFarmHeader(screen, metadata, town)
		fill(screen, 0, mmoFarmWorldBottom, 1280, mmoFarmBottomHUDHeight, dark)
		g.drawFarmCommandBar(screen)
		g.drawMMORefillHint(screen)
		g.drawMMOFarmContextHints(screen, g.canEnterMMOIndoor(), g.mmoFishingHint())
		g.button(screen, mmoLogoutBox, "Đăng xuất", false)
		g.drawMMOShipping(screen)
		g.drawMMOBuild(screen)
		g.drawMMOProductive(screen)
		g.drawMMOJournal(screen)
		g.drawMMOFishing(screen)
		return
	}
	screen.Fill(mocLaBack)
	fill(screen, 0, 0, 1280, 6, mocLaGold)
	mocLaDraw(screen, "panel_paper", box{220, 92, 840, 548})
	g.ui.center(screen, 640, 24, "COZY FARM  •  ONLINE", 34, cream)
	mocLaDraw(screen, "panel_forest", box{242, 112, 244, 508})
	g.ui.center(screen, 364, 136, "Nông trại riêng", 25, cream)
	if g.sprites != nil {
		g.sprites.DrawPlayer(screen, 364, 312, 5, 0, false, float64(g.frame)/60)
	}
	g.ui.center(screen, 364, 348, "Nhân vật mặc định", 20, mint)
	g.ui.center(screen, 364, 393, "Thời gian thực", 19, cream)
	g.ui.center(screen, 364, 424, "Tiến trình trên server", 19, cream)
	g.ui.center(screen, 364, 555, "Bản desktop · Online", 18, mocLaCream)
	if g.pending != nil {
		g.ui.center(screen, 766, 198, "Đang kết nối…", 31, mocLaInk)
		g.ui.center(screen, 766, 264, "Tải tài khoản và nông trại từ server.", 21, mocLaInk)
		if g.auth.AccessToken == "" {
			g.button(screen, mmoCancelBox, "Hủy", true)
		} else {
			g.ui.center(screen, 766, 365, "Đang chờ phản hồi server.", 19, mocLaMuted)
		}
		return
	}
	if g.auth.AccessToken != "" {
		g.ui.center(screen, 766, 190, "Chưa tải được nông trại", 28, mocLaInk)
		g.noticeLines(screen, 526, 250, g.notice)
		g.ui.label(screen, 526, 326, "Không dùng save offline để thay thế.", 20, mocLaInk)
		g.button(screen, mmoLogoutErrorBox, "Đăng xuất", false)
		g.drawMMOFishing(screen)
		return
	}
	title := "Đăng nhập"
	toggle := "Chưa có tài khoản? Đăng ký"
	if g.register {
		title = "Đăng ký tài khoản"
		toggle = "Đã có tài khoản? Đăng nhập"
	}
	g.ui.center(screen, 766, 136, title, 32, mocLaInk)
	g.ui.label(screen, 526, 202, "Tên tài khoản", 21, mocLaInk)
	g.input(screen, mmoNameBox, g.username, g.focus == 0)
	g.ui.label(screen, 526, 291, "Mật khẩu", 21, mocLaInk)
	g.input(screen, mmoPassBox, strings.Repeat("*", len([]rune(g.password))), g.focus == 1)
	g.button(screen, mmoSubmitBox, title, g.focus == 2)
	g.button(screen, mmoToggleBox, toggle, g.focus == 3)
	g.noticeLines(screen, 526, 534, g.notice)
	g.ui.center(screen, 766, 592, "Tab chuyển ô · Enter xác nhận · Esc hủy", 18, mocLaMuted)
}

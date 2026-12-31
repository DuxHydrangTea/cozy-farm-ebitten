//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/mmo/client"
)

// The shell coordinates the Update tick. Components own their own data and
// can handle local operations without access to other parts of the shell.
// Only verified snapshots supply gameplay state. Never run local progression.
type mmoShell struct {
	mmoSession
	mmoWorldView
	mmoNetwork
	mmoPlayerController
	mmoPanels
	mmoPresentation
	mmoLoginForm
	mmoOwnerRecords
	controls          mmoInputFrame
	inputFocusBlocked bool
	frame             int
}

type mmoSession struct {
	auth         client.Auth
	sessionEpoch uint64
	recovery     mmoAutoRecovery
}

type mmoWorldView struct {
	sceneScratch  *mmoSceneScratch
	loaded        client.Loaded
	preview       *riverGame
	cachedPreview *riverGame
	lastRevision  int64
	hasRevision   bool
}

type mmoNetwork struct {
	api      client.API
	pending  *mmoPending
	farmView mmoFarmViewUI
}

// Mode leases are session scoped. Capability switches and per-owner
// cadence trackers survive disconnect, so retire the leases individually.
type mmoPlayerController struct {
	player                playerFSM
	movement              mmoMovementUI
	town                  mmoTownRuntime
	indoor                mmoIndoorRuntime
	fishing               mmoFishingRuntime
	cadence               mmoCadenceUI
	farmNeutral           bool
	townPredictionEnabled bool // negotiated local presentation rollout; never authority
	farmPredictionEnabled bool // negotiated local presentation rollout; never authority
}

type mmoPanels struct {
	commands   mmoCommandUI
	shipping   mmoShippingUI
	building   mmoBuildUI
	journal    mmoJournalShell
	productive mmoProductiveUI
	farmMap    mmoFarmMapUI
	helpUI     mmoHelpUI
	systemMenu mmoSystemMenu
	townShop   mmoTownShop
	townMarket mmoTownMarketUI
}

type mmoPresentation struct {
	ui            *Game
	sprites       *actors.Sprites
	root          string
	helpMotion    riverMotionPreference
	notice        string
	townHUDNotice mmoTownHUDNotice
	events        mmoPresentationEvents
}

type mmoLoginForm struct {
	username string
	password string
	register bool
	focus    int
}

// Nonsecret, keyed by account AND farm. Survives session reset.
type mmoOwnerRecords struct {
	fishingRecovery   map[mmoCommandOwner]mmoFishingIntent
	indoorIntents     map[mmoCommandOwner]client.IndoorFurnitureIntent
	tracker           mmoCommandTracker
	acknowledgedFloor map[mmoCommandOwner]int64
	observedFloor     map[mmoCommandOwner]int64 // last applied full read, scoped to owner across re-login
	refillWitnesses   map[mmoCommandOwner]mmoRefillWitness
	refillAnomalies   map[mmoCommandOwner]mmoRefillAnomaly
}

func (s *mmoSession) endSession() {
	*s = mmoSession{sessionEpoch: s.sessionEpoch + 1}
}

func (f *mmoLoginForm) clearLoginSecret() {
	f.password = ""
	f.focus = 0
}

func (v *mmoWorldView) discardWorld() {
	v.clearMMOSoilChunks()
	*v = mmoWorldView{}
}

func (v *mmoWorldView) parkPreview() {
	if v.preview != nil {
		v.cachedPreview = v.preview
	}
	v.preview = nil
	v.loaded = client.Loaded{}
}

// Only retire renderer-owned resources when the preview is being discarded.
func (g *mmoWorldView) clearMMOSoilChunks() {
	if g.cachedPreview != nil {
		g.cachedPreview.soilChunks.clear()
		g.cachedPreview.soilAtlas.clear()
	}
	if g.preview != nil && g.preview != g.cachedPreview {
		g.preview.soilChunks.clear()
		g.preview.soilAtlas.clear()
	}
}

// Lease cleanup still needs the outgoing identity and both render caches.
// The pending worker is retired by the caller before logout or cancellation.
func (g *mmoShell) resetSession() {
	g.player = playerFSM{}
	g.clearCadenceFeel()
	g.closeMMOFarmMap()
	g.fishing = mmoFishingRuntime{}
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
	g.endSession()
	g.discardWorld()
	g.mmoPanels = mmoPanels{}
	g.clearLoginSecret()
}

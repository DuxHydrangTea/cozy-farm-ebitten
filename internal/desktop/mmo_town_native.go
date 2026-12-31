//go:build !js

package desktop

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"sync"
)

// Online town owns only stream/presentation state. The committed farm
// snapshot stays in mmoShell.preview.s, never gets a persistent TownVisit.
type mmoTownRuntime struct {
	mode           string // "" private farm; choose; joining; town; recover_join; leaving; recover_leave
	previous       string
	target         string
	epoch          uint64
	joined         protocol.JoinResponse
	panel          *riverMMOTown
	conn           *client.TownConnection
	frames         <-chan client.TownFrame
	terminal       <-chan error
	cancel         context.CancelFunc
	pump           *mmoTownDirectionPump
	frame          client.TownFrame
	hasFrame       bool
	stride         float64
	lastVisual     world.Vec
	hasLastVisual  bool
	lastPredicted  bool
	anim           mmoWalkAnim
	presentation   mmoTownPresentation // render only; no authoritative pose replacement
	prediction     mmoTownPrediction   // negotiated, detached self-only visual state
	requireNeutral bool
	focusBlocked   bool
	uncertain      bool
	recoverFrom    string
	revisionFloor  int64
}
type mmoTownResult struct {
	kind   string
	epoch  uint64
	target string
	list   protocol.ChannelsResponse
	joined protocol.JoinResponse
	conn   *client.TownConnection
	frame  client.TownFrame
	auth   client.Auth
	loaded client.Loaded
	state  *r.State
	farm   *client.FarmSocket
	err    error
}
type mmoTownDirectionPump struct {
	mu                     sync.Mutex
	desired                protocol.Direction
	bindingEpoch, intentID uint64
	changed                chan struct{}
}

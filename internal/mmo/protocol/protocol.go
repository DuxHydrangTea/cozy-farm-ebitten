// Package protocol defines the wire contract for the MMO API v1. DTOs contain
// only client-visible data; they do not import the game, database, or auth code.
package protocol

import (
	"encoding/json"
	"math"
	"time"
)

const (
	APIPrefix         = "/api/v1"
	RouteRegister     = APIPrefix + "/auth/register"
	RouteLogin        = APIPrefix + "/auth/login"
	RouteRefresh      = APIPrefix + "/auth/refresh"
	RouteLogout       = APIPrefix + "/auth/logout"
	RouteMe           = APIPrefix + "/me"
	RouteFarm         = APIPrefix + "/farm"
	RouteFarmCommands = APIPrefix + "/farm/commands"
	RouteFarmWS       = APIPrefix + "/farm/ws"
	RouteTownChannels = APIPrefix + "/town/channels"
	RouteTownJoin     = APIPrefix + "/town/join"
	RouteTownLeave    = APIPrefix + "/town/leave"
	RouteTownWS       = APIPrefix + "/town/ws"

	// Request limits count UTF-8 bytes, including all framing and whitespace.
	MaxAuthBodyBytes       = 4 * 1024
	MaxCommandBodyBytes    = 4 * 1024
	MaxCommandPayloadBytes = 1024
	MaxTownJoinBodyBytes   = 1024
	MaxMoveMessageBytes    = 256
	MaxSnapshotBytes       = 16 * 1024 * 1024
	MaxRequestIDBytes      = 36
	MaxChannelIDBytes      = 128
	MaxUsernameBytes       = 128
	MaxPasswordBytes       = 1024
	MaxRefreshTokenBytes   = 2048
	MaxTownPeers           = 50

	// These are v1 wire limits, corresponding to stable River tile and crop IDs.
	// The server additionally checks the actual world and selected tile.
	FarmRows  = 128
	FarmCols  = 200
	MaxCropID = 27
)

type Account struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type RegisterRequest struct {
	Username string `json:"username" required:"true"`
	Password string `json:"password" required:"true"`
}

type LoginRequest = RegisterRequest

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" required:"true"`
}

// LogoutRequest carries no credentials. The bearer session is identified and
// revoked by the server; this endpoint accepts an empty body or JSON {} only.
type LogoutRequest struct{}

type AuthResponse struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	Account          Account   `json:"account"`
	FarmID           string    `json:"farm_id"`
}

type MeResponse struct {
	Account      Account `json:"account"`
	FarmID       string  `json:"farm_id"`
	AppearanceID string  `json:"appearance_id"`
}

type FarmResponse struct {
	FarmID            string          `json:"farm_id"`
	SchemaVersion     int             `json:"schema_version"`
	Revision          int64           `json:"revision"`
	ServerTime        time.Time       `json:"server_time"`
	LastSimulatedAt   time.Time       `json:"last_simulated_at"`
	Snapshot          json.RawMessage `json:"snapshot"`
	NatureReady       bool            `json:"nature_ready,omitempty"`
	ModeCommandsBound bool            `json:"mode_commands_bound,omitempty"`
}

type CommandType string

const (
	CommandSow           CommandType = "sow"
	CommandWater         CommandType = "water"
	CommandHarvest       CommandType = "harvest"
	CommandHoe           CommandType = "hoe"
	CommandClear         CommandType = "clear"
	CommandRefill        CommandType = "refill"
	CommandWaterPattern  CommandType = "water_pattern"
	CommandStrikeSurface CommandType = "strike_surface"
	CommandPenFeed       CommandType = "pen_feed"
	CommandPenFeedNext   CommandType = "pen_feed_next"
	CommandPenCollect    CommandType = "pen_collect"
	CommandHiveCollect   CommandType = "hive_collect"
	CommandHiveUpgrade   CommandType = "hive_upgrade"
)

type CommandRequest struct {
	RequestID        string          `json:"request_id" required:"true"`
	ExpectedRevision int64           `json:"expected_revision" required:"true"`
	Type             CommandType     `json:"type" required:"true"`
	Payload          json.RawMessage `json:"payload" required:"true"`
}

type CommandResponse struct {
	Revision   int64           `json:"revision" required:"true"`
	ServerTime time.Time       `json:"server_time"`
	Result     json.RawMessage `json:"result"`
}

// CropID is a stable numeric River Crop ID (zero means wheat, not missing).
type SowPayload struct {
	Row    int   `json:"row" required:"true"`
	Col    int   `json:"col" required:"true"`
	CropID uint8 `json:"crop_id" required:"true"`
}

type TilePayload struct {
	Row int `json:"row" required:"true"`
	Col int `json:"col" required:"true"`
}
type WaterPayload = TilePayload
type HarvestPayload = TilePayload

// WaterPatternPayload specifies an owned charge tier, not a footprint or
// direction. The server derives the cardinal orientation and actual eligible
// cells from the persisted player and current domain state.
type WaterPatternPayload struct {
	Row    int   `json:"row" required:"true"`
	Col    int   `json:"col" required:"true"`
	Charge uint8 `json:"charge" required:"true"`
}

// PenTargetPayload identifies a placed pen by exact foot and persistent ID.
// Zero is reserved for a genuinely legacy Standard pen with nil metadata.
type PenTargetPayload struct {
	Row   int    `json:"row" required:"true"`
	Col   int    `json:"col" required:"true"`
	PenID uint64 `json:"pen_id" required:"true"`
}

// HiveTargetPayload always requires a nonzero persistent hive ID and foot.
type HiveTargetPayload struct {
	Row    int    `json:"row" required:"true"`
	Col    int    `json:"col" required:"true"`
	HiveID uint64 `json:"hive_id" required:"true"`
}

type Channel struct {
	ID       string `json:"id"`
	Online   int    `json:"online"`
	Capacity int    `json:"capacity"`
}

type ChannelsResponse struct {
	Channels []Channel `json:"channels"`
}

type JoinRequest struct {
	ChannelID string `json:"channel_id" required:"true"`
}

type JoinResponse struct {
	ChannelID     string `json:"channel_id"`
	PublicActorID string `json:"public_actor_id"`
}

type Direction string

const (
	DirectionUp        Direction = "up"
	DirectionDown      Direction = "down"
	DirectionLeft      Direction = "left"
	DirectionRight     Direction = "right"
	DirectionUpLeft    Direction = "up_left"
	DirectionUpRight   Direction = "up_right"
	DirectionDownLeft  Direction = "down_left"
	DirectionDownRight Direction = "down_right"
	DirectionStop      Direction = "stop"
)

// IsMoving reports whether d is one of the 8 legal movement directions.
func (d Direction) IsMoving() bool {
	switch d {
	case DirectionUp, DirectionDown, DirectionLeft, DirectionRight,
		DirectionUpLeft, DirectionUpRight, DirectionDownLeft, DirectionDownRight:
		return true
	}
	return false
}

// IsValid reports whether d is a legal movement direction or explicit stop.
func (d Direction) IsValid() bool { return d.IsMoving() || d == DirectionStop }

// IsDiagonal reports whether d moves on both X and Y axes.
func (d Direction) IsDiagonal() bool {
	switch d {
	case DirectionUpLeft, DirectionUpRight, DirectionDownLeft, DirectionDownRight:
		return true
	}
	return false
}

// UnitVector returns the normalized (dx, dy) direction vector so diagonal
// movement keeps the exact same walk speed as cardinal movement.
func (d Direction) UnitVector() (dx, dy float64) {
	const diag = math.Sqrt2 / 2
	switch d {
	case DirectionUp:
		return 0, -1
	case DirectionDown:
		return 0, 1
	case DirectionLeft:
		return -1, 0
	case DirectionRight:
		return 1, 0
	case DirectionUpLeft:
		return -diag, -diag
	case DirectionUpRight:
		return diag, -diag
	case DirectionDownLeft:
		return -diag, diag
	case DirectionDownRight:
		return diag, diag
	default:
		return 0, 0
	}
}

// StepDelta returns the per-tick (dx, dy) displacement for stepPixels.
func (d Direction) StepDelta(stepPixels float64) (dx, dy float64) {
	ux, uy := d.UnitVector()
	return ux * stepPixels, uy * stepPixels
}

// CardinalFacing maps any moving direction to its canonical 4-way sprite
// facing, matching offline River's vertical tie-breaker on 45-degree diagonals.
func (d Direction) CardinalFacing() Direction {
	switch d {
	case DirectionUp, DirectionUpLeft, DirectionUpRight:
		return DirectionUp
	case DirectionDown, DirectionDownLeft, DirectionDownRight:
		return DirectionDown
	case DirectionLeft:
		return DirectionLeft
	case DirectionRight:
		return DirectionRight
	default:
		return DirectionDown
	}
}

type Motion string

const (
	MotionIdle Motion = "idle"
	MotionWalk Motion = "walk"
)

const (
	MoveMessageType           = "move"
	SnapshotMessageType       = "snapshot"
	TownPredictionMessageType = "town_prediction"
	DefaultAppearanceKey      = "default"
)

// MoveRequest carries input only. The client cannot set coordinates, velocity,
// identity, time, or appearance.
type MoveRequest struct {
	Type      string    `json:"type" required:"true"`
	Seq       uint64    `json:"seq" required:"true"`
	Direction Direction `json:"direction" required:"true"`
}

type TownPeer struct {
	PublicActorID string    `json:"public_actor_id"`
	DisplayName   string    `json:"display_name"`
	X             float64   `json:"x"`
	Y             float64   `json:"y"`
	Facing        Direction `json:"facing"`
	Motion        Motion    `json:"motion"`
	AppearanceKey string    `json:"appearance_key"`
}

type TownSnapshot struct {
	Type       string     `json:"type"`
	ChannelID  string     `json:"channel_id"`
	Sequence   uint64     `json:"sequence"`
	ServerTick uint64     `json:"server_tick"`
	Peers      []TownPeer `json:"peers"`
}

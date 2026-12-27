// Package protocol defines the wire contract for the MMO API v1. DTOs contain
// only client-visible data; they do not import the game, database, or auth code.
package protocol

import (
	"encoding/json"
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
	RouteTownChannels = APIPrefix + "/town/channels"
	RouteTownJoin     = APIPrefix + "/town/join"
	RouteTownWS       = APIPrefix + "/town/ws"

	// Request limits count UTF-8 bytes, including all framing and whitespace.
	MaxAuthBodyBytes       = 4 * 1024
	MaxCommandBodyBytes    = 4 * 1024
	MaxCommandPayloadBytes = 1024
	MaxTownJoinBodyBytes   = 1024
	MaxMoveMessageBytes    = 256
	MaxSnapshotBytes       = 16 * 1024 * 1024
	MaxRequestIDBytes      = 128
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

// LogoutRequest is used when the refresh token is supplied for session
// revocation. Authentication and session ownership are enforced by the server.
type LogoutRequest = RefreshRequest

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
	FarmID          string          `json:"farm_id"`
	SchemaVersion   int             `json:"schema_version"`
	Revision        int64           `json:"revision"`
	ServerTime      time.Time       `json:"server_time"`
	LastSimulatedAt time.Time       `json:"last_simulated_at"`
	Snapshot        json.RawMessage `json:"snapshot"`
}

type CommandType string

const (
	CommandSow     CommandType = "sow"
	CommandWater   CommandType = "water"
	CommandHarvest CommandType = "harvest"
)

type CommandRequest struct {
	RequestID        string          `json:"request_id" required:"true"`
	ExpectedRevision int64           `json:"expected_revision" required:"true"`
	Type             CommandType     `json:"type" required:"true"`
	Payload          json.RawMessage `json:"payload" required:"true"`
}

type CommandResponse struct {
	Revision   int64           `json:"revision"`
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
	DirectionUp    Direction = "up"
	DirectionDown  Direction = "down"
	DirectionLeft  Direction = "left"
	DirectionRight Direction = "right"
	DirectionStop  Direction = "stop"
)

type Motion string

const (
	MotionIdle Motion = "idle"
	MotionWalk Motion = "walk"
)

const (
	MoveMessageType      = "move"
	SnapshotMessageType  = "snapshot"
	DefaultAppearanceKey = "default"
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

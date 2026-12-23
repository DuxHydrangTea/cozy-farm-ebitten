package rivercontent

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// TerrainSpec contains the authoritative native-pixel registration and optional client-only vegetation feedback.
// A successfully decoded set is immutable while a simulation is running.
type TerrainSpec struct {
	Wind       *WindSpec  `json:"wind,omitempty"`
	FootBrush  *BrushSpec `json:"foot_brush,omitempty"`
	Version    int        `json:"version"`
	PlayerSole SoleSpec   `json:"player_sole"`
	Shore      BankSpec   `json:"shore"`
	Dock       *DockSpec  `json:"dock,omitempty"`
}

// Extents are relative to the foot pivot. They describe the four corners
// used by swept movement and F8 (not the actor sprite or its shadow).
type SoleSpec struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

type BankCollisionSpec struct {
	Profile     string `json:"profile"`
	InsetPixels int    `json:"inset_pixels"`
}

// A missing collision section is valid v1: reuse the existing lip value
// as the inward registration, without loading art or evaluating pixels.
func (b *BankSpec) ContactInset() int {
	if b.Collision != nil {
		return b.Collision.InsetPixels
	}
	return b.LipPixels
}

type BankSpec struct {
	Collision       *BankCollisionSpec `json:"collision,omitempty"`
	Atlas           BankAtlas          `json:"atlas"`
	VertexOrigins   [][]int            `json:"vertex_origins"` // mask NW,NE,SW,SE as bits 0..3
	LipPixels       int                `json:"lip_pixels"`
	DiagonalSaddles string             `json:"diagonal_saddles"`
}
type BankAtlas struct {
	Asset          string   `json:"asset"`
	X              int      `json:"x"`
	Y              int      `json:"y"`
	Width          int      `json:"width"`
	Height         int      `json:"height"`
	BlockedRowsHex []string `json:"blocked_rows_hex"` // rightmost hexadecimal bit = column 0
	rows           []uint64
}

func (a *BankAtlas) ContactRow(y int) uint64 { return a.rows[y] }

func validateTerrain(t *TerrainSpec) error {
	if err := t.Wind.validate(); err != nil {
		return err
	}
	if err := t.FootBrush.validate(); err != nil {
		return err
	}
	if t.Version != 1 {
		return fmt.Errorf("terrain: unsupported version %d", t.Version)
	}
	f := t.PlayerSole
	if f.Left > 0 || f.Top > 0 || f.Right < 0 || f.Bottom < 0 || f.Left < -16 || f.Right > 16 || f.Top < -16 || f.Bottom > 16 || f.Right <= f.Left || f.Right-f.Left > 16 || f.Bottom <= f.Top || f.Bottom-f.Top > 16 {
		return fmt.Errorf("terrain.player_sole: need positive bounds no larger than one 16px tile, containing the foot pivot and within 16px of it")
	}
	b := &t.Shore
	a := &b.Atlas
	if !validAssetPath(a.Asset) || !strings.HasSuffix(a.Asset, ".png") {
		return fmt.Errorf("terrain.shore.atlas.asset: expected a portable relative PNG path")
	}
	if a.X < 0 || a.Y < 0 || a.X > 2048 || a.Y > 2048 || a.Width < 16 || a.Width > 64 || a.Height < 16 || a.Height > 1024 || a.X+a.Width > 2048 || a.Y+a.Height > 2048 {
		return fmt.Errorf("terrain.shore.atlas: invalid native crop size or origin")
	}
	if len(a.BlockedRowsHex) != a.Height {
		return fmt.Errorf("terrain.shore.atlas.blocked_rows_hex: expected %d rows", a.Height)
	}
	rows := make([]uint64, a.Height)
	anyBlocked, anyDry := false, false
	full := ^uint64(0) >> (64 - a.Width)
	for y, s := range a.BlockedRowsHex {
		if len(s) != (a.Width+3)/4 {
			return fmt.Errorf("terrain.shore.atlas.blocked_rows_hex[%d]: wrong width", y)
		}
		for _, c := range s {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return fmt.Errorf("terrain.shore.atlas.blocked_rows_hex[%d]: invalid hexadecimal digit", y)
			}
		}
		n, err := strconv.ParseUint(s, 16, 64)
		if err != nil || n&^full != 0 {
			return fmt.Errorf("terrain.shore.atlas.blocked_rows_hex[%d]: bits outside crop", y)
		}
		rows[y] = n
		anyBlocked = anyBlocked || n != 0
		anyDry = anyDry || n != full
	}
	if !anyBlocked || !anyDry {
		return fmt.Errorf("terrain.shore.atlas: expected wet and dry native pixels")
	}
	if len(b.VertexOrigins) != 16 {
		return fmt.Errorf("terrain.shore.vertex_origins: all 16 masks must be registered")
	}
	for m, p := range b.VertexOrigins {
		if len(p) != 2 || p[0] < 0 || p[1] < 0 || p[0] > a.Width-16 || p[1] > a.Height-16 {
			return fmt.Errorf("terrain.shore.vertex_origins[%d]: native 16x16 patch outside cropped atlas or invalid coordinate pair", m)
		}
	}
	if c := b.Collision; c != nil && (c.Profile != "straight_contour" || c.InsetPixels < 0 || c.InsetPixels > 7) {
		return fmt.Errorf("terrain.shore.collision: expected straight_contour with 0..7 native pixels of inset")
	}
	if b.LipPixels < 0 || b.LipPixels > 7 {
		return fmt.Errorf("terrain.shore.lip_pixels: expected integer 0..7")
	}
	switch b.DiagonalSaddles {
	case "separate_water_tips", "use_vertex":
	default:
		return fmt.Errorf("terrain.shore.diagonal_saddles: expected separate_water_tips or use_vertex")
	}
	a.rows = rows
	return validateDock(t)
}

// Historical asset contact must not follow mutable content when deciding if
// an old player position was genuinely legal. This archive is never read
// from the user's current content directory, and is not a load fallback.
//
//go:embed legacy/terrain-7846710.v1.json
var legacyTerrainJSON []byte
var historicalTerrain = sync.OnceValue(func() *TerrainSpec {
	var t TerrainSpec
	if err := json.Unmarshal(legacyTerrainJSON, &t); err != nil {
		panic("corrupt embedded historical terrain: " + err.Error())
	}
	if err := validateTerrain(&t); err != nil {
		panic("invalid embedded historical terrain: " + err.Error())
	}
	return &t
})

func LegacyTerrain7846710() *TerrainSpec { return historicalTerrain() }

package rivercontent

import (
	"encoding/json"
	"testing"
)

func TestTerrainSpecRejectsInvalidWorldCalibration(t *testing.T) {
	cases := map[string]func(*TerrainSpec){
		"disconnected foot pivot":   func(v *TerrainSpec) { v.PlayerSole.Left = 1; v.PlayerSole.Right = 4 },
		"version":                   func(v *TerrainSpec) { v.Version = 7 },
		"zero feet":                 func(v *TerrainSpec) { v.PlayerSole.Right = v.PlayerSole.Left },
		"oversize feet":             func(v *TerrainSpec) { v.PlayerSole.Right = 18 },
		"path escape":               func(v *TerrainSpec) { v.Shore.Atlas.Asset = "../evil.png" },
		"oversize atlas":            func(v *TerrainSpec) { v.Shore.Atlas.Width = 65 },
		"crop outside image limits": func(v *TerrainSpec) { v.Shore.Atlas.X = 2040 },
		"missing bit row":           func(v *TerrainSpec) { v.Shore.Atlas.BlockedRowsHex = v.Shore.Atlas.BlockedRowsHex[:1] },
		"bad bit row":               func(v *TerrainSpec) { v.Shore.Atlas.BlockedRowsHex[0] = "0000000?0000" },
		"overflow bits":             func(v *TerrainSpec) { v.Shore.Atlas.Width = 47; v.Shore.Atlas.BlockedRowsHex[0] = "800000000000" },
		"missing vertex":            func(v *TerrainSpec) { v.Shore.VertexOrigins = v.Shore.VertexOrigins[:15] },
		"malformed point":           func(v *TerrainSpec) { v.Shore.VertexOrigins[0] = []int{0, 0, 0} },
		"source outside atlas":      func(v *TerrainSpec) { v.Shore.VertexOrigins[8][0] = 45 },
		"source outside height":     func(v *TerrainSpec) { v.Shore.VertexOrigins[8][1] = 67 },
		"excessive warp":            func(v *TerrainSpec) { v.Shore.LipPixels = 8 },
		"unknown collider":          func(v *TerrainSpec) { v.Shore.Collision = &BankCollisionSpec{Profile: "pixels"} },
		"bad contour inset": func(v *TerrainSpec) {
			v.Shore.Collision = &BankCollisionSpec{Profile: "straight_contour", InsetPixels: 8}
		},
		"negative contour inset": func(v *TerrainSpec) {
			v.Shore.Collision = &BankCollisionSpec{Profile: "straight_contour", InsetPixels: -1}
		},
		"unrecognized topology": func(v *TerrainSpec) { v.Shore.DiagonalSaddles = "not-a-rule" },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			var v TerrainSpec
			if err := json.Unmarshal(legacyTerrainJSON, &v); err != nil {
				t.Fatal(err)
			}
			f(&v)
			if err := validateTerrain(&v); err == nil {
				t.Fatal("malformed calibration accepted")
			}
		})
	}
}

func TestShoreV1OptionalAnalyticSection(t *testing.T) {
	var spec TerrainSpec
	if err := json.Unmarshal(legacyTerrainJSON, &spec); err != nil {
		t.Fatal(err)
	}
	if err := validateTerrain(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Shore.Collision != nil || spec.Shore.ContactInset() != spec.Shore.LipPixels {
		t.Fatal("pre-contour pack must use its lip")
	}
	spec.Shore.Collision = &BankCollisionSpec{Profile: "straight_contour", InsetPixels: 0}
	if err := validateTerrain(&spec); err != nil || spec.Shore.ContactInset() != 0 || spec.Shore.LipPixels != 4 {
		t.Fatal("physical registration should vary independently of art", err)
	}
}

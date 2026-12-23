package river

import rivercontent "cozyfarm.local/golang/content/river"

func currentSole() rivercontent.SoleSpec    { return rivercontent.Active().Terrain.PlayerSole }
func historicalSole() rivercontent.SoleSpec { return rivercontent.LegacyTerrain7846710().PlayerSole }
func PlayerSoleSize() (int, int)            { s := currentSole(); return s.Right - s.Left, s.Bottom - s.Top }

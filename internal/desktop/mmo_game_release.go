//go:build !cozydev && !js

package desktop

import e "github.com/hajimehoshi/ebiten/v2"

func devKey(e.Key) bool            { return false }
func runMMOGame(g *mmoShell) error { return e.RunGame(g) }

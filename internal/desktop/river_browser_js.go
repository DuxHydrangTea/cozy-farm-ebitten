package desktop

import (
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// RunRiverBrowser runs the same game and GUI with browser-local persistence.
func RunRiverBrowser(root string, state *r.State, write func(*r.State) error) error {
	return runRiverSession(root, "browser://river", false, nil, state, save.RiverRevision{}, write, webFont, newBrowserRiverMotionPreference())
}

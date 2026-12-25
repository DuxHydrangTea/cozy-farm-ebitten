# Cozy Farm browser runtime

The WebAssembly target launches the same River game. It uses the embedded River
content registry. The web distribution does not include Cute Fantasy assets.
Select the existing Cozy Farm installation's **assets** folder using the page's
folder picker. The browser privately caches bounded PNGs from the supported art
directories in IndexedDB; the game reads only that read-only mount and applies
the same rooted frame validators as the desktop version. No assets are uploaded.
The folder picker works best in a current desktop Chromium browser.

F5 (or the in-game save button) and the in-game save-and-exit flow write to a
separate IndexedDB database keyed to this site's path. A stale tab cannot
overwrite newer progress. Use the in-game exit rather than closing the browser
tab for the final save. Browser storage is local to the device and origin, is
not synced with desktop saves, and is removed if you clear the site's browser
data. Forgetting artwork does not clear progress. There is no game-save
import/export in this browser release.

## Local verification

From the repository root, build into a temporary directory and copy
index.html, styles.css, main.js and runtime.js from this folder, along with
wasm_exec.js from the **same Go toolchain** that builds the game:

    GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -o "$OUT/cozyfarm.wasm" ./cmd/cozyfarm
    cp web/index.html web/styles.css web/main.js web/runtime.js "$OUT/"
    cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$OUT/"

Serve that directory using a local HTTP server (do not use file://).
Test importing the correct assets directory; start, walk/sleep, save, refresh,
and verify the world reloads. A second tab open from an older revision must
show a save conflict and must not overwrite the newer progress.

Run the platform-neutral tests with `go test ./internal/save` and
`node --test web/runtime.test.mjs`.

For publishing, include only the four web files, matching Go runtime, WASM
binary and appropriate repository notices. Do not copy any user asset folder,
test profile, browser cache, save file, local capture, or synthetic fixture
into the hosted directory.

To repeat the browser smoke test without opening a personal browser profile:

    node web/chromium.test-run.mjs "$OUT" "/path/to/assets" "/path/to/chrome" "/tmp/cozy-farm-qa"

It creates a synthetic Chromium profile and isolated save on a loopback-only
server. Exit, relaunch, missing-art and stale-tab checks operate exclusively on
that synthetic data. The test writes render captures to the given artifact
directory; keep it outside the published bundle.
